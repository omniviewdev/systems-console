package sshauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// UnknownHostError reports an unrecognized bare host key, never a changed or revoked key.
// The UI must show its fingerprint and request an explicit decision before TrustHost.
// KnownHostsLine is a public enrollment record without a trailing newline.
// TrustHost accepts only unmodified errors issued by Build, not constructed records.
type UnknownHostError struct {
	record         *hostEnrollment
	Host           string
	Remote         string
	Algorithm      string
	Fingerprint    string
	KnownHostsPath string
	KnownHostsLine string
}

// Error describes the failed verification without exposing file contents.
func (*UnknownHostError) Error() string {
	return "sshauth: SSH host key is unknown; verify its fingerprint before explicitly trusting it"
}

type hostEnrollment struct {
	details   UnknownHostError
	gate      chan struct{}
	snapshots []trustSnapshot
	used      bool
}

func newUnknownHost(lookup string, remote net.Addr, public ssh.PublicKey, snapshots []trustSnapshot) error {
	if _, certificate := public.(*ssh.Certificate); certificate {
		return errors.New("sshauth: an unknown host certificate authority requires an explicit managed CA entry")
	}
	unknown := &UnknownHostError{
		Host:           knownhosts.Normalize(lookup),
		Remote:         remote.String(),
		Algorithm:      public.Type(),
		Fingerprint:    ssh.FingerprintSHA256(public),
		KnownHostsPath: snapshots[0].path,
		KnownHostsLine: knownhosts.Line([]string{lookup}, public),
	}
	record := &hostEnrollment{details: *unknown, snapshots: snapshots, gate: make(chan struct{}, 1)}
	unknown.record = record

	return unknown
}

// TrustHost enrolls exactly the host key already approved through an explicit UI decision.
// It never replaces trust, enrolls a certificate authority, or chooses a different database.
// The first effective configured database must have an owned private directory and file.
// Changed trust snapshots, symlinks, nonprivate paths, and concurrent console writes fail closed.
// Existing files receive one append, not a rewrite, so another writer's records are not overwritten.
// Reconnect after success: an existing ClientConfig deliberately retains its original trust snapshot.
func TrustHost(ctx context.Context, unknown *UnknownHostError) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if unknown == nil || unknown.record == nil || !sameEnrollment(unknown, &unknown.record.details) {
		return errors.New("sshauth: host enrollment requires an unmodified unknown-host result from Build")
	}
	record := unknown.record
	select {
	case record.gate <- struct{}{}:
		defer func() { <-record.gate }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if record.used {
		return errors.New("sshauth: this host enrollment was already completed; reconnect to verify trust")
	}
	if err := verifyTrustSnapshots(ctx, record.snapshots, nil); err != nil {
		return err
	}
	if err := checkTrustDirectoryChain(filepath.Dir(record.details.KnownHostsPath)); err != nil {
		return err
	}
	root, err := openEnrollmentDirectory(filepath.Dir(record.details.KnownHostsPath), true)
	if err != nil {
		return agentFailure(
			ctx,
			"host enrollment requires an owned private directory; configured global-only trust cannot create user trust",
		)
	}
	name := filepath.Base(record.details.KnownHostsPath)
	lockName := enrollmentLockName(name)
	lock, err := createEnrollmentFile(root, lockName)
	if err != nil {
		return errors.Join(
			agentFailure(ctx, "host enrollment is locked or its private lock cannot be created"),
			root.Close(),
		)
	}
	enrollErr := enrollHost(ctx, root, name, record)
	cleanupErr := errors.Join(lock.Close(), root.Remove(lockName), root.Close())
	if enrollErr != nil {
		return errors.Join(enrollErr, cleanupErr)
	}
	if cleanupErr != nil {
		return errors.New("sshauth: host key was written but releasing its private enrollment lock failed")
	}
	record.used = true

	return nil
}

func sameEnrollment(actual, expected *UnknownHostError) bool {
	return actual.Host == expected.Host && actual.Remote == expected.Remote && actual.Algorithm == expected.Algorithm &&
		actual.Fingerprint == expected.Fingerprint && actual.KnownHostsPath == expected.KnownHostsPath &&
		actual.KnownHostsLine == expected.KnownHostsLine
}

type completedEnrollment struct {
	info   os.FileInfo
	path   string
	digest [sha256.Size]byte
}

func verifyTrustSnapshots(ctx context.Context, snapshots []trustSnapshot, completed *completedEnrollment) error {
	for index := range snapshots {
		snapshot := &snapshots[index]
		if err := verifyTrustAnchor(snapshot); err != nil {
			return err
		}
		contents, err := readTrustFile(ctx, snapshot.path)
		if errors.Is(err, os.ErrNotExist) && snapshot.info == nil &&
			(completed == nil || completed.path != snapshot.path) {
			continue
		}
		if err != nil {
			return agentFailure(
				ctx,
				"SSH trust changed or became unreadable; reconnect before deciding whether to trust",
			)
		}
		data, info := contents.data, contents.info
		digest := sha256.Sum256(data)
		clear(data)
		if completed != nil && completed.path == snapshot.path {
			if !os.SameFile(info, completed.info) || digest != completed.digest {
				return errors.New(
					"sshauth: concurrent SSH trust change detected after enrollment; inspect the database before reconnecting",
				)
			}
			continue
		}
		if snapshot.info == nil || !os.SameFile(info, snapshot.info) || digest != snapshot.digest ||
			info.Mode() != snapshot.info.Mode() || info.Size() != snapshot.info.Size() ||
			!info.ModTime().Equal(snapshot.info.ModTime()) {
			return errors.New("sshauth: SSH trust changed; reconnect before deciding whether to trust")
		}
	}

	return nil
}

func verifyTrustAnchor(snapshot *trustSnapshot) error {
	current, err := os.Stat(snapshot.anchorPath)
	if err != nil || !os.SameFile(current, snapshot.anchor) {
		return errors.New("sshauth: SSH trust directory changed; reconnect before deciding whether to trust")
	}

	return nil
}

func enrollHost(ctx context.Context, root *os.Root, name string, record *hostEnrollment) error {
	if err := verifyTrustSnapshots(ctx, record.snapshots, nil); err != nil {
		return err
	}
	if err := verifyEnrollmentRoot(root); err != nil {
		return err
	}
	snapshot := &record.snapshots[0]
	file, err := openTrustForEnrollment(root, name, snapshot)
	if err != nil {
		return agentFailure(
			ctx,
			"cannot open the configured private known-hosts file; no alternate trust database was created",
		)
	}
	completed, appendErr := appendEnrollment(ctx, root, name, file, record)
	closeErr := file.Close()
	if finishErr := errors.Join(appendErr, closeErr); finishErr != nil {
		return finishErr
	}
	if checkErr := verifyEnrollmentRoot(root); checkErr != nil {
		return checkErr
	}

	return verifyTrustSnapshots(ctx, record.snapshots, completed)
}

func openTrustForEnrollment(root *os.Root, name string, snapshot *trustSnapshot) (*os.File, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) && snapshot.info == nil {
		return createEnrollmentFile(root, name)
	}
	if err != nil || !info.Mode().IsRegular() || snapshot.info == nil || !os.SameFile(info, snapshot.info) {
		return nil, errors.New("known-hosts path changed or is not an existing regular file")
	}
	file, err := openEnrollmentFile(root, name)
	if err != nil {
		return nil, err
	}
	actual, statErr := file.Stat()
	if statErr != nil || !os.SameFile(actual, info) {
		return nil, errors.Join(errors.New("known-hosts file changed while opening"), file.Close())
	}
	if err = checkEnrollmentPermissions(file, true); err != nil {
		return nil, errors.Join(err, file.Close())
	}

	return file, nil
}

func appendEnrollment(
	ctx context.Context,
	root *os.Root,
	name string,
	file *os.File,
	record *hostEnrollment,
) (*completedEnrollment, error) {
	contents, err := readBoundedOpened(ctx, file, maxKnownHostsBytes, false)
	if err != nil {
		return nil, agentFailure(ctx, "cannot read the private known-hosts file before enrollment")
	}
	data, info := contents.data, contents.info
	defer clear(data)
	snapshot := &record.snapshots[0]
	if snapshot.info != nil && (!os.SameFile(info, snapshot.info) || sha256.Sum256(data) != snapshot.digest) ||
		snapshot.info == nil && len(data) != 0 {
		return nil, errors.New("sshauth: known-hosts file changed before enrollment")
	}
	line := record.details.KnownHostsLine + "\n"
	if len(data) != 0 && data[len(data)-1] != '\n' {
		line = "\n" + line
	}
	if len(data)+len(line) > maxKnownHostsBytes {
		return nil, errors.New("sshauth: enrollment would exceed the known-hosts size limit")
	}
	hasher := sha256.New()
	_, _ = hasher.Write(data)
	_, _ = io.WriteString(hasher, line)
	var expected [sha256.Size]byte
	hasher.Sum(expected[:0])
	if cancelErr := ctx.Err(); cancelErr != nil {
		return nil, cancelErr
	}
	written, writeErr := file.WriteString(line)
	if writeErr != nil || written != len(line) {
		return nil, errors.New(
			"sshauth: host enrollment append failed; inspect the known-hosts database before reconnecting",
		)
	}
	if err = file.Sync(); err != nil {
		return nil, errors.New(
			"sshauth: host enrollment could not be flushed; inspect the known-hosts database before reconnecting",
		)
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return nil, errors.New("sshauth: cannot verify the completed host enrollment")
	}
	actual, readErr := readBoundedOpened(ctx, file, maxKnownHostsBytes, false)
	if readErr != nil {
		return nil, agentFailure(ctx, "cannot verify the completed host enrollment")
	}
	digest := sha256.Sum256(actual.data)
	clear(actual.data)
	pathInfo, pathErr := root.Lstat(name)
	if pathErr != nil || !pathInfo.Mode().IsRegular() || !os.SameFile(pathInfo, actual.info) || digest != expected {
		return nil, errors.New(
			"sshauth: concurrent SSH trust change detected; inspect the known-hosts database before reconnecting",
		)
	}

	return &completedEnrollment{path: snapshot.path, info: actual.info, digest: digest}, nil
}

func openEnrollmentDirectory(path string, private bool) (*os.Root, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return createEnrollmentParents(path)
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("SSH enrollment directory is not a nonsymlink directory")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	if err = checkEnrollmentDirectory(root, info, private); err != nil {
		return nil, errors.Join(err, root.Close())
	}

	return root, nil
}

func createEnrollmentParents(path string) (*os.Root, error) {
	parent := filepath.Dir(path)
	if parent == path {
		return nil, errors.New("SSH enrollment has no owned existing ancestor")
	}
	root, err := openEnrollmentDirectory(parent, false)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(path)
	if err = createEnrollmentDirectory(root, name); err != nil {
		return nil, errors.Join(err, root.Close())
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, errors.Join(err, root.Close())
	}
	child, err := root.OpenRoot(name)
	if err != nil {
		return nil, errors.Join(err, root.Close())
	}
	if err = errors.Join(checkEnrollmentDirectory(child, info, true), root.Close()); err != nil {
		return nil, errors.Join(err, child.Close())
	}

	return child, nil
}

func checkEnrollmentDirectory(root *os.Root, expected os.FileInfo, private bool) error {
	file, err := root.Open(".")
	if err != nil {
		return err
	}
	actual, statErr := file.Stat()
	permissionErr := checkEnrollmentPermissions(file, private)
	closeErr := file.Close()
	if statErr != nil || !os.SameFile(actual, expected) {
		return errors.Join(errors.New("SSH enrollment directory changed while opening"), closeErr)
	}

	return errors.Join(permissionErr, closeErr)
}

func verifyEnrollmentRoot(root *os.Root) error {
	if err := checkTrustDirectoryChain(root.Name()); err != nil {
		return err
	}
	current, err := os.Lstat(root.Name())
	if err != nil || !current.IsDir() || current.Mode()&os.ModeSymlink != 0 {
		return errors.New("sshauth: SSH enrollment directory changed")
	}
	return checkEnrollmentDirectory(root, current, true)
}

func enrollmentLockName(name string) string {
	digest := sha256.Sum256([]byte(name))
	return ".systems-console-trust-" + hex.EncodeToString(digest[:temporaryNameBytes]) + ".lock"
}

func checkTrustDirectoryChain(path string) error {
	for {
		info, err := os.Lstat(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.New("sshauth: cannot inspect the SSH enrollment directory chain")
		}
		if err == nil && !trustedDirectoryComponent(path, info) {
			return errors.New("sshauth: SSH trust storage rejects untrusted writable ancestors and directory symlinks")
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			resolved, resolveErr := filepath.EvalSymlinks(path)
			if resolveErr != nil {
				return errors.New("sshauth: cannot resolve a trusted system directory alias")
			}
			if authorityErr := checkTrustDirectoryChain(filepath.Dir(resolved)); authorityErr != nil {
				return authorityErr
			}
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		path = parent
	}
}
