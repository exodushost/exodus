package sshx

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/exodushost/exodus/internal/i18n"
)

// Target is where a server's SSH listens. Servers share the node's public
// IP, each on its own forwarded port, and a port is reused after a server is
// deleted, so host keys are pinned per server id (HostKeyAlias), never per
// address.
type Target struct {
	ServerID string
	Name     string
	Host     string
	Port     int64
	User     string
}

// Alias names the server in known_hosts.
func (t Target) Alias() string { return "exodus-" + t.ServerID }

// KnownHosts is the CLI's known_hosts file, separate from ~/.ssh/known_hosts.
func KnownHosts(dir string) string { return filepath.Join(dir, "known_hosts") }

func (t Target) user() string {
	if t.User == "" {
		return "root"
	}
	return t.User
}

// Options are the -o flags shared by ssh and scp. keyPath may be empty.
func Options(dir string, t Target, keyPath string) []string {
	args := []string{
		"-o", "HostKeyAlias=" + t.Alias(),
		"-o", "UserKnownHostsFile=" + KnownHosts(dir),
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "ServerAliveInterval=30",
	}
	if keyPath != "" {
		// Tried first; keys from ssh-agent and ~/.ssh still follow, so
		// servers created with a personal key work too.
		args = append(args, "-i", keyPath)
	}
	return args
}

// SSHArgs is the full argument list for `ssh` (without the program name).
func SSHArgs(dir string, t Target, keyPath string, extra []string, command []string) []string {
	args := append([]string{"-p", strconv.FormatInt(t.Port, 10)}, Options(dir, t, keyPath)...)
	args = append(args, extra...)
	args = append(args, t.user()+"@"+t.Host)
	return append(args, command...)
}

// Run executes the system ssh with the terminal attached and returns its
// exit code (255 is ssh's own failure).
func Run(name string, args []string) (int, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return -1, fmt.Errorf(i18n.T("не найден %s: установите OpenSSH-клиент", "%s not found: install the OpenSSH client"), name)
	}
	cmd := exec.Command(path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}

// Remote is "root@host:path" for scp.
func (t Target) Remote(path string) string {
	return t.user() + "@" + t.Host + ":" + path
}
