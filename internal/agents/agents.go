// Package agents connects AI agents to exodus: registers `exodus mcp` as an
// MCP server and installs the skills, in each agent's own config.
package agents

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/exodushost/exodus/internal/i18n"
)

// ServerName is the MCP server's name in every agent's config.
const ServerName = "exodus"

// Agent is one supported client.
type Agent struct {
	ID   string
	Name string
	// Found reports whether the agent seems installed.
	Found func(e *Env) bool
	// MCP registers (or with remove, unregisters) the server.
	MCP func(e *Env, remove bool) (string, error)
	// HasMCP reports whether the server is registered.
	HasMCP func(e *Env) bool
	// SkillsDir is where skills go as folders; "" means they are uploaded
	// by hand (Claude Desktop), see SkillZips.
	SkillsDir func(e *Env) string
}

// Env is everything installation depends on, so tests can fake it.
type Env struct {
	Home   string
	Exe    string // absolute path of the exodus binary to register
	Skills fs.FS  // skill folders at the root: exodus/SKILL.md, …
	GOOS   string
	// LookPath finds an agent's CLI; Run runs it.
	LookPath func(string) (string, error)
	Run      func(name string, args ...string) error
}

// DefaultEnv uses the real home, binary and PATH.
func DefaultEnv(skills fs.FS) (*Env, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	exe, err := Executable()
	if err != nil {
		return nil, err
	}
	return &Env{
		Home: home, Exe: exe, Skills: skills, GOOS: runtime.GOOS,
		LookPath: exec.LookPath,
		Run: func(name string, args ...string) error {
			out, err := exec.Command(name, args...).CombinedOutput()
			if err != nil {
				return fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
			}
			return nil
		},
	}, nil
}

// Executable is the path to register: the one on PATH (e.g. Homebrew's
// /opt/homebrew/bin/exodus, which survives upgrades) when it is this binary,
// otherwise this binary's real path.
func Executable() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(self)
	if err != nil {
		real = self
	}
	if onPath, err := exec.LookPath("exodus"); err == nil {
		if abs, err := filepath.Abs(onPath); err == nil {
			if r, err := filepath.EvalSymlinks(abs); err == nil && r == real {
				return abs, nil
			}
		}
	}
	return real, nil
}

// All lists the supported agents.
func All() []*Agent {
	return []*Agent{claudeCode(), codex(), cursor(), claudeDesktop()}
}

// Find returns agents by id; "all" or no ids means the ones found here.
func Find(e *Env, ids []string) ([]*Agent, error) {
	if len(ids) == 0 || (len(ids) == 1 && ids[0] == "all") {
		var found []*Agent
		for _, a := range All() {
			if a.Found(e) {
				found = append(found, a)
			}
		}
		return found, nil
	}
	var out []*Agent
	for _, id := range ids {
		var match *Agent
		for _, a := range All() {
			if a.ID == id {
				match = a
			}
		}
		if match == nil {
			return nil, fmt.Errorf(i18n.T("агент %q неизвестен; можно: claude-code, codex, cursor, claude-desktop", "unknown agent %q; choose from: claude-code, codex, cursor, claude-desktop"), id)
		}
		out = append(out, match)
	}
	return out, nil
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// ── Skills ──────────────────────────────────────────────────────────────────

// SkillNames are the top-level folders of the embedded skills.
func SkillNames(skills fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(skills, ".")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// InstallSkills replaces our skill folders in dir with the embedded ones.
func InstallSkills(skills fs.FS, dir string) ([]string, error) {
	names, err := SkillNames(skills)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		target := filepath.Join(dir, name)
		if err := os.RemoveAll(target); err != nil {
			return nil, err
		}
		err := fs.WalkDir(skills, name, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			out := filepath.Join(dir, filepath.FromSlash(p))
			if d.IsDir() {
				return os.MkdirAll(out, 0o755)
			}
			data, err := fs.ReadFile(skills, p)
			if err != nil {
				return err
			}
			return os.WriteFile(out, data, 0o644)
		})
		if err != nil {
			return nil, err
		}
	}
	return names, nil
}

// RemoveSkills deletes our skill folders from dir.
func RemoveSkills(skills fs.FS, dir string) error {
	names, err := SkillNames(skills)
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// HasSkills reports whether all our skills are in dir.
func HasSkills(skills fs.FS, dir string) bool {
	names, err := SkillNames(skills)
	if err != nil || len(names) == 0 {
		return false
	}
	for _, name := range names {
		if !exists(filepath.Join(dir, name, "SKILL.md")) {
			return false
		}
	}
	return true
}

// SkillZips writes one zip per skill (the skill folder at the zip's root),
// as Claude Desktop and claude.ai expect for upload.
func SkillZips(skills fs.FS, dir string) ([]string, error) {
	names, err := SkillNames(skills)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var paths []string
	for _, name := range names {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		err := fs.WalkDir(skills, name, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := fs.ReadFile(skills, p)
			if err != nil {
				return err
			}
			w, err := zw.Create(p)
			if err != nil {
				return err
			}
			_, err = w.Write(data)
			return err
		})
		if err == nil {
			err = zw.Close()
		}
		if err != nil {
			return nil, err
		}
		out := filepath.Join(dir, name+".zip")
		if err := os.WriteFile(out, buf.Bytes(), 0o644); err != nil {
			return nil, err
		}
		paths = append(paths, out)
	}
	return paths, nil
}

// ── JSON configs (Cursor, Claude Desktop) ───────────────────────────────────

// mergeJSON sets or deletes mcpServers.exodus in a JSON config file,
// keeping everything else. The previous file is kept as <file>.bak.
func mergeJSON(path string, server map[string]any) error {
	doc := map[string]any{}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if len(bytes.TrimSpace(data)) > 0 {
			if err := json.Unmarshal(data, &doc); err != nil {
				return fmt.Errorf(i18n.T("%s: не JSON, не трогаю: %w", "%s: not JSON, leaving it alone: %w"), path, err)
			}
		}
		if err := os.WriteFile(path+".bak", data, 0o600); err != nil {
			return err
		}
	case errors.Is(err, os.ErrNotExist):
		if server == nil {
			return nil
		}
	default:
		return err
	}
	servers, _ := doc["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	if server == nil {
		delete(servers, ServerName)
	} else {
		servers[ServerName] = server
	}
	doc["mcpServers"] = servers
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o600)
}

func jsonHas(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var doc struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	return json.Unmarshal(data, &doc) == nil && doc.MCPServers[ServerName] != nil
}
