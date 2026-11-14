package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"
)

const (
	maxConfigBytes = 1 << 20
	serverIDBytes  = 16
)

// Default returns settings without targets, filesystem authority, or implicit broker paths.
// Artifact paths remain unset until the operator configures or resolves them.
func Default(home string) Settings {
	return Settings{
		SSHConfig: filepath.Join(home, ".ssh", "config"),
		Theme:     "auto",
		Version:   Version,
		Mouse:     true,
	}
}

// Load reads one bounded, versioned JSON document into independently owned settings.
// Object members must have unique canonical lowercase ASCII snake_case names.
// A missing file returns local defaults without creating files or granting authority.
func Load(path string) (Settings, error) {
	if path == "" {
		return Settings{}, errors.New("config: configuration path is required")
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return localDefaults()
	}
	if err != nil {
		return Settings{}, fmt.Errorf("config: inspect configuration: %w", err)
	}
	if !info.Mode().IsRegular() {
		return Settings{}, errors.New("config: configuration must be a regular file, not a symlink or device")
	}
	if info.Size() > maxConfigBytes {
		return Settings{}, fmt.Errorf("config: configuration exceeds %d bytes", maxConfigBytes)
	}
	file, err := os.Open(path)
	if err != nil {
		return Settings{}, fmt.Errorf("config: open configuration: %w", err)
	}
	data, readErr := readConfiguration(file, info)
	closeErr := file.Close()
	if err = errors.Join(readErr, closeErr); err != nil {
		return Settings{}, fmt.Errorf("config: read configuration: %w", err)
	}

	return decodeConfiguration(data)
}

// Save validates before touching disk and atomically replaces only the named configuration.
// Existing directories must be owned by the current user and private; Save never changes their permissions.
func Save(path string, settings *Settings) error {
	if err := Validate(settings); err != nil {
		return err
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return fmt.Errorf("config: encode configuration: %w", err)
	}
	if len(data) > maxConfigBytes {
		return fmt.Errorf("config: encoded configuration exceeds %d bytes", maxConfigBytes)
	}
	if path == "" {
		return errors.New("config: configuration path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("config: resolve configuration location: %w", err)
	}
	name := filepath.Base(absolute)
	if name == "." || !filepath.IsLocal(name) {
		return errors.New("config: configuration path must name a file")
	}
	root, err := openSaveDirectory(filepath.Dir(absolute), true)
	if err != nil {
		return fmt.Errorf("config: open private configuration directory: %w", err)
	}
	saveErr := saveAtomic(root, name, data)
	closeErr := root.Close()
	if err = errors.Join(saveErr, closeErr); err != nil {
		return fmt.Errorf("config: save configuration: %w", err)
	}

	return nil
}

// NewServerID returns a cryptographically random, portable profile identifier.
func NewServerID() (string, error) {
	var random [serverIDBytes]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", fmt.Errorf("config: generate server identifier: %w", err)
	}

	return hex.EncodeToString(random[:]), nil
}

func localDefaults() (Settings, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Settings{}, fmt.Errorf("config: resolve local home directory: %w", err)
	}

	return Default(home), nil
}

func readConfiguration(file *os.File, expected os.FileInfo) ([]byte, error) {
	actual, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !actual.Mode().IsRegular() || !os.SameFile(expected, actual) {
		return nil, errors.New("configuration changed while opening; retry after checking its path")
	}
	if permissionErr := checkOwnedPermissions(file, false); permissionErr != nil {
		return nil, permissionErr
	}
	data, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxConfigBytes {
		return nil, fmt.Errorf("configuration exceeds %d bytes", maxConfigBytes)
	}

	return data, nil
}

func decodeConfiguration(data []byte) (Settings, error) {
	if !utf8.Valid(data) {
		return Settings{}, errors.New("config: JSON must contain valid UTF-8")
	}
	if structureErr := validateJSONStructure(data); structureErr != nil {
		return Settings{}, structureErr
	}
	settings, err := localDefaults()
	if err != nil {
		return Settings{}, err
	}
	// Version must be explicit, even though omitted presentation fields use defaults.
	settings.Version = 0
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&settings); err != nil {
		return Settings{}, fmt.Errorf("config: decode configuration JSON: %w", err)
	}
	if validationErr := Validate(&settings); validationErr != nil {
		return Settings{}, validationErr
	}

	return settings, nil
}

func openSaveDirectory(path string, private bool) (*os.Root, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return createSaveDirectory(path)
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("directory must not be a symlink or non-directory")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	if err = checkDirectory(root, info, private); err != nil {
		return nil, errors.Join(err, root.Close())
	}

	return root, nil
}

func createSaveDirectory(path string) (*os.Root, error) {
	parent := filepath.Dir(path)
	if parent == path {
		return nil, errors.New("configuration directory has no existing parent")
	}
	root, err := openSaveDirectory(parent, false)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(path)
	if err = createPrivateDirectory(root, name); err != nil {
		return nil, errors.Join(fmt.Errorf("create private directory: %w", err), root.Close())
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, errors.Join(err, root.Close())
	}
	child, err := root.OpenRoot(name)
	if err != nil {
		return nil, errors.Join(err, root.Close())
	}
	checkErr := checkDirectory(child, info, true)
	if err = errors.Join(checkErr, root.Close()); err != nil {
		return nil, errors.Join(err, child.Close())
	}

	return child, nil
}

func checkDirectory(root *os.Root, expected os.FileInfo, private bool) error {
	file, err := root.Open(".")
	if err != nil {
		return err
	}
	actual, statErr := file.Stat()
	if statErr != nil {
		return errors.Join(statErr, file.Close())
	}
	if !actual.IsDir() || !os.SameFile(expected, actual) {
		return errors.Join(errors.New("directory changed while opening; check its path"), file.Close())
	}
	permissionErr := checkOwnedPermissions(file, private)

	return errors.Join(permissionErr, file.Close())
}

func saveAtomic(root *os.Root, name string, data []byte) error {
	if err := checkExistingTarget(root, name); err != nil {
		return err
	}
	identifier, err := NewServerID()
	if err != nil {
		return err
	}
	temporary := ".systems-console-" + identifier + ".tmp"
	file, err := createPrivateTemporary(root, temporary)
	if err != nil {
		return fmt.Errorf("create private temporary file: %w", err)
	}
	writeErr := writeTemporary(file, data)
	closeErr := file.Close()
	if err = errors.Join(writeErr, closeErr); err != nil {
		return errors.Join(fmt.Errorf("write temporary configuration: %w", err), root.Remove(temporary))
	}
	if err = checkExistingTarget(root, name); err != nil {
		return errors.Join(err, root.Remove(temporary))
	}
	if err = root.Rename(temporary, name); err != nil {
		return errors.Join(fmt.Errorf("replace configuration atomically: %w", err), root.Remove(temporary))
	}

	return nil
}

func writeTemporary(file *os.File, data []byte) error {
	if err := checkOwnedPermissions(file, true); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}

	return nil
}

func checkExistingTarget(root *os.Root, name string) error {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect existing configuration: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("refusing to replace a symlink, directory, or device")
	}
	file, err := root.Open(name)
	if err != nil {
		return fmt.Errorf("open existing configuration: %w", err)
	}
	actual, statErr := file.Stat()
	if statErr != nil {
		return errors.Join(statErr, file.Close())
	}
	if !os.SameFile(info, actual) {
		return errors.Join(errors.New("configuration changed while opening; check its path"), file.Close())
	}
	permissionErr := checkOwnedPermissions(file, false)

	return errors.Join(permissionErr, file.Close())
}
