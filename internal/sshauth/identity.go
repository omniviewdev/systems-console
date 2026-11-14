package sshauth

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
)

const maxKeyBytes = 256 << 10

type identity struct {
	public ssh.PublicKey
	signer ssh.Signer
	path   string
	data   []byte
}

type fileContents struct {
	info os.FileInfo
	data []byte
}

func loadIdentities(ctx context.Context, configured []string) ([]identity, error) {
	paths, err := identityPaths(configured)
	if err != nil {
		return nil, err
	}
	identities := make([]identity, 0, len(paths))
	for _, path := range paths {
		if strings.EqualFold(path, disabledOption) {
			continue
		}
		loaded, loadErr := readIdentity(ctx, path)
		if errors.Is(loadErr, os.ErrNotExist) && configured == nil {
			continue
		}
		if loadErr != nil {
			clearIdentities(identities)
			return nil, fileFailure(
				ctx,
				"cannot load SSH identity; check its format, ownership, and private permissions",
				path,
			)
		}
		identities = append(identities, loaded)
	}

	return identities, nil
}

func identityPaths(configured []string) ([]string, error) {
	if configured != nil {
		return expandedPaths(configured)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, errors.New("sshauth: cannot locate the home directory for default identities")
	}
	names := []string{"id_rsa", "id_ecdsa", "id_ecdsa_sk", "id_ed25519", "id_ed25519_sk", "id_xmss"}
	paths := make([]string, len(names))
	for index, name := range names {
		paths[index] = filepath.Join(home, ".ssh", name)
	}

	return paths, nil
}

func expandedPaths(configured []string) ([]string, error) {
	if len(configured) > maxFiles {
		return nil, errors.New("sshauth: too many SSH authentication or trust files")
	}
	paths := make([]string, len(configured))
	for index, path := range configured {
		if strings.EqualFold(path, disabledOption) {
			paths[index] = disabledOption
			continue
		}
		expanded, err := expandPath(path)
		if err != nil {
			return nil, err
		}
		paths[index] = expanded
	}

	return paths, nil
}

func expandPath(path string) (string, error) {
	if path == "" || strings.ContainsAny(path, "\x00\r\n") {
		return "", errors.New("sshauth: an SSH file path is empty or invalid")
	}
	if strings.HasPrefix(path, "~") {
		if !strings.HasPrefix(path, "~/") && !strings.HasPrefix(path, `~\`) {
			return "", errors.New("sshauth: other-user home expansion is unsupported")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", errors.New("sshauth: cannot resolve the local home directory")
		}
		path = filepath.Join(home, path[2:])
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", errors.New("sshauth: cannot resolve an SSH file path")
	}

	return absolute, nil
}

func readIdentity(ctx context.Context, path string) (identity, error) {
	contents, err := readBoundedFile(ctx, path, maxKeyBytes, true)
	if errors.Is(err, os.ErrNotExist) {
		public, publicErr := readPublicIdentity(ctx, path+".pub")
		if publicErr != nil {
			return identity{}, publicErr
		}
		return identity{path: path, public: public}, nil
	}
	if err != nil {
		return identity{}, err
	}
	data := contents.data
	keepData := false
	defer func() {
		if !keepData {
			clear(data)
		}
	}()
	block, rest := pem.Decode(data)
	if block == nil {
		public, parseErr := parsePublicIdentity(data)
		return identity{path: path, public: public}, parseErr
	}
	clear(block.Bytes)
	if len(bytes.TrimSpace(rest)) != 0 {
		return identity{}, errors.New("unsupported trailing private-key data")
	}
	signer, parseErr := ssh.ParsePrivateKey(data)
	if parseErr == nil {
		return identity{path: path, public: signer.PublicKey(), signer: signer}, nil
	}
	encrypted, protected := errors.AsType[*ssh.PassphraseMissingError](parseErr)
	if !protected {
		return identity{}, errors.New("unsupported or invalid private-key format")
	}
	public := encrypted.PublicKey
	if public == nil {
		public, err = readPublicIdentity(ctx, path+".pub")
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return identity{}, err
		}
	}
	keepData = true

	return identity{path: path, data: data, public: public}, nil
}

func readPublicIdentity(ctx context.Context, path string) (ssh.PublicKey, error) {
	contents, err := readBoundedFile(ctx, path, maxKeyBytes, false)
	if err != nil {
		return nil, err
	}
	defer clear(contents.data)

	return parsePublicIdentity(contents.data)
}

func parsePublicIdentity(data []byte) (ssh.PublicKey, error) {
	public, _, options, rest, err := ssh.ParseAuthorizedKey(data)
	if err != nil || len(options) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("unsupported or invalid public identity")
	}
	if _, certificate := public.(*ssh.Certificate); certificate {
		return nil, errors.New("certificates must use CertificateFile, not IdentityFile")
	}

	return public, nil
}

func readBoundedFile(ctx context.Context, path string, limit int64, identityFile bool) (fileContents, error) {
	if cancelErr := ctx.Err(); cancelErr != nil {
		return fileContents{}, cancelErr
	}
	file, err := openRegularFile(path)
	if err != nil {
		return fileContents{}, err
	}
	contents, readErr := readBoundedOpened(ctx, file, limit, identityFile)
	if closeErr := errors.Join(readErr, file.Close()); closeErr != nil {
		clear(contents.data)
		return fileContents{}, closeErr
	}

	return contents, nil
}

func readBoundedOpened(
	ctx context.Context,
	file *os.File,
	limit int64,
	identityFile bool,
) (fileContents, error) {
	info, err := file.Stat()
	if err != nil {
		return fileContents{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return fileContents{}, errors.New("SSH files must be bounded regular files")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		clear(data)
		return fileContents{}, errors.New("SSH file read failed or exceeded its size limit")
	}
	if cancelErr := ctx.Err(); cancelErr != nil {
		clear(data)
		return fileContents{}, cancelErr
	}
	if identityFile {
		block, _ := pem.Decode(data)
		if block != nil {
			clear(block.Bytes)
			if permissionErr := checkPrivateIdentity(file); permissionErr != nil {
				clear(data)
				return fileContents{}, permissionErr
			}
		}
	}

	return fileContents{info: info, data: data}, nil
}

func clearIdentities(identities []identity) {
	for index := range identities {
		clear(identities[index].data)
	}
}
