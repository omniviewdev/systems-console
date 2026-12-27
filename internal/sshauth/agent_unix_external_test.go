//go:build unix

package sshauth_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/sshauth"
)

const authTestTimeout = 5 * time.Second

type agentOfferCase struct {
	name       string
	wantOffers int
	only       bool
	none       bool
}

func TestIdentitiesOnlyFiltersRealNativeAgentOffers(t *testing.T) {
	t.Parallel()

	cases := []agentOfferCase{
		{name: "public identity filters unrelated key", only: true, wantOffers: 1},
		{name: "explicit none suppresses all agent offers with identities only", only: true, none: true, wantOffers: 0},
		{name: "agent keys remain available without identities only", none: true, wantOffers: 2},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			exerciseAgentOffers(t, &test)
		})
	}
}

func exerciseAgentOffers(t *testing.T, test *agentOfferCase) {
	t.Helper()
	authAgent := startTestAgent(t, testKeyring(t, "agent-foreign", "agent-selected"))
	selected := testSigner(t, "agent-selected").PublicKey()
	offered := make([]string, 0, 2)
	target := startTestSSH(t, filteringSSHServer(selected, &offered))
	target.profile.AgentSocket, target.profile.IdentitiesOnly = authAgent.socket, test.only
	if !test.none {
		path := filepath.Join(privateTempDir(t), "selected.pub")
		writeTestFile(t, path, ssh.MarshalAuthorizedKey(selected))
		if modeErr := os.Chmod(path, 0o644); modeErr != nil {
			t.Fatal(modeErr)
		}
		target.profile.IdentityFiles = []string{path}
	}
	prompts := 0
	client, closer, err := sshauth.Build(
		t.Context(),
		&target.profile,
		promptFunc(func(_ context.Context, prompt sshauth.Prompt) (string, error) {
			prompts++
			if prompt.Kind != sshauth.Password || !prompt.Secret {
				return "", errors.New("unexpected prompt")
			}
			return "test-password", nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	if handshakeErr := testSSHHandshake(target.address, client); handshakeErr != nil {
		t.Fatal(handshakeErr)
	}
	if serverErr := <-target.done; serverErr != nil {
		t.Fatal(serverErr)
	}
	assertAgentOffers(t, test, offered, prompts)
}

func assertAgentOffers(t *testing.T, test *agentOfferCase, offered []string, prompts int) {
	t.Helper()
	if len(offered) != test.wantOffers {
		t.Fatalf("offered %d identities; want %d", len(offered), test.wantOffers)
	}
	if test.wantOffers == 0 && prompts != 1 || test.wantOffers != 0 && prompts != 0 {
		t.Fatal("authentication fallback did not match the explicitly selected identities")
	}
}

func testKeyring(t *testing.T, labels ...string) agent.Agent {
	t.Helper()
	keyring := agent.NewKeyring()
	for _, label := range labels {
		if addErr := keyring.Add(agent.AddedKey{PrivateKey: testPrivateKey(label)}); addErr != nil {
			t.Fatal(addErr)
		}
	}

	return keyring
}

func filteringSSHServer(selected ssh.PublicKey, offered *[]string) *ssh.ServerConfig {
	return &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, public ssh.PublicKey) (*ssh.Permissions, error) {
			*offered = append(*offered, string(public.Marshal()))
			if !bytes.Equal(public.Marshal(), selected.Marshal()) {
				return nil, errors.New("different test identity")
			}
			return &ssh.Permissions{}, nil
		},
		PasswordCallback: func(_ ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if string(password) != "test-password" {
				return nil, errors.New("incorrect test password")
			}
			return &ssh.Permissions{}, nil
		},
	}
}

func TestEncryptedIdentityUsesMatchingAgentWithoutPassphrase(t *testing.T) {
	t.Parallel()

	keyring := agent.NewKeyring()
	private := testPrivateKey("encrypted-agent")
	if err := keyring.Add(agent.AddedKey{PrivateKey: private}); err != nil {
		t.Fatal(err)
	}
	authAgent := startTestAgent(t, keyring)
	selected := testSigner(t, "encrypted-agent").PublicKey()
	target := startTestSSH(t, acceptingPublicKey(selected))
	target.profile.AgentSocket, target.profile.IdentitiesOnly = authAgent.socket, true
	path := filepath.Join(privateTempDir(t), "encrypted_identity")
	writeEncryptedIdentity(t, path, private)
	target.profile.IdentityFiles = []string{path}
	client, closer, err := sshauth.Build(
		t.Context(),
		&target.profile,
		promptFunc(func(context.Context, sshauth.Prompt) (string, error) {
			return "", errors.New("agent-backed identity must not ask for a passphrase")
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	if err = testSSHHandshake(target.address, client); err != nil {
		t.Fatal(err)
	}
	if err = <-target.done; err != nil {
		t.Fatal(err)
	}
}

func TestBuildClosesAgentOnLaterPassphraseFailure(t *testing.T) {
	t.Parallel()

	authAgent := startTestAgent(t, agent.NewKeyring())
	path := filepath.Join(privateTempDir(t), "encrypted_identity")
	writeEncryptedIdentity(t, path, testPrivateKey("no-agent-match"))
	profile := hostProfile(filepath.Join(privateTempDir(t), "known_hosts"))
	profile.AgentSocket, profile.IdentityFiles = authAgent.socket, []string{path}
	_, closer, err := sshauth.Build(t.Context(), &profile, nil)
	if closer != nil {
		closer.Close()
	}
	if err == nil {
		t.Fatal("encrypted identity without a UI prompter succeeded")
	}
	select {
	case <-authAgent.done:
	case <-time.After(authTestTimeout):
		t.Fatal("Build failure leaked its native agent connection")
	}
}

func TestCancellationUnblocksNativeAgentListAndClosesConnection(t *testing.T) {
	t.Parallel()

	listener := listenTestAgent(t)
	ready := make(chan struct{})
	serverDone := make(chan error, 1)
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			serverDone <- err
			return
		}
		defer connection.Close()
		if err = connection.SetDeadline(time.Now().Add(authTestTimeout)); err != nil {
			serverDone <- err
			return
		}
		var request [5]byte
		if _, err = io.ReadFull(connection, request[:]); err != nil {
			serverDone <- err
			return
		}
		close(ready)
		var extra [1]byte
		_, err = connection.Read(extra[:])
		serverDone <- err
	}()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	profile := hostProfile(filepath.Join(privateTempDir(t), "known_hosts"))
	profile.AgentSocket = listener.Addr().String()
	result := make(chan error, 1)
	go func() {
		_, closer, err := sshauth.Build(ctx, &profile, nil)
		if closer != nil {
			closer.Close()
		}
		result <- err
	}()
	select {
	case <-ready:
	case <-time.After(authTestTimeout):
		t.Fatal("agent did not receive its identity-list request")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("agent cancellation lost the caller's cancellation: %v", err)
		}
	case <-time.After(authTestTimeout):
		t.Fatal("cancellation left Build blocked in the SSH agent")
	}
	if err := <-serverDone; !errors.Is(err, io.EOF) {
		t.Fatalf("cancellation did not close the native agent connection: %v", err)
	}
}

func TestUIHandlesEncryptedKeyPassphraseRetries(t *testing.T) {
	t.Parallel()

	private := testPrivateKey("encrypted-ui")
	public := testSigner(t, "encrypted-ui").PublicKey()
	target := startTestSSH(t, acceptingPublicKey(public))
	path := filepath.Join(privateTempDir(t), "encrypted_identity")
	writeEncryptedIdentity(t, path, private)
	target.profile.IdentityFiles = []string{path}
	attempts := 0
	client, closer, err := sshauth.Build(
		t.Context(),
		&target.profile,
		promptFunc(func(_ context.Context, prompt sshauth.Prompt) (string, error) {
			attempts++
			if prompt.Kind != sshauth.Passphrase || !prompt.Secret {
				return "", errors.New("wrong prompt kind")
			}
			if attempts == 1 {
				return "wrong", nil
			}
			return "test-passphrase", nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	if handshakeErr := testSSHHandshake(target.address, client); handshakeErr != nil {
		t.Fatal(handshakeErr)
	}
	if serverErr := <-target.done; serverErr != nil || attempts != 2 {
		t.Fatalf("passphrase retry did not authenticate: attempts=%d error=%v", attempts, serverErr)
	}
}

func TestKeyboardInteractiveBoundsAndEcho(t *testing.T) {
	t.Parallel()

	for _, excessive := range []bool{false, true} {
		t.Run(strconv.FormatBool(excessive), func(t *testing.T) {
			t.Parallel()
			exerciseKeyboardChallenge(t, excessive)
		})
	}
}

func exerciseKeyboardChallenge(t *testing.T, excessive bool) {
	t.Helper()
	target := startTestSSH(t, mfaSSHServer(excessive))
	asked := make([]sshauth.Prompt, 0, 2)
	client, closer, err := sshauth.Build(
		t.Context(),
		&target.profile,
		promptFunc(func(_ context.Context, prompt sshauth.Prompt) (string, error) {
			asked = append(asked, prompt)
			if len(asked) == 1 {
				return "123456", nil
			}
			return "workstation", nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	handshakeErr := testSSHHandshake(target.address, client)
	<-target.done
	if excessive {
		if handshakeErr == nil || len(asked) != 0 {
			t.Fatal("excessive challenge reached the UI or authenticated")
		}
		return
	}
	if handshakeErr != nil || len(asked) != 2 || asked[0].Kind != sshauth.Challenge || !asked[0].Secret ||
		asked[1].Secret {
		t.Fatalf("keyboard-interactive UI did not preserve challenge secrecy and echo: %v", handshakeErr)
	}
}

func mfaSSHServer(excessive bool) *ssh.ServerConfig {
	return &ssh.ServerConfig{
		KeyboardInteractiveCallback: func(_ ssh.ConnMetadata, challenge ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			questions, echoes := []string{"One-time code:", "Device label:"}, []bool{false, true}
			if excessive {
				questions, echoes = make([]string, 17), make([]bool, 17)
			}
			answers, err := challenge("MFA", "Authenticate this connection.", questions, echoes)
			if err != nil {
				return nil, err
			}
			if len(answers) != 2 || answers[0] != "123456" || answers[1] != "workstation" {
				return nil, errors.New("unexpected MFA answers")
			}
			return &ssh.Permissions{}, nil
		},
	}
}

type promptFunc func(context.Context, sshauth.Prompt) (string, error)

func (ask promptFunc) Ask(ctx context.Context, prompt sshauth.Prompt) (string, error) {
	return ask(ctx, prompt)
}

func testPrivateKey(label string) ed25519.PrivateKey {
	seed := sha256.Sum256([]byte(label))
	return ed25519.NewKeyFromSeed(seed[:])
}

func writeEncryptedIdentity(t *testing.T, path string, private ed25519.PrivateKey) {
	t.Helper()
	block, err := ssh.MarshalPrivateKeyWithPassphrase(private, "test only", []byte("test-passphrase"))
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, pem.EncodeToMemory(block))
}

func acceptingPublicKey(wanted ssh.PublicKey) *ssh.ServerConfig {
	return &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, public ssh.PublicKey) (*ssh.Permissions, error) {
			if !bytes.Equal(public.Marshal(), wanted.Marshal()) {
				return nil, errors.New("different test identity")
			}
			return &ssh.Permissions{}, nil
		},
	}
}

func listenTestAgent(t *testing.T) net.Listener {
	t.Helper()
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	// Darwin's short Unix-socket path limit rules out long testing.TempDir paths.
	path := filepath.Join(string(filepath.Separator), "tmp", "scauth-"+hex.EncodeToString(random[:]))
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	if err = os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	return listener
}

type testAgentFixture struct {
	done   <-chan error
	socket string
}

type testSSHFixture struct {
	done    <-chan error
	address string
	profile config.Server
}

func startTestAgent(t *testing.T, keyring agent.Agent) testAgentFixture {
	t.Helper()
	listener := listenTestAgent(t)
	done := make(chan error, 1)
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer connection.Close()
		done <- agent.ServeAgent(keyring, connection)
	}()
	return testAgentFixture{done: done, socket: listener.Addr().String()}
}

func startTestSSH(t *testing.T, serverConfig *ssh.ServerConfig) testSSHFixture {
	t.Helper()
	host := testSigner(t, "loopback-host")
	serverConfig.AddHostKey(host)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	done := make(chan error, 1)
	go func() {
		connection, acceptErr := listener.Accept()
		if acceptErr != nil {
			done <- acceptErr
			return
		}
		defer connection.Close()
		if deadlineErr := connection.SetDeadline(time.Now().Add(authTestTimeout)); deadlineErr != nil {
			done <- deadlineErr
			return
		}
		server, _, _, handshakeErr := ssh.NewServerConn(connection, serverConfig)
		if handshakeErr != nil {
			done <- handshakeErr
			return
		}
		defer server.Close()
		// The client owns normal shutdown. Closing here would race its checked Close.
		if waitErr := server.Wait(); waitErr != nil && !errors.Is(waitErr, io.EOF) {
			done <- waitErr
			return
		}
		done <- nil
	}()
	address := listener.Addr().String()
	path := filepath.Join(privateTempDir(t), "known_hosts")
	writeTestFile(t, path, []byte(hostLine(address, host.PublicKey())))
	profile := hostProfile(path)
	hostname, portText, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil {
		t.Fatal(err)
	}
	profile.Host, profile.Port = hostname, uint16(port)
	return testSSHFixture{done: done, address: address, profile: profile}
}

func testSSHHandshake(address string, client *ssh.ClientConfig) error {
	connection, err := net.DialTimeout("tcp", address, authTestTimeout)
	if err != nil {
		return err
	}
	defer connection.Close()
	if deadlineErr := connection.SetDeadline(time.Now().Add(authTestTimeout)); deadlineErr != nil {
		return deadlineErr
	}
	sshConnection, _, _, err := ssh.NewClientConn(connection, address, client)
	if err != nil {
		return err
	}
	return sshConnection.Close()
}

func TestExplicitCertificateUsesCertificateOnlyAgentIdentity(t *testing.T) {
	t.Parallel()

	private := testPrivateKey("certificate-agent")
	public := testSigner(t, "certificate-agent").PublicKey()
	certificate := &ssh.Certificate{
		Key: public, CertType: ssh.UserCert, ValidPrincipals: []string{"tester"},
		ValidBefore: ssh.CertTimeInfinity,
	}
	if err := certificate.SignCert(rand.Reader, testSigner(t, "agent-user-ca")); err != nil {
		t.Fatal(err)
	}
	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: private, Certificate: certificate}); err != nil {
		t.Fatal(err)
	}
	authAgent := startTestAgent(t, keyring)
	target := startTestSSH(t, acceptingPublicKey(certificate))
	target.profile.AgentSocket, target.profile.IdentitiesOnly = authAgent.socket, true
	directory := privateTempDir(t)
	identityPath := filepath.Join(directory, "encrypted_identity")
	certificatePath := filepath.Join(directory, "explicit-cert.pub")
	writeEncryptedIdentity(t, identityPath, private)
	writeTestFile(t, certificatePath, ssh.MarshalAuthorizedKey(certificate))
	target.profile.IdentityFiles, target.profile.CertificateFiles = []string{identityPath}, []string{certificatePath}
	client, closer, err := sshauth.Build(
		t.Context(),
		&target.profile,
		promptFunc(func(context.Context, sshauth.Prompt) (string, error) {
			return "", errors.New("a matching certificate agent must not unlock the local private key")
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	if err = testSSHHandshake(target.address, client); err != nil {
		t.Fatal(err)
	}
	if err = <-target.done; err != nil {
		t.Fatal(err)
	}
}

func assertSSHAuthentication(t *testing.T, address string, client *ssh.ClientConfig, serverDone <-chan error) {
	t.Helper()
	if handshakeErr := testSSHHandshake(address, client); handshakeErr != nil {
		t.Fatal(handshakeErr)
	}
	if serverErr := <-serverDone; serverErr != nil {
		t.Fatal(serverErr)
	}
}
