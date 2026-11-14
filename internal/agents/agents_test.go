package agents

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

var skills = fstest.MapFS{
	"exodus/SKILL.md":                     {Data: []byte("---\nname: exodus\n---\n")},
	"exodus-deploy/SKILL.md":              {Data: []byte("---\nname: exodus-deploy\n---\n")},
	"exodus-deploy/references/systemd.md": {Data: []byte("unit")},
}

func testEnv(t *testing.T) *Env {
	t.Setenv("CODEX_HOME", "")
	return &Env{
		Home: t.TempDir(), Exe: "/opt/homebrew/bin/exodus", Skills: skills, GOOS: "darwin",
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
		Run:      func(string, ...string) error { return nil },
	}
}

func TestCodexTOMLKeepsOtherSettings(t *testing.T) {
	e := testEnv(t)
	path := filepath.Join(e.Home, ".codex", "config.toml")
	os.MkdirAll(filepath.Dir(path), 0o755)
	original := "model = \"o3\"\n\n[mcp_servers.other]\ncommand = \"x\"\n\n[mcp_servers.exodus]\ncommand = \"old\"\n\n[mcp_servers.exodus.env]\nA = \"1\"\n\n[profiles.fast]\nmodel = \"mini\"\n"
	os.WriteFile(path, []byte(original), 0o600)

	a := codex()
	if _, err := a.MCP(e, false); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	s := string(got)
	for _, want := range []string{`model = "o3"`, "[mcp_servers.other]", "[profiles.fast]", `model = "mini"`, `command = "/opt/homebrew/bin/exodus"`, "tool_timeout_sec = 1800"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	if strings.Contains(s, `"old"`) || strings.Contains(s, "[mcp_servers.exodus.env]") {
		t.Errorf("old exodus table left:\n%s", s)
	}
	if strings.Count(s, "[mcp_servers.exodus]") != 1 || !a.HasMCP(e) {
		t.Errorf("want exactly one exodus table:\n%s", s)
	}
	if bak, _ := os.ReadFile(path + ".bak"); string(bak) != original {
		t.Error("backup missing")
	}
	// Re-running is stable.
	a.MCP(e, false)
	again, _ := os.ReadFile(path)
	if string(again) != s {
		t.Errorf("not idempotent:\n%s\n---\n%s", s, again)
	}
	if _, err := a.MCP(e, true); err != nil {
		t.Fatal(err)
	}
	removed, _ := os.ReadFile(path)
	if strings.Contains(string(removed), "exodus") || !strings.Contains(string(removed), "[profiles.fast]") {
		t.Errorf("remove broke the file:\n%s", removed)
	}
}

func TestJSONConfigsKeepOtherServers(t *testing.T) {
	e := testEnv(t)
	path := filepath.Join(e.Home, ".cursor", "mcp.json")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(`{"mcpServers":{"github":{"command":"gh"}},"other":true}`), 0o600)
	if _, err := cursor().MCP(e, false); err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	servers := doc["mcpServers"].(map[string]any)
	if servers["github"] == nil || doc["other"] != true {
		t.Fatalf("lost other settings: %s", data)
	}
	ex := servers["exodus"].(map[string]any)
	if ex["command"] != e.Exe || ex["args"].([]any)[0] != "mcp" {
		t.Fatalf("bad exodus entry: %s", data)
	}

	// Claude Desktop: file doesn't exist yet → created.
	desk := claudeDesktop()
	if _, err := desk.MCP(e, false); err != nil {
		t.Fatal(err)
	}
	if !desk.HasMCP(e) {
		t.Fatal("desktop config not written")
	}
	if !strings.HasSuffix(desktopConfig(e), filepath.Join("Library", "Application Support", "Claude", "claude_desktop_config.json")) {
		t.Fatal(desktopConfig(e))
	}
}

func TestSkills(t *testing.T) {
	e := testEnv(t)
	dir := filepath.Join(e.Home, ".agents", "skills")
	os.MkdirAll(filepath.Join(dir, "exodus", "stale"), 0o755)
	os.MkdirAll(filepath.Join(dir, "someone-elses"), 0o755)
	names, err := InstallSkills(skills, dir)
	if err != nil || len(names) != 2 {
		t.Fatal(names, err)
	}
	if !HasSkills(skills, dir) || exists(filepath.Join(dir, "exodus", "stale")) || !exists(filepath.Join(dir, "someone-elses")) {
		t.Fatal("install should replace only our skills")
	}
	if !exists(filepath.Join(dir, "exodus-deploy", "references", "systemd.md")) {
		t.Fatal("nested files missing")
	}
	zips, err := SkillZips(skills, filepath.Join(e.Home, "zips"))
	if err != nil || len(zips) != 2 {
		t.Fatal(zips, err)
	}
	r, err := zip.OpenReader(zips[1])
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.File[0].Name != "exodus-deploy/SKILL.md" && r.File[0].Name != "exodus-deploy/references/systemd.md" {
		t.Fatalf("zip must hold the skill folder at its root, got %s", r.File[0].Name)
	}
	if err := RemoveSkills(skills, dir); err != nil || HasSkills(skills, dir) || !exists(filepath.Join(dir, "someone-elses")) {
		t.Fatal("remove should delete only our skills")
	}
}

func TestFind(t *testing.T) {
	e := testEnv(t)
	os.MkdirAll(filepath.Join(e.Home, ".cursor"), 0o755)
	found, err := Find(e, nil)
	if err != nil || len(found) != 1 || found[0].ID != "cursor" {
		t.Fatalf("%v %v", found, err)
	}
	if _, err := Find(e, []string{"vscode"}); err == nil {
		t.Fatal("unknown agent must fail")
	}
}
