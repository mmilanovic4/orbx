package sshutil

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

const testPassphrase = "correct horse battery staple"

func generateKey(t *testing.T, keyType string) crypto.Signer {
	t.Helper()

	var key crypto.Signer
	var err error
	switch keyType {
	case "ed25519":
		_, key, err = ed25519.GenerateKey(rand.Reader)
	case "ecdsa":
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case "rsa":
		key, err = rsa.GenerateKey(rand.Reader, 2048)
	default:
		t.Fatalf("unknown key type %q", keyType)
	}
	if err != nil {
		t.Fatalf("failed to generate %s key: %v", keyType, err)
	}
	return key
}

func encodeKey(t *testing.T, key crypto.Signer, format string) []byte {
	t.Helper()

	var block *pem.Block
	var err error
	switch format {
	case "openssh":
		block, err = ssh.MarshalPrivateKey(key, "test@orbx")
	case "openssh-encrypted":
		block, err = ssh.MarshalPrivateKeyWithPassphrase(key, "test@orbx", []byte(testPassphrase))
	case "pkcs8":
		var der []byte
		der, err = x509.MarshalPKCS8PrivateKey(key)
		block = &pem.Block{Type: "PRIVATE KEY", Bytes: der}
	case "pem":
		switch k := key.(type) {
		case *rsa.PrivateKey:
			block = &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}
		case *ecdsa.PrivateKey:
			var der []byte
			der, err = x509.MarshalECPrivateKey(k)
			block = &pem.Block{Type: "EC PRIVATE KEY", Bytes: der}
		default:
			t.Fatalf("no PEM format for %T", key)
		}
	default:
		t.Fatalf("unknown format %q", format)
	}
	if err != nil {
		t.Fatalf("failed to encode key as %s: %v", format, err)
	}
	return pem.EncodeToMemory(block)
}

// staticPassphrase returns a PassphraseFunc that answers pass and counts
// how often it was asked.
func staticPassphrase(pass string, calls *int) PassphraseFunc {
	return func() ([]byte, error) {
		*calls++
		return []byte(pass), nil
	}
}

func TestParsePrivateKey(t *testing.T) {
	tests := []struct {
		name           string
		keyType        string
		format         string
		wantPassPrompt bool
	}{
		{"ed25519 openssh", "ed25519", "openssh", false},
		{"ecdsa openssh", "ecdsa", "openssh", false},
		{"rsa openssh", "rsa", "openssh", false},
		{"ed25519 openssh encrypted", "ed25519", "openssh-encrypted", true},
		{"ecdsa openssh encrypted", "ecdsa", "openssh-encrypted", true},
		{"rsa openssh encrypted", "rsa", "openssh-encrypted", true},
		{"ed25519 pkcs8", "ed25519", "pkcs8", false},
		{"ecdsa pkcs8", "ecdsa", "pkcs8", false},
		{"rsa pkcs8", "rsa", "pkcs8", false},
		{"ecdsa pem", "ecdsa", "pem", false},
		{"rsa pem", "rsa", "pem", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key := generateKey(t, tt.keyType)
			data := encodeKey(t, key, tt.format)

			calls := 0
			signer, err := ParsePrivateKey(data, staticPassphrase(testPassphrase, &calls))
			if err != nil {
				t.Fatalf("ParsePrivateKey failed: %v", err)
			}

			if gotPrompt := calls > 0; gotPrompt != tt.wantPassPrompt {
				t.Errorf("passphrase asked %d times, want prompt = %v", calls, tt.wantPassPrompt)
			}

			want, err := ssh.NewPublicKey(key.Public())
			if err != nil {
				t.Fatalf("NewPublicKey failed: %v", err)
			}
			if !bytes.Equal(signer.PublicKey().Marshal(), want.Marshal()) {
				t.Errorf("derived public key does not match the original")
			}
		})
	}
}

func TestParsePrivateKeyErrors(t *testing.T) {
	encrypted := encodeKey(t, generateKey(t, "ed25519"), "openssh-encrypted")

	tests := []struct {
		name       string
		input      []byte
		passphrase PassphraseFunc
		wantErr    string
	}{
		{"garbage", []byte("this is not a key"), nil, "failed to parse private key"},
		{"empty", []byte{}, nil, "failed to parse private key"},
		{"public key instead of private", []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"), nil, "failed to parse private key"},
		{"wrong passphrase", encrypted, func() ([]byte, error) { return []byte("wrong"), nil }, "incorrect passphrase"},
		{"empty passphrase", encrypted, func() ([]byte, error) { return []byte{}, nil }, "passphrase is empty"},
		{"no passphrase func", encrypted, nil, "no passphrase is available"},
		{"prompt fails", encrypted, func() ([]byte, error) { return nil, errors.New("no terminal") }, "no terminal"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParsePrivateKey(tt.input, tt.passphrase)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestParsePrivateKeyErrorHidesSecrets(t *testing.T) {
	data := encodeKey(t, generateKey(t, "ed25519"), "openssh-encrypted")
	pass := "hunter2-very-secret"

	_, err := ParsePrivateKey(data, func() ([]byte, error) { return []byte(pass), nil })
	if err == nil {
		t.Fatal("expected an error for the wrong passphrase")
	}

	msg := err.Error()
	body := strings.Split(string(data), "\n")[1]
	if strings.Contains(msg, pass) || strings.Contains(msg, body) {
		t.Errorf("error message leaks the passphrase or key: %q", msg)
	}
}

func TestAuthorizedKey(t *testing.T) {
	signer, err := ssh.NewSignerFromKey(generateKey(t, "ed25519"))
	if err != nil {
		t.Fatalf("NewSignerFromKey failed: %v", err)
	}
	pub := signer.PublicKey()
	base := strings.TrimSuffix(string(ssh.MarshalAuthorizedKey(pub)), "\n")

	tests := []struct {
		name    string
		comment string
		want    string
		wantErr bool
	}{
		{"no comment", "", base, false},
		{"comment", "me@mac", base + " me@mac", false},
		{"comment with spaces", "work laptop", base + " work laptop", false},
		{"surrounding whitespace trimmed", "  me@mac  ", base + " me@mac", false},
		{"whitespace only", "   ", base, false},
		{"newline rejected", "me@mac\nssh-rsa AAAA", "", true},
		{"carriage return rejected", "me@mac\rssh-rsa AAAA", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := AuthorizedKey(pub, tt.comment)
			if (err != nil) != tt.wantErr {
				t.Fatalf("AuthorizedKey() error = %v, wantErr = %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}

	// the line must parse back to the same key, comment included
	line, _ := AuthorizedKey(pub, "me@mac")
	parsed, comment, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		t.Fatalf("ParseAuthorizedKey failed: %v", err)
	}
	if !bytes.Equal(parsed.Marshal(), pub.Marshal()) || comment != "me@mac" {
		t.Errorf("round trip gave comment %q and a different key", comment)
	}
}

func TestFingerprint(t *testing.T) {
	signer, err := ssh.NewSignerFromKey(generateKey(t, "ed25519"))
	if err != nil {
		t.Fatalf("NewSignerFromKey failed: %v", err)
	}

	got := Fingerprint(signer.PublicKey())
	if !strings.HasPrefix(got, "SHA256:") {
		t.Errorf("fingerprint %q does not start with SHA256:", got)
	}
	if got != ssh.FingerprintSHA256(signer.PublicKey()) {
		t.Errorf("fingerprint %q does not match ssh.FingerprintSHA256", got)
	}
}
