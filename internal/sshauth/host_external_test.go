package sshauth_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/sshauth"
)

type hostRejectionCase struct {
	presented ssh.PublicKey
	name      string
	contents  string
	revoked   bool
}

func TestChangedAndRevokedKeysNeverProduceEnrollment(t *testing.T) {
	t.Parallel()

	trusted := testSigner(t, "trusted")
	changed := testSigner(t, "changed")
	cases := []hostRejectionCase{
		{name: "changed", contents: hostLine("target.test:22", trusted.PublicKey()), presented: changed.PublicKey()},
		{
			name: "revoked", contents: "@revoked " + hostLine("*", trusted.PublicKey()),
			presented: trusted.PublicKey(), revoked: true,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			exerciseHostRejection(t, &test)
		})
	}
}

func exerciseHostRejection(t *testing.T, test *hostRejectionCase) {
	t.Helper()
	path := filepath.Join(privateTempDir(t), "known_hosts")
	writeTestFile(t, path, []byte(test.contents))
	server := hostProfile(path)
	client := buildConfig(t, &server)
	err := client.HostKeyCallback("target.test:22", testRemote(), test.presented)
	assertNoEnrollment(t, err)
	assertNativeHostRejection(t, err, path, test.revoked)
	if got := readTestFile(t, path); !bytes.Equal(got, []byte(test.contents)) {
		t.Fatal("verification changed the known-hosts database")
	}
}

func assertNativeHostRejection(t *testing.T, err error, path string, revoked bool) {
	t.Helper()
	if revoked {
		rejection, found := errors.AsType[*knownhosts.RevokedError](err)
		if !found || rejection.Revoked.Filename != path {
			t.Fatalf("revocation lost native error or source: %v", err)
		}
		return
	}
	mismatch, found := errors.AsType[*knownhosts.KeyError](err)
	if !found || len(mismatch.Want) == 0 || mismatch.Want[0].Filename != path {
		t.Fatalf("mismatch lost native error or source: %v", err)
	}
}

func TestHostKeyAliasPreservesCertificatePrincipalAndPortSemantics(t *testing.T) {
	t.Parallel()

	ca := testSigner(t, "host-ca")
	host := testSigner(t, "certified-host")
	path := filepath.Join(privateTempDir(t), "known_hosts")
	writeTestFile(t, path, []byte("@cert-authority "+hostLine("trusted-alias", ca.PublicKey())))
	server := hostProfile(path)
	server.HostKeyAlias = "trusted-alias"
	server.Port = 2222
	client := buildConfig(t, &server)
	certificate := hostCertificate(t, host.PublicKey(), ca, "trusted-alias")
	if err := client.HostKeyCallback("target.test:2222", testRemote(), certificate); err != nil {
		t.Fatalf("HostKeyAlias did not select the alias CA and principal without the target port: %v", err)
	}
	wrongPrincipal := hostCertificate(t, host.PublicKey(), ca, "target.test")
	assertNoEnrollment(t, client.HostKeyCallback("target.test:2222", testRemote(), wrongPrincipal))
	otherCA := testSigner(t, "unknown-ca")
	unknownAuthority := hostCertificate(t, host.PublicKey(), otherCA, "trusted-alias")
	assertNoEnrollment(t, client.HostKeyCallback("target.test:2222", testRemote(), unknownAuthority))
	writeTestFile(t, path, []byte("@cert-authority "+hostLine("trusted-alias", ca.PublicKey())+
		"@revoked "+hostLine("*", ca.PublicKey())))
	client = buildConfig(t, &server)
	assertNoEnrollment(t, client.HostKeyCallback("target.test:2222", testRemote(), certificate))
}

func TestAllTrustDatabasesApplyRevocationAndStrictParsing(t *testing.T) {
	t.Parallel()

	key := testSigner(t, "shared-key")
	directory := privateTempDir(t)
	userPath := filepath.Join(directory, "user_known_hosts")
	globalPath := filepath.Join(directory, "global_known_hosts")
	writeTestFile(t, userPath, []byte(hostLine("target.test:22", key.PublicKey())))
	writeTestFile(t, globalPath, []byte("@revoked "+hostLine("*", key.PublicKey())))
	server := hostProfile(userPath)
	server.KnownHostsFiles = append(server.KnownHostsFiles, globalPath)
	client := buildConfig(t, &server)
	assertNoEnrollment(t, client.HostKeyCallback("target.test:22", testRemote(), key.PublicKey()))
	const sensitive = "THIS_PRIVATE_PAYLOAD_MUST_NOT_APPEAR_IN_ERRORS"
	writeTestFile(t, globalPath, []byte(hostLine("other.test:22", key.PublicKey())+"@revoked broken "+sensitive+"\n"))
	_, closer, err := sshauth.Build(t.Context(), &server, nil)
	if closer != nil {
		closer.Close()
	}
	if err == nil || strings.Contains(err.Error(), sensitive) {
		t.Fatalf("malformed trust was ignored or leaked contents: %v", err)
	}
}

func TestHashedHostTrustAndDisabledTrustStayStrict(t *testing.T) {
	t.Parallel()

	key := testSigner(t, "hashed-host")
	path := filepath.Join(privateTempDir(t), "known_hosts")
	hashed := knownhosts.HashHostname("target.test")
	writeTestFile(t, path, []byte(hashed+" "+strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key.PublicKey())))+"\n"))
	server := hostProfile(path)
	client := buildConfig(t, &server)
	if err := client.HostKeyCallback("target.test:22", testRemote(), key.PublicKey()); err != nil {
		t.Fatalf("native hashed-host matching failed: %v", err)
	}
	for _, paths := range [][]string{{}, {"none"}} {
		server.KnownHostsFiles = paths
		_, closer, err := sshauth.Build(t.Context(), &server, nil)
		if closer != nil {
			closer.Close()
		}
		if err == nil {
			t.Fatal("disabled trust silently selected a default database")
		}
	}
}

func TestTrustRejectsFabricatedAndCanceledEnrollment(t *testing.T) {
	t.Parallel()

	fabricated := &sshauth.UnknownHostError{
		Host:           "target.test",
		KnownHostsPath: filepath.Join(privateTempDir(t), "known_hosts"),
	}
	if err := sshauth.TrustHost(t.Context(), fabricated); err == nil {
		t.Fatal("fabricated enrollment was accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := sshauth.TrustHost(ctx, fabricated); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled enrollment did not stop: %v", err)
	}
}

func hostProfile(path string) config.Server {
	return config.Server{
		Host: "target.test", User: "tester", Port: 22, AgentSocket: "none",
		IdentityFiles: []string{"none"}, CertificateFiles: []string{"none"}, KnownHostsFiles: []string{path},
	}
}

func buildConfig(t *testing.T, server *config.Server) *ssh.ClientConfig {
	t.Helper()
	client, closer, err := sshauth.Build(t.Context(), server, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := closer.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	return client
}

func testSigner(t *testing.T, label string) ssh.Signer {
	t.Helper()
	seed := sha256.Sum256([]byte(label))
	private := ed25519.NewKeyFromSeed(seed[:])
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func hostCertificate(t *testing.T, key ssh.PublicKey, ca ssh.Signer, principal string) *ssh.Certificate {
	t.Helper()
	certificate := &ssh.Certificate{
		Key: key, CertType: ssh.HostCert, ValidPrincipals: []string{principal},
		ValidAfter: uint64(time.Now().Add(-time.Hour).Unix()), ValidBefore: ssh.CertTimeInfinity,
	}
	if err := certificate.SignCert(rand.Reader, ca); err != nil {
		t.Fatal(err)
	}
	return certificate
}

func assertNoEnrollment(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("untrusted host key or certificate was accepted")
	}
	if _, found := errors.AsType[*sshauth.UnknownHostError](err); found {
		t.Fatal("changed, revoked, or untrusted certificate offered bare-key enrollment")
	}
}

func testRemote() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(192, 0, 2, 10), Port: 22}
}

func hostLine(host string, key ssh.PublicKey) string {
	return knownhosts.Line([]string{host}, key) + "\n"
}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
