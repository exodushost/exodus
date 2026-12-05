package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/exodushost/exodus/internal/i18n"
	"github.com/exodushost/exodus/internal/testapi"
)

// The assertions below quote the Russian texts.
func init() { i18n.Use("ru") }

func connect(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	serverT, clientT := mcp.NewInMemoryTransports()
	if _, err := New().Connect(ctx, serverT, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func text(r *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestToolsList(t *testing.T) {
	cs := connect(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		names[tool.Name] = tool
	}
	for _, want := range []string{"login", "login_status", "whoami", "catalog", "list_servers", "create_server", "run_command", "upload", "write_file", "read_file", "delete_server", "rollback_snapshot"} {
		if names[want] == nil {
			t.Errorf("tool %s missing", want)
		}
	}
	if d := names["delete_server"].Annotations.DestructiveHint; d == nil || !*d {
		t.Error("delete_server must be marked destructive")
	}
	if !names["list_servers"].Annotations.ReadOnlyHint {
		t.Error("list_servers must be read-only")
	}
	schema, _ := json.Marshal(names["create_server"].InputSchema)
	if !strings.Contains(string(schema), `"required":["name","plan"]`) {
		t.Errorf("create_server required fields: %s", schema)
	}
}

func TestListServersAgainstFakeAPI(t *testing.T) {
	fake := testapi.New(t)
	t.Setenv("EXODUS_CONFIG_DIR", t.TempDir())
	t.Setenv("EXODUS_TOKEN", testapi.Token)
	t.Setenv("EXODUS_ENDPOINT", fake.Endpoint())
	cs := connect(t)

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_servers"})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("tool error: %s", text(res))
	}
	out := text(res)
	if !strings.Contains(out, `"ssh":"ssh -p 22001 root@203.0.113.10"`) || !strings.Contains(out, `"name":"db"`) {
		t.Fatalf("unexpected output: %s", out)
	}

	res, err = cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_server", Arguments: map[string]any{"server": "nope"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(text(res), "не найден") {
		t.Fatalf("want a tool error for an unknown server, got %s", text(res))
	}
}

func TestNotLoggedIn(t *testing.T) {
	t.Setenv("EXODUS_CONFIG_DIR", t.TempDir())
	t.Setenv("EXODUS_TOKEN", "")
	cs := connect(t)
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "whoami"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(text(res), "login") {
		t.Fatalf("want a hint to call login, got %s", text(res))
	}
}
