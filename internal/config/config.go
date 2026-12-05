// Package config stores logins ("contexts"), one per project, in
// ~/.config/exodus/config.json (mode 0600).
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/exodushost/exodus/internal/i18n"
)

// Context is one login: an API token and the project it belongs to.
type Context struct {
	Endpoint    string `json:"endpoint,omitempty"`
	Token       string `json:"token"`
	ProjectID   string `json:"project_id"`
	ProjectName string `json:"project_name"`
	// SSHKeyID is the CLI's SSH key as registered in this project.
	SSHKeyID string `json:"ssh_key_id,omitempty"`
}

type Config struct {
	Current  string              `json:"current,omitempty"`
	Contexts map[string]*Context `json:"contexts"`
	path     string
}

// Dir is where the config, the CLI's SSH key and known_hosts live:
// $EXODUS_CONFIG_DIR, else $XDG_CONFIG_HOME/exodus, else ~/.config/exodus
// (%APPDATA%\exodus on Windows).
func Dir() (string, error) {
	if d := os.Getenv("EXODUS_CONFIG_DIR"); d != "" {
		return d, nil
	}
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "exodus"), nil
	}
	if runtime.GOOS == "windows" {
		if d := os.Getenv("APPDATA"); d != "" {
			return filepath.Join(d, "exodus"), nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "exodus"), nil
}

// Load reads the config; a missing file is an empty config.
func Load() (*Config, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	c := &Config{Contexts: map[string]*Context{}, path: filepath.Join(dir, "config.json")}
	data, err := os.ReadFile(c.path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, c); err != nil {
		return nil, fmt.Errorf("%s: %w", c.path, err)
	}
	if c.Contexts == nil {
		c.Contexts = map[string]*Context{}
	}
	return c, nil
}

// Save writes the config atomically, readable only by the user.
func (c *Config) Save() error {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// Path is the config file's location.
func (c *Config) Path() string { return c.path }

// Names lists the contexts in order.
func (c *Config) Names() []string {
	names := make([]string, 0, len(c.Contexts))
	for n := range c.Contexts {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Active is the context to use: `name` if given, else the current one.
func (c *Config) Active(name string) (string, *Context, error) {
	if name == "" {
		name = c.Current
	}
	if name == "" {
		return "", nil, nil
	}
	ctx, ok := c.Contexts[name]
	if !ok {
		return "", nil, fmt.Errorf(i18n.T("нет входа с именем %q; список: exodus context ls", "no login named %q; list: exodus context ls"), name)
	}
	return name, ctx, nil
}

// Put stores a login and makes it current. A login to a project that is
// already saved replaces it; otherwise the name is the project's, made unique.
func (c *Config) Put(ctx *Context) string {
	for name, existing := range c.Contexts {
		if existing.ProjectID == ctx.ProjectID && existing.Endpoint == ctx.Endpoint {
			if ctx.SSHKeyID == "" {
				ctx.SSHKeyID = existing.SSHKeyID
			}
			c.Contexts[name] = ctx
			c.Current = name
			return name
		}
	}
	base := Slug(ctx.ProjectName)
	name := base
	for i := 2; c.Contexts[name] != nil; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	c.Contexts[name] = ctx
	c.Current = name
	return name
}

// Slug turns a project name into a context name: lower-case letters, digits
// and dashes (Cyrillic is kept, it is fine in a shell argument).
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r >= 'а' && r <= 'я', r == 'ё':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "project"
	}
	return out
}
