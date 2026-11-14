package sshauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/sshconfig"
)

const (
	maxKnownHostsBytes    = 4 << 20
	maxTrustBytes         = 16 << 20
	maxKnownHostLine      = 32 << 10
	maxHostBytes          = 1024
	hashedHostDigestBytes = 20
	temporaryNameBytes    = 16
)

type trustSnapshot struct {
	info       os.FileInfo
	anchor     os.FileInfo
	path       string
	anchorPath string
	digest     [sha256.Size]byte
}

type trustLineSource struct {
	path  string
	first int
	last  int
}

func buildHostVerification(ctx context.Context, server *config.Server) (ssh.HostKeyCallback, error) {
	if !validLookupName(server.Host) || server.HostKeyAlias != "" && !validLookupName(server.HostKeyAlias) {
		return nil, errors.New("sshauth: unsupported SSH hostname or HostKeyAlias")
	}
	paths, err := knownHostsPaths(server.KnownHostsFiles)
	if err != nil {
		return nil, err
	}
	verify, snapshots, sources, err := loadHostDatabases(ctx, paths)
	if err != nil {
		return nil, err
	}
	alias := server.HostKeyAlias
	return func(hostname string, remote net.Addr, public ssh.PublicKey) error {
		if safetyErr := validateHostKeyInput(ctx, remote, public); safetyErr != nil {
			return safetyErr
		}
		lookup, lookupErr := hostKeyLookup(hostname, alias)
		if lookupErr != nil {
			return lookupErr
		}
		verificationErr := verify(lookup, remote, public)
		if verificationErr == nil {
			return nil
		}
		unknown, unrecognized := errors.AsType[*knownhosts.KeyError](verificationErr)
		if unrecognized && len(unknown.Want) == 0 {
			return newUnknownHost(lookup, remote, public, snapshots)
		}

		return hostVerificationFailure(verificationErr, sources)
	}, nil
}

func validateHostKeyInput(ctx context.Context, remote net.Addr, public ssh.PublicKey) error {
	if cancelErr := ctx.Err(); cancelErr != nil {
		return cancelErr
	}
	if remote == nil || public == nil {
		return errors.New("sshauth: missing SSH host-key verification input")
	}
	if checkErr := checkSecurePublic(public); checkErr != nil {
		return errors.New("sshauth: SSH host key or certificate uses an unsupported or insecure algorithm")
	}

	return nil
}

func hostKeyLookup(hostname, alias string) (string, error) {
	lookup := hostname
	if alias != "" {
		// OpenSSH uses the alias without the target's port, including as certificate principal.
		lookup = net.JoinHostPort(alias, "22")
	}
	host, _, splitErr := net.SplitHostPort(lookup)
	if splitErr != nil || !validLookupName(host) {
		return "", errors.New("sshauth: invalid SSH host-key lookup address")
	}

	return lookup, nil
}

func knownHostsPaths(configured []string) ([]string, error) {
	if configured == nil {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, errors.New("sshauth: cannot locate default SSH trust databases")
		}
		defaults, err := sshconfig.KnownHostsDefaults(home)
		if err != nil {
			return nil, err
		}
		configured = make([]string, 0, len(defaults.User)+len(defaults.Global))
		configured = append(configured, defaults.User...)
		configured = append(configured, defaults.Global...)
	}
	paths, err := expandedPaths(configured)
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, errors.New("sshauth: all SSH known-hosts databases are disabled")
	}
	for _, path := range paths {
		if path == disabledOption || path == "/dev/null" || strings.EqualFold(filepath.Base(path), "NUL") {
			return nil, errors.New("sshauth: disabled or null-device SSH trust databases cannot be used")
		}
	}

	return paths, nil
}

func loadHostDatabases(
	ctx context.Context,
	paths []string,
) (ssh.HostKeyCallback, []trustSnapshot, []trustLineSource, error) {
	if err := checkTrustDirectoryChain(os.TempDir()); err != nil {
		return nil, nil, nil, errors.New("sshauth: temporary SSH trust storage has an unsafe directory chain")
	}
	root, err := os.OpenRoot(os.TempDir())
	if err != nil {
		return nil, nil, nil, errors.New("sshauth: cannot open private SSH trust snapshot storage")
	}
	name, err := trustTemporaryName()
	if err != nil {
		return nil, nil, nil, errors.Join(err, root.Close())
	}
	file, err := createEnrollmentFile(root, name)
	if err != nil {
		return nil, nil, nil, errors.Join(
			errors.New("sshauth: cannot create a private SSH trust snapshot"),
			root.Close(),
		)
	}
	snapshots, sources, loadErr := writeTrustSnapshot(ctx, file, paths)
	var verify ssh.HostKeyCallback
	if loadErr == nil {
		verify, err = knownhosts.New(filepath.Join(root.Name(), name))
		if err != nil {
			loadErr = errors.New("sshauth: unsupported or malformed known-hosts database")
		}
	}
	cleanupErr := errors.Join(file.Close(), root.Remove(name), root.Close())
	if loadErr != nil {
		return nil, nil, nil, errors.Join(loadErr, cleanupErr)
	}
	if cleanupErr != nil {
		return nil, nil, nil, errors.New("sshauth: cannot clean up the private SSH trust snapshot")
	}

	return verify, snapshots, sources, nil
}

func writeTrustSnapshot(
	ctx context.Context,
	file *os.File,
	paths []string,
) ([]trustSnapshot, []trustLineSource, error) {
	snapshots := make([]trustSnapshot, 0, len(paths))
	sources := make([]trustLineSource, 0, len(paths))
	totalBytes, firstLine := 0, 1
	for _, path := range paths {
		snapshot, data, err := readTrustSnapshot(ctx, path)
		if err != nil {
			return nil, nil, fileFailure(
				ctx,
				"unsafe or unreadable SSH known-hosts database; require trusted ownership and directory authority",
				path,
			)
		}
		snapshots = append(snapshots, snapshot)
		totalBytes += len(data)
		if totalBytes > maxTrustBytes {
			clear(data)
			return nil, nil, errors.New("sshauth: SSH known-hosts databases exceed the total size limit")
		}
		lineCount, writeErr := writeTrustSource(file, data)
		clear(data)
		if writeErr != nil {
			return nil, nil, fileFailure(ctx, "unsupported, malformed, or unreadable SSH known-hosts database", path)
		}
		if lineCount != 0 {
			sources = append(sources, trustLineSource{path: path, first: firstLine, last: firstLine + lineCount - 1})
			firstLine += lineCount
		}
	}

	return snapshots, sources, nil
}

func writeTrustSource(file *os.File, data []byte) (int, error) {
	if err := validateTrustData(data); err != nil {
		return 0, err
	}
	if len(data) == 0 {
		return 0, nil
	}
	if _, err := file.Write(data); err != nil {
		return 0, err
	}
	lines := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		if _, err := file.WriteString("\n"); err != nil {
			return 0, err
		}
		lines++
	}

	return lines, nil
}

func readTrustSnapshot(ctx context.Context, path string) (trustSnapshot, []byte, error) {
	snapshot := trustSnapshot{path: path}
	anchor, err := trustAnchor(filepath.Dir(path))
	if err != nil {
		return trustSnapshot{}, nil, err
	}
	snapshot.anchorPath, snapshot.anchor = anchor.path, anchor.info
	contents, err := readTrustFile(ctx, path)
	if errors.Is(err, os.ErrNotExist) {
		return snapshot, nil, nil
	}
	if err != nil {
		return trustSnapshot{}, nil, err
	}
	snapshot.info, snapshot.digest = contents.info, sha256.Sum256(contents.data)

	return snapshot, contents.data, nil
}

func readTrustFile(ctx context.Context, path string) (fileContents, error) {
	if cancelErr := ctx.Err(); cancelErr != nil {
		return fileContents{}, cancelErr
	}
	if authorityErr := checkTrustDirectoryChain(filepath.Dir(path)); authorityErr != nil {
		return fileContents{}, authorityErr
	}
	expected, err := os.Lstat(path)
	if err != nil {
		return fileContents{}, err
	}
	if !expected.Mode().IsRegular() {
		return fileContents{}, errors.New("SSH known-hosts databases must be regular files, not symlinks")
	}
	file, err := openRegularFile(path)
	if err != nil {
		return fileContents{}, err
	}
	contents, readErr := readHeldTrustFile(ctx, file, expected)
	if closeErr := errors.Join(readErr, file.Close()); closeErr != nil {
		clear(contents.data)
		return fileContents{}, closeErr
	}
	if authorityErr := checkTrustDirectoryChain(filepath.Dir(path)); authorityErr != nil {
		clear(contents.data)
		return fileContents{}, authorityErr
	}
	current, statErr := os.Lstat(path)
	if statErr != nil || !current.Mode().IsRegular() || !sameTrustFileState(current, contents.info) {
		clear(contents.data)
		return fileContents{}, errors.New("SSH known-hosts path changed during its verified read")
	}

	return contents, nil
}

func readHeldTrustFile(ctx context.Context, file *os.File, expected os.FileInfo) (fileContents, error) {
	before, err := file.Stat()
	if err != nil || !sameTrustFileState(before, expected) {
		return fileContents{}, errors.New("SSH known-hosts file changed while opening")
	}
	if authorityErr := checkTrustFileAuthority(file); authorityErr != nil {
		return fileContents{}, authorityErr
	}
	contents, err := readBoundedOpened(ctx, file, maxKnownHostsBytes, false)
	if err != nil {
		return fileContents{}, err
	}
	after, statErr := file.Stat()
	if statErr != nil || !sameTrustFileState(after, before) {
		clear(contents.data)
		return fileContents{}, errors.New("SSH known-hosts file changed during its verified read")
	}
	if authorityErr := checkTrustFileAuthority(file); authorityErr != nil {
		clear(contents.data)
		return fileContents{}, authorityErr
	}
	contents.info = after

	return contents, nil
}

func sameTrustFileState(actual, expected os.FileInfo) bool {
	return actual != nil && expected != nil && os.SameFile(actual, expected) &&
		actual.Mode() == expected.Mode() && actual.Size() == expected.Size() &&
		actual.ModTime().Equal(expected.ModTime())
}

func trustAnchor(path string) (directoryAnchor, error) {
	for {
		info, err := os.Stat(path)
		if err == nil {
			if !info.IsDir() {
				return directoryAnchor{}, errors.New("SSH trust parent is not a directory")
			}
			return directoryAnchor{info: info, path: path}, nil
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(path) == path {
			return directoryAnchor{}, errors.New("cannot inspect the SSH trust directory")
		}
		path = filepath.Dir(path)
	}
}

type directoryAnchor struct {
	info os.FileInfo
	path string
}

func validateTrustData(data []byte) error {
	for line := range bytes.Lines(data) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 || line[0] == '#' {
			continue
		}
		if len(line) > maxKnownHostLine {
			return errors.New("known-hosts line exceeds the size limit")
		}
		marker, hosts, _, _, rest, err := ssh.ParseKnownHosts(line)
		if err != nil || len(rest) != 0 || len(hosts) == 0 ||
			marker != "" && marker != "cert-authority" && marker != "revoked" {
			return errors.New("invalid known-hosts record")
		}
		for _, host := range hosts {
			if len(hosts) != 1 && strings.HasPrefix(host, "|") {
				return errors.New("hashed known-hosts records cannot contain multiple hostname patterns")
			}
			if patternErr := validateTrustPattern(host); patternErr != nil {
				return patternErr
			}
		}
	}

	return nil
}

func validateTrustPattern(pattern string) error {
	if strings.HasPrefix(pattern, "|") {
		parts := strings.Split(pattern, "|")
		if len(parts) != 4 || parts[1] != "1" {
			return errors.New("unsupported hashed known-hosts pattern")
		}
		salt, saltErr := base64.StdEncoding.DecodeString(parts[2])
		digest, digestErr := base64.StdEncoding.DecodeString(parts[3])
		if saltErr != nil || digestErr != nil || len(salt) == 0 || len(digest) != hashedHostDigestBytes {
			return errors.New("invalid hashed known-hosts pattern")
		}
		return nil
	}
	pattern = strings.TrimPrefix(pattern, "!")
	if pattern == "" || strings.ContainsAny(pattern, "@|,\x00\r\n\t ") {
		return errors.New("invalid known-hosts hostname pattern")
	}
	if strings.HasPrefix(pattern, "[") {
		host, port, err := net.SplitHostPort(pattern)
		if err != nil || host == "" {
			return errors.New("invalid known-hosts address pattern")
		}
		if _, err = strconv.ParseUint(port, 10, 16); err != nil {
			return errors.New("invalid known-hosts port pattern")
		}
	}

	return nil
}

func validLookupName(host string) bool {
	return host != "" && len(host) <= maxHostBytes && !strings.ContainsAny(host, "@?*#[]|\\,'\"") &&
		!strings.ContainsFunc(host, func(value rune) bool { return unicode.IsSpace(value) || unicode.IsControl(value) })
}

func trustTemporaryName() (string, error) {
	var random [temporaryNameBytes]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", errors.New("sshauth: cannot generate a private SSH trust snapshot name")
	}

	return ".systems-console-known-hosts-" + hex.EncodeToString(random[:]), nil
}

func hostVerificationFailure(err error, sources []trustLineSource) error {
	if changed, found := errors.AsType[*knownhosts.KeyError](err); found {
		for index := range changed.Want {
			restoreTrustSource(&changed.Want[index], sources)
		}
		return fmt.Errorf("sshauth: SSH host key changed; enrollment is forbidden: %w", changed)
	}
	if revoked, found := errors.AsType[*knownhosts.RevokedError](err); found {
		restoreTrustSource(&revoked.Revoked, sources)
		return fmt.Errorf("sshauth: SSH host key is revoked; enrollment is forbidden: %w", revoked)
	}

	return errors.New(
		"sshauth: host certificate verification failed; check its trusted CA, principal, validity, and revocation",
	)
}

func restoreTrustSource(key *knownhosts.KnownKey, sources []trustLineSource) {
	for index := range sources {
		source := &sources[index]
		if key.Line >= source.first && key.Line <= source.last {
			key.Filename = source.path
			key.Line = key.Line - source.first + 1
			return
		}
	}
}
