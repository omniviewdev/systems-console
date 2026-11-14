package sshconfig

import (
	"errors"
	"fmt"
	"path/filepath"
)

// KnownHostsFiles keeps user and global trust classes separate so explicit disables are preserved.
type KnownHostsFiles struct {
	User   []string
	Global []string
}

// KnownHostsDefaults returns native local OpenSSH trust paths for the selected home directory.
// It does not read trust databases, collect environment variables, or grant broker filesystem access.
// A failed native global-directory lookup returns an error rather than a guessed fallback.
func KnownHostsDefaults(home string) (KnownHostsFiles, error) {
	userFiles, err := userKnownHostsDefaults(home)
	if err != nil {
		return KnownHostsFiles{}, err
	}
	globalFiles, err := globalKnownHostsDefaults()
	if err != nil {
		return KnownHostsFiles{}, fmt.Errorf("resolve native global known-hosts defaults: %w", err)
	}
	return KnownHostsFiles{User: userFiles, Global: globalFiles}, nil
}

func userKnownHostsDefaults(home string) ([]string, error) {
	if !filepath.IsAbs(home) {
		return nil, errors.New("known-hosts defaults require an absolute selected local home directory")
	}
	if err := validText(home); err != nil {
		return nil, fmt.Errorf("known-hosts defaults require a valid selected local home directory: %w", err)
	}
	return []string{
		filepath.Join(home, ".ssh", "known_hosts"),
		filepath.Join(home, ".ssh", "known_hosts2"),
	}, nil
}
