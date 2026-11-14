// Package sshconfig discovers local OpenSSH profiles without running commands or contacting hosts.
// It resolves a deliberately static subset; incompatible security settings require a manual profile.
package sshconfig

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"

	"github.com/omniviewdev/systems-console/internal/config"
)

const (
	maxFiles         = 128
	maxDepth         = 8
	maxBytes         = 2 * 1024 * 1024
	maxAliases       = 256
	maxLineBytes     = 16 * 1024
	maxTokenBytes    = 4096
	maxTokens        = 128
	defaultSSHPort   = 22
	scannerBuffer    = 4096
	noneValue        = "none"
	hostKeyword      = "host"
	userKeyword      = "user"
	proxyJumpKeyword = "proxyjump"
	proxyOption      = "proxy"
)

// Host identifies one explicit, literal Host alias in local configuration.
// Warning describes settings that static resolution cannot safely import.
type Host struct {
	Alias   string
	Source  string
	Warning string
	Line    int
}

// IncompatibilityError identifies configuration that cannot be faithfully and safely imported.
// No command, name lookup, or transport fallback is attempted.
type IncompatibilityError struct {
	Source    string
	Directive string
	Reason    string
	Line      int
}

func (e *IncompatibilityError) Error() string {
	return fmt.Sprintf("%s:%d: incompatible ssh_config %s: %s; use a manual profile",
		e.Source, e.Line, e.Directive, e.Reason)
}

// Discover reads a bounded local configuration tree and lists literal aliases in textual order.
// A missing root configuration returns an empty inventory. Syntax and include errors are fatal.
func Discover(ctx context.Context, path string) ([]Host, error) {
	tree, local, err := load(ctx, path)
	if errors.Is(err, os.ErrNotExist) && tree == nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for index := range tree.hosts {
		if err = ctx.Err(); err != nil {
			return nil, fmt.Errorf("discover SSH configuration: %w", err)
		}
		_, resolveErr := tree.resolve(ctx, local, jumpTarget{host: tree.hosts[index].Alias}, true)
		if resolveErr != nil {
			if err = ctx.Err(); err != nil {
				return nil, fmt.Errorf("discover SSH configuration: %w", err)
			}
			tree.hosts[index].Warning = resolveErr.Error()
		}
	}
	return tree.hosts, nil
}

// Resolve imports one discovered alias without granting filesystem, process, or service authority.
// Missing configurations, unknown aliases, and incompatible effective settings return errors.
func Resolve(ctx context.Context, path, alias string) (config.Server, error) {
	if err := validAlias(alias); err != nil {
		return config.Server{}, fmt.Errorf("invalid SSH alias: %w", err)
	}
	tree, local, err := load(ctx, path)
	if err != nil {
		return config.Server{}, err
	}
	for index := range tree.hosts {
		if tree.hosts[index].Alias == alias {
			return tree.resolve(ctx, local, jumpTarget{host: tree.hosts[index].Alias}, true)
		}
	}
	return config.Server{}, fmt.Errorf("SSH alias %q is not explicitly declared in %s", alias, tree.source)
}

// ResolveJump resolves one ProxyJump reference using the same bounded configuration and safety policy.
// Explicit users and ports override configuration before Match evaluation and token expansion.
// Undeclared endpoints still receive all matching wildcard/default settings; no raw transport fallback is needed.
// SourceLine is zero for an endpoint without an active literal Host declaration.
func ResolveJump(ctx context.Context, path, reference string) (config.Server, error) {
	target, err := parseJump(reference)
	if err != nil {
		return config.Server{}, fmt.Errorf("invalid SSH jump reference: %w", err)
	}
	tree, local, err := load(ctx, path)
	if err != nil {
		return config.Server{}, err
	}
	return tree.resolve(ctx, local, target, false)
}

func stableID(source, alias string) string {
	digest := sha256.Sum256([]byte(source + "\x00" + alias))
	const idBytes = 16
	return "ssh-" + hex.EncodeToString(digest[:idBytes])
}

type localIdentity struct {
	home     string
	username string
	uid      string
	hostname string
}

func selectedLocalIdentity() (localIdentity, error) {
	current, err := user.Current()
	if err != nil {
		return localIdentity{}, fmt.Errorf("read local SSH user: %w", err)
	}
	if current.HomeDir == "" || current.Username == "" {
		return localIdentity{}, errors.New("local SSH user has no home directory or username")
	}
	hostname, err := os.Hostname()
	if err != nil {
		return localIdentity{}, fmt.Errorf("read local hostname: %w", err)
	}
	return localIdentity{
		home: current.HomeDir, username: current.Username, uid: current.Uid, hostname: hostname,
	}, nil
}

func configPath(path string, local localIdentity) (string, error) {
	if path == "" {
		path = filepath.Join(local.home, ".ssh", "config")
	}
	expanded, err := expandHome(path, local.home)
	if err != nil {
		return "", fmt.Errorf("SSH configuration path: %w", err)
	}
	if err = validText(expanded); err != nil {
		return "", fmt.Errorf("SSH configuration path: %w", err)
	}
	absolute, err := filepath.Abs(expanded)
	if err != nil {
		return "", fmt.Errorf("SSH configuration path: %w", err)
	}
	return absolute, nil
}
