package sshauth

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/omniviewdev/systems-console/internal/config"
)

const (
	maxAgentIdentities = 64
	maxAgentKeyBytes   = 1 << 20
)

type agentConnection interface {
	io.ReadWriteCloser
	SetDeadline(time.Time) error
}

type ownedAgent struct {
	connection agentConnection
	err        error
	stop       func() bool
	mutex      sync.Mutex
	once       sync.Once
}

func (a *ownedAgent) Close() error {
	a.once.Do(func() {
		if a.stop != nil {
			a.stop()
		}
		if a.connection == nil {
			return
		}
		closeErr := a.connection.Close()
		if closeErr != nil && !errors.Is(closeErr, net.ErrClosed) && !errors.Is(closeErr, os.ErrClosed) {
			a.err = errors.New("sshauth: closing the SSH agent connection failed")
		}
	})

	return a.err
}

func (a *ownedAgent) operation(ctx context.Context, perform func() error) error {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline := time.Now().Add(sshTimeout)
	if canceled, exists := ctx.Deadline(); exists && canceled.Before(deadline) {
		deadline = canceled
	}
	if err := a.connection.SetDeadline(deadline); err != nil {
		return errors.New("sshauth: the SSH agent transport cannot enforce operation deadlines")
	}
	err := perform()
	if canceled := ctx.Err(); canceled != nil {
		return canceled
	}
	if err != nil {
		return errors.New("sshauth: the SSH agent operation failed")
	}

	return nil
}

func connectAgent(
	ctx context.Context,
	server *config.Server,
	identities []identity,
	certificates []certificateFile,
) (*ownedAgent, []ssh.Signer, error) {
	owned := &ownedAgent{}
	path := server.AgentSocket
	if strings.EqualFold(path, disabledOption) {
		return owned, nil, nil
	}
	if path == "" {
		path = os.Getenv("SSH_AUTH_SOCK")
	}
	if path == "" {
		return owned, nil, nil
	}
	connection, err := dialNativeAgent(ctx, path)
	if err != nil {
		return nil, nil, agentFailure(ctx, "cannot connect to the configured native SSH agent")
	}
	owned.connection = connection
	owned.stop = context.AfterFunc(ctx, func() { _ = connection.Close() })
	remote := agent.NewClient(connection)
	var keys []*agent.Key
	err = owned.operation(ctx, func() error {
		listed, listErr := remote.List()
		keys = listed
		return listErr
	})
	if err != nil {
		return nil, nil, errors.Join(err, owned.Close())
	}
	selected, err := selectAgentSigners(ctx, owned, remote, keys, identities, certificates, server.IdentitiesOnly)
	if err != nil {
		return nil, nil, errors.Join(err, owned.Close())
	}

	return owned, selected, nil
}

func selectAgentSigners(
	ctx context.Context,
	owned *ownedAgent,
	remote agent.ExtendedAgent,
	keys []*agent.Key,
	identities []identity,
	certificates []certificateFile,
	only bool,
) ([]ssh.Signer, error) {
	if len(keys) > maxAgentIdentities {
		return nil, errors.New("sshauth: the SSH agent returned too many identities")
	}
	allowed := agentAllowlist(identities, certificates)
	selected := make([]ssh.Signer, 0, len(keys))
	totalBytes := 0
	for _, key := range keys {
		if key == nil {
			return nil, errors.New("sshauth: the SSH agent returned an invalid identity")
		}
		totalBytes += len(key.Blob)
		if len(key.Blob) > maxKeyBytes || totalBytes > maxAgentKeyBytes {
			return nil, errors.New("sshauth: SSH agent identity data exceeds the supported bounds")
		}
		if _, permitted := allowed[string(key.Blob)]; only && !permitted {
			continue
		}
		public, err := ssh.ParsePublicKey(key.Blob)
		if err != nil {
			return nil, errors.New("sshauth: the SSH agent returned an unsupported or invalid identity")
		}
		if certificate, certified := public.(*ssh.Certificate); certified && certificate.CertType != ssh.UserCert {
			return nil, errors.New("sshauth: the SSH agent returned a non-user certificate")
		}
		signer, err := secureSigner(ctx, &nativeAgentSigner{public: public, owner: owned, remote: remote, ctx: ctx})
		if err != nil {
			return nil, errors.New("sshauth: a selected SSH agent identity uses an unsupported or insecure key")
		}
		selected = append(selected, signer)
	}

	return selected, nil
}

func agentAllowlist(identities []identity, certificates []certificateFile) map[string]struct{} {
	allowed := make(map[string]struct{}, len(identities)+len(certificates)*certificateKeyCount)
	for index := range identities {
		if identities[index].public != nil {
			allowed[string(identities[index].public.Marshal())] = struct{}{}
		}
	}
	for index := range certificates {
		allowed[string(certificates[index].key.Marshal())] = struct{}{}
		allowed[string(certificates[index].key.Key.Marshal())] = struct{}{}
	}

	return allowed
}

const certificateKeyCount = 2

type nativeAgentSigner struct {
	public ssh.PublicKey
	owner  *ownedAgent
	remote agent.ExtendedAgent
	ctx    context.Context
}

func (s *nativeAgentSigner) PublicKey() ssh.PublicKey {
	return s.public
}

func (s *nativeAgentSigner) Sign(random io.Reader, data []byte) (*ssh.Signature, error) {
	algorithm := plainPublic(s.public).Type()
	if algorithm == ssh.KeyAlgoRSA {
		algorithm = ssh.KeyAlgoRSASHA512
	}
	return s.SignWithAlgorithm(random, data, algorithm)
}

func (s *nativeAgentSigner) SignWithAlgorithm(_ io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	var flags agent.SignatureFlags
	if plainPublic(s.public).Type() == ssh.KeyAlgoRSA {
		switch algorithm {
		case ssh.KeyAlgoRSASHA512:
			flags = agent.SignatureFlagRsaSha512
		case ssh.KeyAlgoRSASHA256:
			flags = agent.SignatureFlagRsaSha256
		default:
			return nil, errors.New("sshauth: insecure or unsupported RSA agent signature request")
		}
	} else if algorithm != plainPublic(s.public).Type() {
		return nil, errors.New("sshauth: unsupported SSH agent signature request")
	}
	var signature *ssh.Signature
	err := s.owner.operation(s.ctx, func() error {
		signed, signErr := s.remote.SignWithFlags(s.public, data, flags)
		signature = signed
		return signErr
	})
	if err != nil {
		return nil, err
	}
	if signature == nil || signature.Format != algorithm {
		return nil, errors.New("sshauth: SSH agent returned an unexpected signature algorithm")
	}

	return signature, nil
}

func agentFailure(ctx context.Context, message string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.New("sshauth: " + message)
}
