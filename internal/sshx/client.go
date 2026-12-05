package sshx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/exodushost/exodus/internal/i18n"
)

// knownHostsMu serialises appends to known_hosts within this process.
var knownHostsMu sync.Mutex

// hostKeyCallback pins the server's key under its alias: the first key seen
// is saved (like StrictHostKeyChecking=accept-new), a different one later is
// refused.
func hostKeyCallback(dir string, t Target) ssh.HostKeyCallback {
	path := KnownHosts(dir)
	alias := t.Alias()
	return func(_ string, remote net.Addr, key ssh.PublicKey) error {
		knownHostsMu.Lock()
		defer knownHostsMu.Unlock()
		if _, err := os.Stat(path); err == nil {
			check, err := knownhosts.New(path)
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			err = check(alias+":22", remote, key)
			var keyErr *knownhosts.KeyError
			switch {
			case err == nil:
				return nil
			case errors.As(err, &keyErr) && len(keyErr.Want) > 0:
				return &hostKeyError{t.Name, alias, path}
			case !errors.As(err, &keyErr):
				return err
			}
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = fmt.Fprintln(f, knownhosts.Line([]string{alias}, key))
		return err
	}
}

// signers: the CLI key first, then ssh-agent keys, then unencrypted default
// keys from ~/.ssh. Capped below sshd's usual MaxAuthTries of 6.
func signers(key *Key) func() ([]ssh.Signer, error) {
	return func() ([]ssh.Signer, error) {
		var out []ssh.Signer
		seen := map[string]bool{}
		add := func(s ssh.Signer) {
			fp := ssh.FingerprintSHA256(s.PublicKey())
			if !seen[fp] && len(out) < 5 {
				seen[fp] = true
				out = append(out, s)
			}
		}
		if key != nil {
			add(key.Signer)
		}
		if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
			if conn, err := net.DialTimeout("unix", sock, 2*time.Second); err == nil {
				if list, err := agent.NewClient(conn).Signers(); err == nil {
					for _, s := range list {
						add(s)
					}
				}
			}
		}
		if home, err := os.UserHomeDir(); err == nil {
			for _, name := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
				data, err := os.ReadFile(filepath.Join(home, ".ssh", name))
				if err != nil {
					continue
				}
				if s, err := ssh.ParsePrivateKey(data); err == nil {
					add(s)
				}
			}
		}
		return out, nil
	}
}

// Dial opens an SSH connection as root.
func Dial(ctx context.Context, dir string, t Target, key *Key) (*ssh.Client, error) {
	cfg := &ssh.ClientConfig{
		User:            t.user(),
		Auth:            []ssh.AuthMethod{ssh.PublicKeysCallback(signers(key))},
		HostKeyCallback: hostKeyCallback(dir, t),
		Timeout:         20 * time.Second,
	}
	addr := net.JoinHostPort(t.Host, strconv.FormatInt(t.Port, 10))
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, &TransientError{fmt.Errorf(i18n.T("нет связи с %s (%s): %w", "cannot reach %s (%s): %w"), t.Name, addr, err)}
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		conn.Close()
		if isAuthError(err) {
			return nil, fmt.Errorf(i18n.T("сервер %s не принял SSH-ключ CLI: %w (добавьте ключ: exodus server authorize %s)", "server %s rejected the CLI's SSH key: %w (add the key: exodus server authorize %s)"), t.Name, ErrAuth, t.Name)
		}
		var changed *hostKeyError
		if errors.As(err, &changed) {
			return nil, err
		}
		// EOF or reset during the handshake: sshd is still starting.
		return nil, &TransientError{fmt.Errorf(i18n.T("SSH к %s: %w", "SSH to %s: %w"), t.Name, err)}
	}
	return ssh.NewClient(c, chans, reqs), nil
}

// TransientError: the server didn't answer or dropped the handshake, as
// happens while it boots; worth retrying.
type TransientError struct{ Err error }

func (e *TransientError) Error() string { return e.Err.Error() }
func (e *TransientError) Unwrap() error { return e.Err }

// ErrAuth means no offered key was accepted.
var ErrAuth = i18n.Error("ключ не подошёл", "no key was accepted")

// hostKeyError: the server answered with a host key other than the saved one.
type hostKeyError struct{ server, alias, path string }

func (e *hostKeyError) Error() string {
	return fmt.Sprintf(i18n.T("ключ хоста сервера %s изменился: возможна подмена. Если сервер переустанавливали, удалите строки %s из %s",
		"the host key of server %s has changed: this may be an impersonation. If the server was reinstalled, remove the lines for %s from %s"),
		e.server, e.alias, e.path)
}

func isAuthError(err error) bool {
	return err != nil && bytes.Contains([]byte(err.Error()), []byte("unable to authenticate"))
}

// Result of a remote command.
type Result struct {
	ExitCode int
	Stdout   string
	Stderr   string
	// Truncated reports that output was cut to the limit (the tail is kept).
	Truncated bool
	TimedOut  bool
}

// tail keeps the last `limit` bytes written to it.
type tail struct {
	buf   []byte
	limit int
	cut   bool
}

func (t *tail) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.limit {
		t.buf = t.buf[len(t.buf)-t.limit:]
		t.cut = true
	}
	return len(p), nil
}

// Exec runs a shell command and captures its output (the last `limit` bytes
// of each stream). On timeout the session is closed and TimedOut is set.
func Exec(ctx context.Context, c *ssh.Client, command string, stdin io.Reader, limit int, timeout time.Duration) (*Result, error) {
	sess, err := c.NewSession()
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	out, errOut := &tail{limit: limit}, &tail{limit: limit}
	sess.Stdout, sess.Stderr = out, errOut
	if stdin != nil {
		sess.Stdin = stdin
	}
	done := make(chan error, 1)
	go func() { done <- sess.Run(command) }()
	res := &Result{}
	select {
	case err = <-done:
	case <-time.After(timeout):
		res.TimedOut = true
		_ = sess.Signal(ssh.SIGKILL)
		sess.Close()
		err = nil
	case <-ctx.Done():
		sess.Close()
		return nil, ctx.Err()
	}
	res.Stdout, res.Stderr = string(out.buf), string(errOut.buf)
	res.Truncated = out.cut || errOut.cut
	var exit *ssh.ExitError
	switch {
	case res.TimedOut:
		res.ExitCode = -1
	case errors.As(err, &exit):
		res.ExitCode = exit.ExitStatus()
	case err != nil:
		var missing *ssh.ExitMissingError
		if errors.As(err, &missing) {
			res.ExitCode = -1
		} else {
			return nil, err
		}
	}
	return res, nil
}

// Ready reports whether sshd answers with its banner. A bare TCP connect
// isn't enough: a local proxy or the node may accept it before the VM's
// sshd is up.
func Ready(ctx context.Context, t Target) bool {
	addr := net.JoinHostPort(t.Host, strconv.FormatInt(t.Port, 10))
	var d net.Dialer
	dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := d.DialContext(dctx, "tcp", addr)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 4)
	_, err = io.ReadFull(conn, buf)
	return err == nil && string(buf) == "SSH-"
}
