package sshutil

import (
	"crypto/x509"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

// PassphraseFunc returns the passphrase for an encrypted private key. It is
// only called when the key turns out to be encrypted.
type PassphraseFunc func() ([]byte, error)

// ParsePrivateKey parses an OpenSSH, PEM or PKCS#8 private key. For an
// encrypted key it asks passphrase for the passphrase. Errors never contain
// the key or the passphrase.
func ParsePrivateKey(data []byte, passphrase PassphraseFunc) (ssh.Signer, error) {
	signer, err := ssh.ParsePrivateKey(data)
	if err == nil {
		return signer, nil
	}

	var missing *ssh.PassphraseMissingError
	if !errors.As(err, &missing) {
		return nil, fmt.Errorf("failed to parse private key: %w", err)
	}

	if passphrase == nil {
		return nil, fmt.Errorf("private key is encrypted and no passphrase is available")
	}

	pass, err := passphrase()
	if err != nil {
		return nil, fmt.Errorf("failed to read passphrase: %w", err)
	}
	defer clear(pass)

	if len(pass) == 0 {
		return nil, fmt.Errorf("private key is encrypted, passphrase is empty")
	}

	signer, err = ssh.ParsePrivateKeyWithPassphrase(data, pass)
	if errors.Is(err, x509.IncorrectPasswordError) {
		return nil, fmt.Errorf("incorrect passphrase")
	}
	if err != nil {
		return nil, fmt.Errorf("failed to parse private key: %w", err)
	}
	return signer, nil
}

// AuthorizedKey formats pub as a line of a .pub or authorized_keys file,
// e.g. "ssh-ed25519 AAAA... me@mac". The comment is optional.
func AuthorizedKey(pub ssh.PublicKey, comment string) (string, error) {
	line := strings.TrimSuffix(string(ssh.MarshalAuthorizedKey(pub)), "\n")

	comment = strings.TrimSpace(comment)
	if strings.ContainsAny(comment, "\r\n") {
		return "", fmt.Errorf("comment must be a single line")
	}
	if comment != "" {
		line += " " + comment
	}
	return line, nil
}

// Fingerprint returns the SHA256 fingerprint of pub, as ssh-keygen -l
// shows it, e.g. "SHA256:uNiVztksCsDhcc0u9e8BujQXVUpKZIDTMczCvj3tD2s".
func Fingerprint(pub ssh.PublicKey) string {
	return ssh.FingerprintSHA256(pub)
}
