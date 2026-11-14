package sshx

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestQuote(t *testing.T) {
	if got := Quote("it's"); got != `'it'\''s'` {
		t.Fatal(got)
	}
}

func TestSafeToClean(t *testing.T) {
	for _, bad := range []string{"/", "/opt", "/etc/", "relative/dir", ""} {
		if SafeToClean(bad) == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
	for _, ok := range []string{"/opt/app", "/root/app", "/srv/a/b"} {
		if err := SafeToClean(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
}

func write(t *testing.T, root, rel, content string) {
	p := filepath.Join(root, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListFiles(t *testing.T) {
	root := t.TempDir()
	write(t, root, "main.go", "x")
	write(t, root, "node_modules/x/index.js", "x")
	write(t, root, "sub/app.py", "x")

	files, viaGit, err := ListFiles(root)
	if err != nil || viaGit {
		t.Fatal(files, viaGit, err)
	}
	sort.Strings(files)
	if strings.Join(files, ",") != "main.go,sub/app.py" {
		t.Fatalf("plain dir: %v", files)
	}

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q")
	write(t, root, ".gitignore", "secret.env\nnode_modules/\n")
	write(t, root, "secret.env", "TOKEN=x")
	run("add", "main.go", ".gitignore")
	files, viaGit, err = ListFiles(root)
	if err != nil || !viaGit {
		t.Fatal(files, viaGit, err)
	}
	sort.Strings(files)
	if strings.Join(files, ",") != ".gitignore,main.go,sub/app.py" {
		t.Fatalf("git dir: %v", files)
	}
}

func TestHostKeyPinnedPerServer(t *testing.T) {
	dir := t.TempDir()
	key := func() ssh.PublicKey {
		pub, _, _ := ed25519.GenerateKey(rand.Reader)
		k, _ := ssh.NewPublicKey(pub)
		return k
	}
	first, other := key(), key()
	addr := &net.TCPAddr{IP: net.ParseIP("203.0.113.10"), Port: 22001}
	web := Target{ServerID: "s1", Name: "web"}
	if err := hostKeyCallback(dir, web)("", addr, first); err != nil {
		t.Fatalf("first contact must be accepted: %v", err)
	}
	if err := hostKeyCallback(dir, web)("", addr, first); err != nil {
		t.Fatalf("same key must pass: %v", err)
	}
	if err := hostKeyCallback(dir, web)("", addr, other); err == nil {
		t.Fatal("a changed key must be refused")
	}
	// A new server reusing the same address and port is a different alias.
	if err := hostKeyCallback(dir, Target{ServerID: "s2", Name: "new"})("", addr, other); err != nil {
		t.Fatalf("new server on a reused port must be accepted: %v", err)
	}
}
