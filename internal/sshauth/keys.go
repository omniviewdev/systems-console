package sshauth

import (
	"bytes"
	"context"
	"crypto/rsa"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/crypto/ssh"
)

const (
	minRSABits = 2048
	maxRSABits = 8192
)

type certificateFile struct {
	key  *ssh.Certificate
	path string
}

func loadCertificates(ctx context.Context, configured []string, identities []identity) ([]certificateFile, error) {
	paths, err := certificatePaths(configured, identities)
	if err != nil {
		return nil, err
	}
	certificates := make([]certificateFile, 0, len(paths))
	for _, path := range paths {
		if path == disabledOption {
			continue
		}
		contents, readErr := readBoundedFile(ctx, path, maxKeyBytes, false)
		if errors.Is(readErr, os.ErrNotExist) && configured == nil {
			continue
		}
		if readErr != nil {
			return nil, fileFailure(ctx, "cannot read SSH certificate", path)
		}
		key, parseErr := parseCertificate(contents.data)
		clear(contents.data)
		if parseErr != nil {
			return nil, fileFailure(ctx, "unsupported or invalid SSH user certificate", path)
		}
		certificates = append(certificates, certificateFile{key: key, path: path})
	}

	return certificates, nil
}

func certificatePaths(configured []string, identities []identity) ([]string, error) {
	if configured != nil {
		return expandedPaths(configured)
	}
	paths := make([]string, 0, len(identities))
	for index := range identities {
		base := strings.TrimSuffix(identities[index].path, ".pub")
		paths = append(paths, base+"-cert.pub")
	}

	return paths, nil
}

func parseCertificate(data []byte) (*ssh.Certificate, error) {
	public, _, options, rest, err := ssh.ParseAuthorizedKey(data)
	if err != nil || len(options) != 0 || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("invalid certificate file")
	}
	certificate, ok := public.(*ssh.Certificate)
	if !ok || certificate.CertType != ssh.UserCert {
		return nil, errors.New("expected a user certificate")
	}
	if checkErr := checkSecurePublic(certificate); checkErr != nil {
		return nil, checkErr
	}

	return certificate, nil
}

func authenticationSigners(
	ctx context.Context,
	identities []identity,
	certificates []certificateFile,
	agents []ssh.Signer,
	only bool,
	prompts *promptBudget,
) ([]ssh.Signer, error) {
	base := make([]ssh.Signer, 0, len(identities)+len(agents))
	for index := range identities {
		signer, available, err := identitySigner(ctx, &identities[index], agents, prompts)
		if err != nil {
			return nil, err
		}
		if available {
			base = append(base, signer)
		}
	}
	capacity := len(certificates) + len(base) + len(agents)
	selected := make([]ssh.Signer, 0, capacity)
	seen := make(map[string]struct{}, capacity)
	for index := range certificates {
		certificate := &certificates[index]
		if certified := findSigner(agents, certificate.key); certified != nil {
			selected = appendUniqueSigner(selected, seen, certified)
			continue
		}
		signer := findSigner(base, certificate.key.Key)
		if signer == nil {
			signer = findPrivateSigner(agents, certificate.key.Key)
		}
		if signer == nil {
			return nil, fileFailure(
				ctx,
				"no matching private key or agent identity for SSH certificate",
				certificate.path,
			)
		}
		certified, err := ssh.NewCertSigner(certificate.key, signer)
		if err != nil {
			return nil, fileFailure(ctx, "cannot associate SSH certificate with its private key", certificate.path)
		}
		selected = appendUniqueSigner(selected, seen, certified)
	}
	for _, signer := range base {
		selected = appendUniqueSigner(selected, seen, signer)
	}
	if !only {
		for _, signer := range agents {
			selected = appendUniqueSigner(selected, seen, signer)
		}
	}

	return selected, nil
}

func identitySigner(
	ctx context.Context,
	loaded *identity,
	agents []ssh.Signer,
	prompts *promptBudget,
) (ssh.Signer, bool, error) {
	if loaded.public != nil {
		if err := checkSecurePublic(loaded.public); err != nil {
			return nil, false, fileFailure(ctx, "unsupported or insecure SSH identity", loaded.path)
		}
		if signer := findPrivateSigner(agents, loaded.public); signer != nil {
			return signer, true, nil
		}
	}
	signer := loaded.signer
	if len(loaded.data) != 0 {
		decrypted, err := decryptIdentity(ctx, loaded, prompts)
		if err != nil {
			return nil, false, err
		}
		signer = decrypted
	}
	if signer == nil {
		return nil, false, nil
	}
	secure, err := secureSigner(ctx, signer)
	if err != nil {
		return nil, false, fileFailure(ctx, "unsupported or insecure SSH private key", loaded.path)
	}

	return secure, true, nil
}

func decryptIdentity(ctx context.Context, loaded *identity, prompts *promptBudget) (ssh.Signer, error) {
	for range maxAuthAttempts {
		answer, err := prompts.ask(ctx, Prompt{
			Kind:    Passphrase,
			Title:   "SSH key passphrase",
			Message: "Unlock SSH identity " + loaded.path,
			Secret:  true,
		})
		if err != nil {
			return nil, err
		}
		passphrase := []byte(answer)
		signer, parseErr := ssh.ParsePrivateKeyWithPassphrase(loaded.data, passphrase)
		clear(passphrase)
		if cancelErr := ctx.Err(); cancelErr != nil {
			return nil, cancelErr
		}
		if parseErr == nil {
			if loaded.public != nil && !bytes.Equal(loaded.public.Marshal(), signer.PublicKey().Marshal()) {
				return nil, fileFailure(ctx, "SSH public identity does not match its private key", loaded.path)
			}
			return signer, nil
		}
	}

	return nil, fileFailure(ctx, "cannot decrypt SSH identity after the allowed attempts", loaded.path)
}

func secureSigner(ctx context.Context, signer ssh.Signer) (ssh.Signer, error) {
	if err := checkSecurePublic(signer.PublicKey()); err != nil {
		return nil, err
	}
	algorithmSigner, ok := signer.(ssh.AlgorithmSigner)
	if !ok {
		return nil, errors.New("SSH identity cannot select a secure signature algorithm")
	}
	public := plainPublic(signer.PublicKey())
	algorithms := []string{public.Type()}
	if public.Type() == ssh.KeyAlgoRSA {
		algorithms = []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	}
	secure, err := ssh.NewSignerWithAlgorithms(algorithmSigner, algorithms)
	if err != nil {
		return nil, errors.New("SSH identity does not support the required secure signature algorithms")
	}

	return &contextSigner{inner: secure, ctx: ctx}, nil
}

func checkSecurePublic(public ssh.PublicKey) error {
	if public == nil {
		return errors.New("missing SSH public key")
	}
	if certificate, ok := public.(*ssh.Certificate); ok {
		if certificate.Signature == nil || certificate.SignatureKey == nil {
			return errors.New("unsigned SSH certificate")
		}
		if !secureSignatureAlgorithm(certificate.Signature.Format) {
			return errors.New("SSH certificate uses an insecure or unsupported CA signature")
		}
		if _, nested := certificate.SignatureKey.(*ssh.Certificate); nested {
			return errors.New("nested SSH certificate authorities are unsupported")
		}
		if err := checkSecurePublic(certificate.SignatureKey); err != nil {
			return err
		}
		public = certificate.Key
	}
	if public == nil {
		return errors.New("missing SSH certificate key")
	}
	if public.Type() != ssh.KeyAlgoRSA {
		if !secureSignatureAlgorithm(public.Type()) {
			return errors.New("unsupported SSH key algorithm")
		}
		return nil
	}
	cryptoPublic, ok := public.(ssh.CryptoPublicKey)
	if !ok {
		return errors.New("cannot verify SSH RSA key strength")
	}
	rsaPublic, ok := cryptoPublic.CryptoPublicKey().(*rsa.PublicKey)
	if !ok || rsaPublic.N.BitLen() < minRSABits || rsaPublic.N.BitLen() > maxRSABits {
		return errors.New("SSH RSA keys must contain between 2048 and 8192 bits")
	}

	return nil
}

func secureSignatureAlgorithm(algorithm string) bool {
	switch algorithm {
	case ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoED25519, ssh.KeyAlgoSKED25519,
		ssh.KeyAlgoSKECDSA256, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521,
		ssh.KeyAlgoMLDSA44, ssh.KeyAlgoMLDSA65, ssh.KeyAlgoMLDSA87:
		return true
	default:
		return false
	}
}

func plainPublic(public ssh.PublicKey) ssh.PublicKey {
	if certificate, ok := public.(*ssh.Certificate); ok {
		return certificate.Key
	}
	return public
}

func findSigner(signers []ssh.Signer, public ssh.PublicKey) ssh.Signer {
	if public == nil {
		return nil
	}
	wanted := public.Marshal()
	for _, signer := range signers {
		if bytes.Equal(signer.PublicKey().Marshal(), wanted) {
			return signer
		}
	}

	return nil
}

func appendUniqueSigner(signers []ssh.Signer, seen map[string]struct{}, signer ssh.Signer) []ssh.Signer {
	blob := string(signer.PublicKey().Marshal())
	if _, exists := seen[blob]; exists {
		return signers
	}
	seen[blob] = struct{}{}

	return append(signers, signer)
}

func fileFailure(ctx context.Context, message, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return fmt.Errorf("sshauth: %s %q", message, path)
}

type contextSigner struct {
	inner ssh.MultiAlgorithmSigner
	ctx   context.Context
}

func (s *contextSigner) PublicKey() ssh.PublicKey {
	return s.inner.PublicKey()
}

func (s *contextSigner) Algorithms() []string {
	return s.inner.Algorithms()
}

func (s *contextSigner) Sign(random io.Reader, data []byte) (*ssh.Signature, error) {
	return s.SignWithAlgorithm(random, data, s.inner.Algorithms()[0])
}

func (s *contextSigner) SignWithAlgorithm(random io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	if err := s.ctx.Err(); err != nil {
		return nil, err
	}
	signature, err := s.inner.SignWithAlgorithm(random, data, algorithm)
	if canceled := s.ctx.Err(); canceled != nil {
		return nil, canceled
	}
	if err != nil {
		return nil, errors.New("sshauth: SSH identity signing failed")
	}

	return signature, nil
}

func findPrivateSigner(signers []ssh.Signer, public ssh.PublicKey) ssh.Signer {
	if exact := findSigner(signers, public); exact != nil {
		return exact
	}
	if public == nil {
		return nil
	}
	wanted := public.Marshal()
	for _, signer := range signers {
		certificate, certified := signer.PublicKey().(*ssh.Certificate)
		if !certified || !bytes.Equal(certificate.Key.Marshal(), wanted) {
			continue
		}
		multi, selectable := signer.(ssh.MultiAlgorithmSigner)
		if selectable {
			return &underlyingSigner{MultiAlgorithmSigner: multi, public: public}
		}
	}

	return nil
}

type underlyingSigner struct {
	ssh.MultiAlgorithmSigner

	public ssh.PublicKey
}

func (s *underlyingSigner) PublicKey() ssh.PublicKey {
	return s.public
}
