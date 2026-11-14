// Package sshx connects to servers: the CLI's own SSH key, known_hosts
// pinned per server, the system ssh/scp for interactive use, and a Go SSH
// client for the MCP server (no terminal, no PATH assumptions).
package sshx

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
)

const keyFile = "id_ed25519"

// Key is the CLI's SSH key, generated on first use in the config dir.
type Key struct {
	Path       string // private key file, for `ssh -i`
	Signer     ssh.Signer
	Authorized string // "ssh-ed25519 AAAA… comment", as uploaded to the project
}

// LoadKey reads the CLI key; ok is false when it doesn't exist yet.
func LoadKey(dir string) (*Key, bool, error) {
	path := filepath.Join(dir, keyFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", path, err)
	}
	pub, _ := os.ReadFile(path + ".pub")
	authorized := strings.TrimSpace(string(pub))
	if authorized == "" {
		authorized = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	}
	return &Key{Path: path, Signer: signer, Authorized: authorized}, true, nil
}

// EnsureKey loads the CLI key or creates it (ed25519, no passphrase, 0600).
func EnsureKey(dir, comment string) (*Key, bool, error) {
	if k, ok, err := LoadKey(dir); err != nil || ok {
		return k, false, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, false, err
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, false, err
	}
	block, err := ssh.MarshalPrivateKey(priv, comment)
	if err != nil {
		return nil, false, err
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		return nil, false, err
	}
	authorized := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))) + " " + comment
	path := filepath.Join(dir, keyFile)
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		return nil, false, err
	}
	if err := os.WriteFile(path+".pub", []byte(authorized+"\n"), 0o644); err != nil {
		return nil, false, err
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return nil, false, err
	}
	return &Key{Path: path, Signer: signer, Authorized: authorized}, true, nil
}

// Fingerprint is the key's SHA256 fingerprint, as the API shows it.
func (k *Key) Fingerprint() string {
	return ssh.FingerprintSHA256(k.Signer.PublicKey())
}
