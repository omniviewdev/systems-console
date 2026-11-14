// Package sshauth builds strict SSH authentication without reading from the terminal.
// It supports a constrained OpenSSH profile, not arbitrary OpenSSH configuration.
// Security-key private files, external key providers, agent forwarding, and command-based
// authentication are unsupported. Security keys already loaded in an agent remain usable.
package sshauth

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/omniviewdev/systems-console/internal/config"
)

const (
	disabledOption = "none"
	maxFiles       = 32
	sshTimeout     = 30 * time.Second
)

// Build prepares authentication and host verification without dialing the target.
// The caller must close the returned closer, including after a failed handshake.
// Cancellation also closes the owned agent connection. A Prompter must honor its context.
// Nil identity and trust lists select standard defaults; non-nil empty lists do not.
func Build(ctx context.Context, server *config.Server, prompter Prompter) (*ssh.ClientConfig, io.Closer, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if server == nil || server.Local || server.Host == "" || server.User == "" {
		return nil, nil, errors.New("sshauth: a remote host and SSH user are required")
	}
	if len(server.User) > maxPromptText || strings.ContainsAny(server.User, "\x00\r\n") {
		return nil, nil, errors.New("sshauth: unsupported SSH username")
	}
	verification, err := buildHostVerification(ctx, server)
	if err != nil {
		return nil, nil, err
	}
	prompts := &promptBudget{prompter: prompter, remaining: maxPrompts}
	identities, err := loadIdentities(ctx, server.IdentityFiles)
	if err != nil {
		return nil, nil, err
	}
	defer clearIdentities(identities)
	certificates, err := loadCertificates(ctx, server.CertificateFiles, identities)
	if err != nil {
		return nil, nil, err
	}
	owned, agents, err := connectAgent(ctx, server, identities, certificates)
	if err != nil {
		return nil, nil, err
	}
	signers, err := authenticationSigners(ctx, identities, certificates, agents, server.IdentitiesOnly, prompts)
	if err != nil {
		return nil, nil, errors.Join(err, owned.Close())
	}
	if cancelErr := ctx.Err(); cancelErr != nil {
		return nil, nil, errors.Join(cancelErr, owned.Close())
	}
	algorithms := ssh.SupportedAlgorithms()
	client := &ssh.ClientConfig{
		User:              server.User,
		HostKeyCallback:   verification,
		HostKeyAlgorithms: algorithms.HostKeys,
		Timeout:           sshTimeout,
		Auth:              authenticationMethods(ctx, signers, prompts),
	}
	client.KeyExchanges = algorithms.KeyExchanges
	client.Ciphers = algorithms.Ciphers
	client.MACs = algorithms.MACs

	return client, owned, nil
}

func authenticationMethods(ctx context.Context, signers []ssh.Signer, prompts *promptBudget) []ssh.AuthMethod {
	methods := make([]ssh.AuthMethod, 0, authMethodCount)
	if len(signers) != 0 {
		methods = append(methods, ssh.PublicKeysCallback(func() ([]ssh.Signer, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return signers, nil
		}))
	}
	if prompts.prompter != nil {
		methods = append(methods,
			ssh.RetryableAuthMethod(ssh.KeyboardInteractive(prompts.challenge(ctx)), maxAuthAttempts),
			ssh.RetryableAuthMethod(ssh.PasswordCallback(func() (string, error) {
				return prompts.ask(ctx, Prompt{
					Kind:    Password,
					Title:   "SSH password",
					Message: "Enter the password for this SSH connection.",
					Secret:  true,
				})
			}), maxAuthAttempts),
		)
	}

	return methods
}
