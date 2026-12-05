package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/exodushost/exodus/internal/i18n"
)

// ── Claude Code ─────────────────────────────────────────────────────────────

func claudeCode() *Agent {
	return &Agent{
		ID: "claude-code", Name: "Claude Code",
		Found: func(e *Env) bool {
			_, err := e.LookPath("claude")
			return err == nil || exists(filepath.Join(e.Home, ".claude"))
		},
		MCP: func(e *Env, remove bool) (string, error) {
			claude, err := e.LookPath("claude")
			if err != nil {
				return "", errors.New(i18n.T("не найдена команда claude; или поставьте плагин: /plugin marketplace add exodushost/exodus", "the claude command was not found; or install the plugin: /plugin marketplace add exodushost/exodus"))
			}
			_ = e.Run(claude, "mcp", "remove", "--scope", "user", ServerName)
			if remove {
				return i18n.T("убран из MCP (user scope)", "removed from MCP (user scope)"), nil
			}
			if err := e.Run(claude, "mcp", "add", "--scope", "user", ServerName, "--", e.Exe, "mcp"); err != nil {
				return "", err
			}
			return i18n.T("MCP-сервер добавлен: claude mcp add --scope user exodus", "MCP server added: claude mcp add --scope user exodus"), nil
		},
		HasMCP: func(e *Env) bool {
			data, err := os.ReadFile(filepath.Join(e.Home, ".claude.json"))
			if err != nil {
				return false
			}
			var doc struct {
				MCPServers map[string]json.RawMessage `json:"mcpServers"`
			}
			return json.Unmarshal(data, &doc) == nil && doc.MCPServers[ServerName] != nil
		},
		SkillsDir: func(e *Env) string { return filepath.Join(e.Home, ".claude", "skills") },
	}
}

// ── Codex ───────────────────────────────────────────────────────────────────

func codexHome(e *Env) string {
	if d := os.Getenv("CODEX_HOME"); d != "" {
		return d
	}
	return filepath.Join(e.Home, ".codex")
}

func codex() *Agent {
	return &Agent{
		ID: "codex", Name: "Codex",
		Found: func(e *Env) bool {
			_, err := e.LookPath("codex")
			return err == nil || exists(codexHome(e))
		},
		MCP: func(e *Env, remove bool) (string, error) {
			path := filepath.Join(codexHome(e), "config.toml")
			block := ""
			if !remove {
				block = codexBlock(e.Exe)
			}
			if err := upsertTOMLTable(path, "mcp_servers."+ServerName, block); err != nil {
				return "", err
			}
			if remove {
				return i18n.T("убран из ", "removed from ") + path, nil
			}
			return i18n.T("MCP-сервер записан в ", "MCP server written to ") + path, nil
		},
		HasMCP: func(e *Env) bool {
			data, err := os.ReadFile(filepath.Join(codexHome(e), "config.toml"))
			return err == nil && strings.Contains(string(data), "[mcp_servers."+ServerName+"]")
		},
		// Codex and Cursor both read user skills from ~/.agents/skills.
		SkillsDir: func(e *Env) string { return filepath.Join(e.Home, ".agents", "skills") },
	}
}

func tomlString(s string) string {
	b, _ := json.Marshal(s) // JSON string escapes are valid TOML basic-string escapes
	return string(b)
}

// codexBlock: long tool timeout because run_command may build or install
// for many minutes (Codex's default is 60 s).
func codexBlock(exe string) string {
	return fmt.Sprintf("[mcp_servers.%s]\ncommand = %s\nargs = [\"mcp\"]\nstartup_timeout_sec = 20\ntool_timeout_sec = 1800\n",
		ServerName, tomlString(exe))
}

// upsertTOMLTable replaces the table `name` and its sub-tables in a TOML
// file with block ("" removes it), leaving every other line as it was.
func upsertTOMLTable(path, name, block string) error {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if errors.Is(err, os.ErrNotExist) && block == "" {
		return nil
	}
	var kept []string
	skipping := false
	for _, line := range strings.SplitAfter(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			header := strings.Trim(trimmed, "[] \t")
			if i := strings.Index(header, "#"); i >= 0 {
				header = strings.TrimSpace(header[:i])
				header = strings.TrimRight(header, "]")
			}
			skipping = header == name || strings.HasPrefix(header, name+".")
		}
		if !skipping && line != "" {
			kept = append(kept, line)
		}
	}
	out := strings.Join(kept, "")
	if block != "" {
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		if out != "" && !strings.HasSuffix(out, "\n\n") {
			out += "\n"
		}
		out += block
	}
	if len(data) > 0 {
		if err := os.WriteFile(path+".bak", data, 0o600); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(out), 0o600)
}

// ── Cursor ──────────────────────────────────────────────────────────────────

func cursor() *Agent {
	path := func(e *Env) string { return filepath.Join(e.Home, ".cursor", "mcp.json") }
	return &Agent{
		ID: "cursor", Name: "Cursor",
		Found: func(e *Env) bool {
			_, err := e.LookPath("cursor")
			return err == nil || exists(filepath.Join(e.Home, ".cursor"))
		},
		MCP: func(e *Env, remove bool) (string, error) {
			var server map[string]any
			if !remove {
				server = map[string]any{"type": "stdio", "command": e.Exe, "args": []string{"mcp"}}
			}
			if err := mergeJSON(path(e), server); err != nil {
				return "", err
			}
			if remove {
				return i18n.T("убран из ", "removed from ") + path(e), nil
			}
			return i18n.T("MCP-сервер записан в ", "MCP server written to ") + path(e), nil
		},
		HasMCP:    func(e *Env) bool { return jsonHas(path(e)) },
		SkillsDir: func(e *Env) string { return filepath.Join(e.Home, ".agents", "skills") },
	}
}

// ── Claude Desktop ──────────────────────────────────────────────────────────

func desktopConfig(e *Env) string {
	switch e.GOOS {
	case "darwin":
		return filepath.Join(e.Home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
	case "windows":
		if d := os.Getenv("APPDATA"); d != "" {
			return filepath.Join(d, "Claude", "claude_desktop_config.json")
		}
		return filepath.Join(e.Home, "AppData", "Roaming", "Claude", "claude_desktop_config.json")
	}
	return filepath.Join(e.Home, ".config", "Claude", "claude_desktop_config.json")
}

func claudeDesktop() *Agent {
	return &Agent{
		ID: "claude-desktop", Name: "Claude Desktop",
		Found: func(e *Env) bool { return exists(filepath.Dir(desktopConfig(e))) },
		MCP: func(e *Env, remove bool) (string, error) {
			var server map[string]any
			if !remove {
				// Desktop doesn't see the shell's PATH: the command is absolute.
				server = map[string]any{"command": e.Exe, "args": []string{"mcp"}}
			}
			if err := mergeJSON(desktopConfig(e), server); err != nil {
				return "", err
			}
			if remove {
				return i18n.T("убран из ", "removed from ") + desktopConfig(e), nil
			}
			return i18n.T("MCP-сервер записан в ", "MCP server written to ") + desktopConfig(e) + i18n.T(" (перезапустите Claude Desktop)", " (restart Claude Desktop)"), nil
		},
		HasMCP:    func(e *Env) bool { return jsonHas(desktopConfig(e)) },
		SkillsDir: func(*Env) string { return "" },
	}
}
