//go:build unix

package sshauth_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/omniviewdev/systems-console/internal/sshauth"
)

func TestDefaultIdentityAndCertificateFilesWhenUnspecified(t *testing.T) {
	home := privateTestDirectory(t)
	t.Setenv("HOME", home)
	fixture := writeDefaultIdentity(t, home)
	certificate := &ssh.Certificate{
		Key: fixture.public, CertType: ssh.UserCert, ValidPrincipals: []string{"tester"},
		ValidBefore: ssh.CertTimeInfinity,
	}
	if signErr := certificate.SignCert(rand.Reader, testSigner(t, "default-user-ca")); signErr != nil {
		t.Fatal(signErr)
	}
	writeTestFile(t, fixture.path+"-cert.pub", ssh.MarshalAuthorizedKey(certificate))
	target := startTestSSH(t, acceptingPublicKey(certificate))
	target.profile.IdentityFiles, target.profile.CertificateFiles = nil, nil
	client := buildConfig(t, &target.profile)
	assertSSHAuthentication(t, target.address, client, target.done)
}

func TestExplicitCertificateNoneSkipsDefaultCertificate(t *testing.T) {
	home := privateTestDirectory(t)
	t.Setenv("HOME", home)
	fixture := writeDefaultIdentity(t, home)
	writeTestFile(t, fixture.path+"-cert.pub", []byte("invalid certificate must not be read\n"))
	target := startTestSSH(t, acceptingPublicKey(fixture.public))
	target.profile.IdentityFiles = nil
	client := buildConfig(t, &target.profile)
	assertSSHAuthentication(t, target.address, client, target.done)
}

func TestExplicitIdentityNoneSkipsAmbientPrivateKey(t *testing.T) {
	home := privateTestDirectory(t)
	t.Setenv("HOME", home)
	fixture := writeDefaultIdentity(t, home)
	writeEncryptedIdentity(t, fixture.path, testPrivateKey("standard-default"))
	writeTestFile(t, fixture.path+"-cert.pub", []byte("invalid certificate must not be read\n"))
	serverConfig := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if !bytes.Equal(password, []byte("selected-password")) {
				return nil, errors.New("incorrect test password")
			}
			return &ssh.Permissions{}, nil
		},
	}
	target := startTestSSH(t, serverConfig)
	client, closer, buildErr := sshauth.Build(
		t.Context(),
		&target.profile,
		promptFunc(func(_ context.Context, prompt sshauth.Prompt) (string, error) {
			if prompt.Kind != sshauth.Password {
				return "", errors.New("explicit none must not load a default key")
			}
			return "selected-password", nil
		}),
	)
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	defer closer.Close()
	assertSSHAuthentication(t, target.address, client, target.done)
}

type defaultIdentityFixture struct {
	public ssh.PublicKey
	path   string
}

func writeDefaultIdentity(t *testing.T, home string) defaultIdentityFixture {
	t.Helper()
	directory := filepath.Join(home, ".ssh")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(testPrivateKey("standard-default"), "test default")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "id_ed25519")
	writeTestFile(t, path, pem.EncodeToMemory(block))

	return defaultIdentityFixture{public: testSigner(t, "standard-default").PublicKey(), path: path}
}

func TestPrivateIdentityBoundsAndErrorsDoNotExposePayloads(t *testing.T) {
	t.Parallel()

	const secret = "PRIVATE_INPUT_MUST_NOT_APPEAR_IN_ERRORS"
	for _, content := range []string{secret, strings.Repeat(secret, 1<<14)} {
		path := filepath.Join(privateTempDir(t), "identity")
		writeTestFile(t, path, []byte(content))
		profile := hostProfile(filepath.Join(privateTempDir(t), "known_hosts"))
		profile.IdentityFiles = []string{path}
		_, closer, err := sshauth.Build(t.Context(), &profile, nil)
		if closer != nil {
			closer.Close()
		}
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Fatalf("invalid private identity was accepted or leaked file contents: %v", err)
		}
	}
}

func TestPassphraseCancellationAndErrorsStayBoundToUIContext(t *testing.T) {
	t.Parallel()

	path := filepath.Join(privateTempDir(t), "encrypted_identity")
	writeEncryptedIdentity(t, path, testPrivateKey("cancel-passphrase"))
	profile := hostProfile(filepath.Join(privateTempDir(t), "known_hosts"))
	profile.IdentityFiles = []string{path}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, closer, err := sshauth.Build(
		ctx,
		&profile,
		promptFunc(func(promptContext context.Context, prompt sshauth.Prompt) (string, error) {
			if prompt.Kind != sshauth.Passphrase {
				return "", errors.New("incorrect prompt")
			}
			cancel()
			<-promptContext.Done()
			return "secret answer that must not escape", errors.New("secret UI diagnostic that must not escape")
		}),
	)
	if closer != nil {
		closer.Close()
	}
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("passphrase cancellation leaked UI input or lost its context: %v", err)
	}
}

func TestPrivatePEMWithLeadingTextStillRequiresPrivatePermissions(t *testing.T) {
	t.Parallel()

	private := testPrivateKey("prefixed-private-identity")
	public := testSigner(t, "prefixed-private-identity").PublicKey()
	block, err := ssh.MarshalPrivateKey(private, "native permissions test")
	if err != nil {
		t.Fatal(err)
	}
	data := append([]byte("comment preceding an otherwise valid private PEM\n"), pem.EncodeToMemory(block)...)
	for _, readable := range []bool{false, true} {
		name := "private"
		if readable {
			name = "other users can read"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			exercisePrefixedPrivatePermissions(t, data, public, readable)
		})
	}
}

func exercisePrefixedPrivatePermissions(t *testing.T, data []byte, public ssh.PublicKey, readable bool) {
	t.Helper()
	path := filepath.Join(privateTempDir(t), "identity")
	writeTestFile(t, path, data)
	if readable {
		if modeErr := os.Chmod(path, 0o644); modeErr != nil {
			t.Fatal(modeErr)
		}
	}
	target := startTestSSH(t, acceptingPublicKey(public))
	target.profile.IdentityFiles = []string{path}
	client, closer, buildErr := sshauth.Build(t.Context(), &target.profile, nil)
	if closer != nil {
		defer closer.Close()
	}
	if readable {
		if buildErr == nil {
			t.Fatal("leading text bypassed native private-key permission checks")
		}
		return
	}
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	assertSSHAuthentication(t, target.address, client, target.done)
}
