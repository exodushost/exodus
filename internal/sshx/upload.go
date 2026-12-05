package sshx

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/exodushost/exodus/internal/i18n"
)

// DefaultExcludes are skipped when a directory isn't a git work tree.
var DefaultExcludes = []string{".git", "node_modules", ".venv", "venv", "__pycache__", ".DS_Store", ".terraform", "target", ".next", "dist"}

// Quote makes s a single shell word.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ListFiles returns the files under root to upload, relative and with
// forward slashes. In a git work tree that is what git tracks plus new files
// it doesn't ignore (.gitignore is respected, .git itself never goes);
// otherwise everything except DefaultExcludes.
func ListFiles(root string) (files []string, viaGit bool, err error) {
	if _, err := exec.LookPath("git"); err == nil {
		cmd := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
		var out bytes.Buffer
		cmd.Stdout = &out
		if cmd.Run() == nil {
			for _, f := range strings.Split(out.String(), "\x00") {
				if f == "" {
					continue
				}
				info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(f)))
				if err != nil || info.IsDir() { // deleted in the work tree, or a submodule
					continue
				}
				files = append(files, f)
			}
			return files, true, nil
		}
	}
	skip := map[string]bool{}
	for _, e := range DefaultExcludes {
		skip[e] = true
	}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != root && skip[d.Name()] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	return files, false, err
}

// writeTar writes the files (relative to root) as a tar stream, owned by root.
func writeTar(w io.Writer, root string, files []string) (int64, error) {
	tw := tar.NewWriter(w)
	var total int64
	for _, rel := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Lstat(p)
		if err != nil {
			return total, err
		}
		link := ""
		if info.Mode()&os.ModeSymlink != 0 {
			if link, err = os.Readlink(p); err != nil {
				return total, err
			}
		} else if !info.Mode().IsRegular() {
			continue
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return total, err
		}
		hdr.Name = rel
		hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname = 0, 0, "root", "root"
		if err := tw.WriteHeader(hdr); err != nil {
			return total, err
		}
		if info.Mode().IsRegular() {
			f, err := os.Open(p)
			if err != nil {
				return total, err
			}
			n, err := io.Copy(tw, f)
			f.Close()
			total += n
			if err != nil {
				return total, err
			}
		}
	}
	return total, tw.Close()
}

// UploadStats describes a finished upload.
type UploadStats struct {
	Files  int
	Bytes  int64
	ViaGit bool
	Dest   string
}

// SafeToClean refuses to wipe "/" or a top-level directory like /etc or /opt.
func SafeToClean(dest string) error {
	clean := path.Clean(dest)
	if !path.IsAbs(clean) || strings.Count(clean, "/") < 2 {
		return fmt.Errorf(i18n.T("--clean работает только для каталога глубже первого уровня, например /opt/app (получено %q)", "--clean works only for a directory below the first level, for example /opt/app (got %q)"), dest)
	}
	return nil
}

// Upload copies a local file or directory to dest on the server. A
// directory's contents land inside dest; a file is written to dest itself.
// With clean, dest is emptied first so removed files disappear too.
func Upload(ctx context.Context, c *ssh.Client, local, dest string, clean bool) (*UploadStats, error) {
	info, err := os.Stat(local)
	if err != nil {
		return nil, err
	}
	stats := &UploadStats{Dest: dest}
	var root string
	var files []string
	extractTo := dest
	if info.IsDir() {
		root = local
		if files, stats.ViaGit, err = ListFiles(local); err != nil {
			return nil, err
		}
	} else {
		root = filepath.Dir(local)
		files = []string{filepath.Base(local)}
		extractTo = path.Dir(dest)
		if path.Base(dest) != filepath.Base(local) {
			// tar can't rename on extract; stage under the target name.
			tmp, err := os.MkdirTemp("", "exodus-upload")
			if err != nil {
				return nil, err
			}
			defer os.RemoveAll(tmp)
			data, err := os.ReadFile(local)
			if err != nil {
				return nil, err
			}
			if err := os.WriteFile(filepath.Join(tmp, path.Base(dest)), data, info.Mode().Perm()); err != nil {
				return nil, err
			}
			root, files = tmp, []string{path.Base(dest)}
		}
	}
	if clean {
		if !info.IsDir() {
			return nil, errors.New(i18n.T("--clean только для каталогов", "--clean is only for directories"))
		}
		if err := SafeToClean(dest); err != nil {
			return nil, err
		}
	}
	stats.Files = len(files)

	script := "set -e; "
	if clean {
		script += "rm -rf " + Quote(dest) + "; "
	}
	script += "mkdir -p " + Quote(extractTo) + " && tar -xf - --no-same-owner -C " + Quote(extractTo)

	pr, pw := io.Pipe()
	go func() {
		n, err := writeTar(pw, root, files)
		stats.Bytes = n
		pw.CloseWithError(err)
	}()
	res, err := Exec(ctx, c, script, pr, 64*1024, 30*time.Minute)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf(i18n.T("распаковка на сервере не удалась (код %d): %s", "unpacking on the server failed (code %d): %s"), res.ExitCode, strings.TrimSpace(res.Stderr))
	}
	return stats, nil
}

// WriteFile writes content to path on the server (parent dirs are created).
func WriteFile(ctx context.Context, c *ssh.Client, p string, content []byte, mode string) error {
	script := "set -e; mkdir -p " + Quote(path.Dir(p)) + " && cat > " + Quote(p)
	if mode != "" {
		script += " && chmod " + Quote(mode) + " " + Quote(p)
	}
	res, err := Exec(ctx, c, script, bytes.NewReader(content), 64*1024, 5*time.Minute)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf(i18n.T("запись %s не удалась (код %d): %s", "writing %s failed (code %d): %s"), p, res.ExitCode, strings.TrimSpace(res.Stderr))
	}
	return nil
}

// ReadFile reads up to limit bytes of a file on the server.
func ReadFile(ctx context.Context, c *ssh.Client, p string, limit int) (content string, size int64, err error) {
	script := "wc -c < " + Quote(p) + " && head -c " + fmt.Sprint(limit) + " " + Quote(p)
	res, err := Exec(ctx, c, script, nil, limit+64, 2*time.Minute)
	if err != nil {
		return "", 0, err
	}
	if res.ExitCode != 0 {
		return "", 0, fmt.Errorf(i18n.T("чтение %s не удалось: %s", "reading %s failed: %s"), p, strings.TrimSpace(res.Stderr))
	}
	first, rest, _ := strings.Cut(res.Stdout, "\n")
	fmt.Sscan(strings.TrimSpace(first), &size)
	return rest, size, nil
}
