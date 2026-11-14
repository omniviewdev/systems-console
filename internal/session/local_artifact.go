package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/omniviewdev/systems-broker/pkg/bootstrap"
)

const (
	protocolVersion       = 1
	maxLocalArtifactBytes = 128 << 20
	privateExecutableMode = 0o700
)

func prepareLocalArtifact(ctx context.Context, artifacts *brokerArtifacts) (localExecutable, error) {
	artifact, err := nativeArtifact(&artifacts.manifest)
	if err != nil {
		return localExecutable{}, artifactError(artifacts.directory, err)
	}
	directory, err := os.MkdirTemp("", "systems-console-broker-")
	if err != nil {
		return localExecutable{}, fmt.Errorf("session: creating private local broker directory: %w", err)
	}
	name := "broker"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(directory, name)
	// Execute a private, verified copy, not a pathname that can change between
	// checksum verification and the SDK's executable launch.
	if copyErr := copyVerifiedArtifact(ctx, artifacts.directory, path, artifact); copyErr != nil {
		return localExecutable{}, errors.Join(artifactError(artifacts.directory, copyErr), os.RemoveAll(directory))
	}
	return localExecutable{path: path, cleanupDir: directory}, nil
}

func nativeArtifact(manifest *bootstrap.Manifest) (*bootstrap.Artifact, error) {
	for index := range manifest.Artifacts {
		artifact := &manifest.Artifacts[index]
		if artifact.Platform != runtime.GOOS || artifact.Arch != runtime.GOARCH {
			continue
		}
		if artifact.Protocol.Min > protocolVersion || artifact.Protocol.Max < protocolVersion {
			return nil, errors.New("native broker artifact does not support protocol version 1")
		}
		if artifact.Size > maxLocalArtifactBytes {
			return nil, errors.New("native broker artifact exceeds 128 MiB")
		}
		return artifact, nil
	}
	return nil, fmt.Errorf("release has no native broker artifact for %s/%s", runtime.GOOS, runtime.GOARCH)
}

func copyVerifiedArtifact(ctx context.Context, directory, destination string, artifact *bootstrap.Artifact) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Stat(artifact.Name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != artifact.Size {
		return errors.New("native broker artifact is not a regular file of its declared size")
	}
	source, err := root.Open(artifact.Name)
	if err != nil {
		return err
	}
	defer source.Close()
	info, err = source.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != artifact.Size {
		return errors.New("native broker artifact changed before verification")
	}
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer output.Close()
	hash := sha256.New()
	reader := &contextReader{ctx: ctx, reader: io.LimitReader(source, artifact.Size+1)}
	count, err := io.Copy(io.MultiWriter(output, hash), reader)
	if err != nil {
		return err
	}
	if count != artifact.Size || hex.EncodeToString(hash.Sum(nil)) != artifact.SHA256 {
		return errors.New("native broker artifact SHA256 mismatch")
	}
	if checkErr := ctx.Err(); checkErr != nil {
		return checkErr
	}
	if syncErr := output.Sync(); syncErr != nil {
		return syncErr
	}
	// Only the fully verified, synced private copy becomes executable.
	if chmodErr := output.Chmod(privateExecutableMode); chmodErr != nil {
		return chmodErr
	}
	return output.Close()
}
