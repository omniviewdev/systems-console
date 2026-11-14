package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/omniviewdev/systems-broker/pkg/bootstrap"

	"github.com/omniviewdev/systems-console/internal/config"
)

const (
	manifestName     = "manifest.json"
	maxManifestBytes = 1 << 20
)

type brokerArtifacts struct {
	directory string
	manifest  bootstrap.Manifest
}

type artifactLocations struct {
	directory string
	manifest  string
}

type localExecutable struct {
	path       string
	cleanupDir string
}

func resolveArtifacts(ctx context.Context, settings *launchSettings) (*brokerArtifacts, error) {
	paths, err := artifactPaths(settings)
	if err != nil {
		return nil, err
	}
	data, err := readManifest(ctx, paths.manifest)
	if err != nil {
		return nil, artifactError(paths.manifest, err)
	}
	// No signing key is configured. ParseManifest still validates strict schema
	// and checksums; unsigned checksums do not authenticate the publisher.
	manifest, err := bootstrap.ParseManifest(data, nil, nil)
	if err != nil {
		return nil, artifactError(paths.manifest, err)
	}
	info, err := os.Stat(paths.directory)
	if err != nil {
		return nil, artifactError(paths.directory, err)
	}
	if !info.IsDir() {
		return nil, artifactError(paths.directory, fmt.Errorf("artifact_dir is not a directory: %w", os.ErrInvalid))
	}
	return &brokerArtifacts{directory: paths.directory, manifest: manifest}, nil
}

func artifactPaths(settings *launchSettings) (artifactLocations, error) {
	directory, manifestPath := settings.artifactDir, settings.manifest
	switch {
	case directory != "" && manifestPath == "":
		manifestPath = filepath.Join(directory, manifestName)
	case directory == "" && manifestPath != "":
		directory = filepath.Dir(manifestPath)
	case directory == "" && manifestPath == "":
		executable, err := os.Executable()
		if err != nil {
			return artifactLocations{}, fmt.Errorf(
				"session: locating packaged brokers; set artifact_dir and manifest: %w",
				err,
			)
		}
		executable, err = filepath.EvalSymlinks(executable)
		if err != nil {
			return artifactLocations{}, fmt.Errorf(
				"session: resolving console executable; set artifact_dir and manifest: %w",
				err,
			)
		}
		directory = filepath.Join(filepath.Dir(executable), "brokers")
		manifestPath = filepath.Join(directory, manifestName)
	}
	absoluteDir, err := localPath(directory)
	if err != nil {
		return artifactLocations{}, artifactError(directory, err)
	}
	absoluteManifest, err := localPath(manifestPath)
	if err != nil {
		return artifactLocations{}, artifactError(manifestPath, err)
	}
	return artifactLocations{directory: absoluteDir, manifest: absoluteManifest}, nil
}

func readManifest(ctx context.Context, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxManifestBytes {
		return nil, errors.New("manifest must be a nonempty regular file of at most one MiB")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(&contextReader{ctx: ctx, reader: file}, maxManifestBytes+1))
	if err != nil {
		return nil, err
	}
	return data, nil
}

func localBroker(ctx context.Context, settings *launchSettings, server *config.Server) (localExecutable, error) {
	override := server.Broker
	if override == "" {
		override = settings.localBroker
	}
	if override != "" {
		path, err := localPath(override)
		if err != nil {
			return localExecutable{}, err
		}
		info, err := os.Stat(path)
		if err != nil {
			return localExecutable{}, fmt.Errorf(
				"session: local broker %q; fix server.broker or local_broker: %w",
				path,
				err,
			)
		}
		if !info.Mode().IsRegular() {
			return localExecutable{}, fmt.Errorf(
				"session: local broker %q is not a regular executable: %w",
				path,
				os.ErrInvalid,
			)
		}
		return localExecutable{path: path}, nil
	}
	artifacts, err := resolveArtifacts(ctx, settings)
	if err != nil {
		return localExecutable{}, err
	}
	return prepareLocalArtifact(ctx, artifacts)
}

func localPath(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~\\") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, strings.TrimLeft(path[1:], "/\\"))
	}
	return filepath.Abs(path)
}

func artifactError(path string, cause error) error {
	return fmt.Errorf(
		"session: broker artifacts at %q: %w; set artifact_dir/manifest, or install the release's brokers directory beside systems-console",
		path,
		cause,
	)
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(data []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(data)
}
