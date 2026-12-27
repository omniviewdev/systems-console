package session_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/session"
)

// transportTimeout bounds one wait on a loopback fixture. Waits that pass in milliseconds still fail
// under heavy load with a fixed short limit, so the limit scales with the test deadline instead.
func transportTimeout(t *testing.T) time.Duration {
	t.Helper()
	const floor, ceiling = 3 * time.Second, 60 * time.Second
	deadline, ok := t.Deadline()
	if !ok {
		return ceiling
	}
	return min(max(time.Until(deadline)/8, floor), ceiling)
}

type sshCredentials struct {
	signer ssh.Signer
	path   string
}

type sshFixture struct {
	listener  net.Listener
	raw       net.Conn
	commands  chan string
	handshake chan struct{}
	done      chan struct{}
	mu        sync.Mutex
}

func TestCancellationClosesNativeSocketAndNestedSSHHandshakes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		hops int
	}{
		{name: "direct-target"},
		{name: "target-through-jump", hops: 1},
		{name: "second-hop-through-jump", hops: 2},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			credentials := makeSSHCredentials(t, nil)
			fixture := startSSHFixture(t, credentials, test.hops == 0)
			server := fixtureServer(t, fixture, credentials)
			directory := privateTempDir(t)
			writeRelease(t, directory, []byte("never executed during SSH handshake"))
			settings := config.Settings{ArtifactDir: directory}
			if test.hops != 0 {
				settings.SSHConfig = writeJumpConfig(t, &server)
				server.ProxyJump = []string{"first"}
				if test.hops > 1 {
					server.ProxyJump = append(server.ProxyJump, "second")
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			result := make(chan error, 1)
			go func() {
				opened, err := session.Open(ctx, &settings, &server, nil)
				if opened != nil {
					_ = opened.Close()
				}
				result <- err
			}()
			awaitFixture(t, fixture.handshake, fixture.done, "client SSH version")
			cancel()
			select {
			case err := <-result:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("handshake cancellation lost context error: %v", err)
				}
			case <-time.After(transportTimeout(t)):
				t.Fatal("Open did not unblock after cancellation")
			}
			awaitFixture(t, fixture.done, nil, "owned SSH route closure")
		})
	}
}

func makeSSHCredentials(t *testing.T, passphrase []byte) *sshCredentials {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	var encoded *pem.Block
	if len(passphrase) == 0 {
		encoded, err = ssh.MarshalPrivateKey(private, "session-test")
	} else {
		encoded, err = ssh.MarshalPrivateKeyWithPassphrase(private, "session-test", passphrase)
	}
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(privateTempDir(t), "identity")
	if err = os.WriteFile(path, pem.EncodeToMemory(encoded), 0o600); err != nil {
		t.Fatal(err)
	}
	return &sshCredentials{signer: signer, path: path}
}

func startSSHFixture(t *testing.T, credentials *sshCredentials, stallBanner bool) *sshFixture {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fixture := &sshFixture{
		listener: listener, commands: make(chan string, 1), handshake: make(chan struct{}), done: make(chan struct{}),
	}
	t.Cleanup(func() {
		_ = listener.Close()
		fixture.mu.Lock()
		if fixture.raw != nil {
			_ = fixture.raw.Close()
		}
		fixture.mu.Unlock()
	})
	go fixture.serve(credentials, stallBanner)
	return fixture
}

func (f *sshFixture) serve(credentials *sshCredentials, stallBanner bool) {
	defer close(f.done)
	raw, err := f.listener.Accept()
	if err != nil {
		return
	}
	defer raw.Close()
	f.mu.Lock()
	f.raw = raw
	f.mu.Unlock()
	if stallBanner {
		f.stallHandshake(raw)
		return
	}
	settings := ssh.ServerConfig{
		PublicKeyCallback: func(metadata ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if metadata.User() != "test" || !bytes.Equal(key.Marshal(), credentials.signer.PublicKey().Marshal()) {
				return nil, errors.New("unexpected test identity")
			}
			return &ssh.Permissions{}, nil
		},
	}
	settings.AddHostKey(credentials.signer)
	connection, channels, requests, err := ssh.NewServerConn(raw, &settings)
	if err != nil {
		return
	}
	defer connection.Close()
	go ssh.DiscardRequests(requests)
	executions := 0
	for incoming := range channels {
		channel, channelRequests, acceptErr := incoming.Accept()
		if acceptErr != nil {
			return
		}
		switch incoming.ChannelType() {
		case "direct-tcpip":
			go ssh.DiscardRequests(channelRequests)
			f.stallHandshake(channel)
			_ = channel.Close()
		case "session":
			executions++
			f.serveSession(channel, channelRequests, executions)
		default:
			_ = channel.Close()
		}
	}
}

func (f *sshFixture) stallHandshake(connection io.Reader) {
	reader := bufio.NewReader(connection)
	if _, err := reader.ReadString('\n'); err != nil {
		return
	}
	close(f.handshake)
	_, _ = io.Copy(io.Discard, reader)
}

func (f *sshFixture) serveSession(channel ssh.Channel, requests <-chan *ssh.Request, execution int) {
	defer channel.Close()
	for request := range requests {
		if request.Type != "exec" {
			_ = request.Reply(false, nil)
			continue
		}
		var payload struct{ Command string }
		if err := ssh.Unmarshal(request.Payload, &payload); err != nil {
			_ = request.Reply(false, nil)
			return
		}
		_ = request.Reply(true, nil)
		if execution == 1 {
			_, _ = fmt.Fprintf(channel, "SB_DISCOVERY_V1\n%s\n%s\ntest\n", runtime.GOOS, runtime.GOARCH)
			_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(&struct{ Status uint32 }{}))
			return
		}
		f.commands <- payload.Command
		_, _ = io.Copy(io.Discard, channel)
		return
	}
}

func fixtureServer(t *testing.T, fixture *sshFixture, credentials *sshCredentials) config.Server {
	t.Helper()
	host, port, err := net.SplitHostPort(fixture.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	const portBits = 16
	number, err := strconv.ParseUint(port, 10, portBits)
	if err != nil {
		t.Fatal(err)
	}
	known := filepath.Join(privateTempDir(t), "known_hosts")
	line := knownhosts.Line([]string{fixture.listener.Addr().String()}, credentials.signer.PublicKey()) + "\n"
	if err = os.WriteFile(known, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	return config.Server{
		Name: "fixture", Host: host, Port: uint16(number), User: "test", AgentSocket: "none", IdentitiesOnly: true,
		IdentityFiles: []string{credentials.path}, CertificateFiles: []string{"none"}, KnownHostsFiles: []string{known},
	}
}

func writeJumpConfig(t *testing.T, server *config.Server) string {
	t.Helper()
	text := fmt.Sprintf(
		"Host first second\n HostName %s\n Port %d\n User %s\n IdentityAgent none\n IdentitiesOnly yes\n IdentityFile %q\n UserKnownHostsFile %q\n GlobalKnownHostsFile none\n StrictHostKeyChecking yes\n",
		server.Host,
		server.Port,
		server.User,
		server.IdentityFiles[0],
		server.KnownHostsFiles[0],
	)
	path := filepath.Join(privateTempDir(t), "config")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func awaitFixture(t *testing.T, ready, stopped <-chan struct{}, description string) {
	t.Helper()
	select {
	case <-ready:
	case <-stopped:
		t.Fatalf("SSH fixture stopped before %s", description)
	case <-time.After(transportTimeout(t)):
		t.Fatalf("timed out waiting for %s", description)
	}
}
