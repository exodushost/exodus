// Package mcp serves the exodus.host tools over the Model Context Protocol
// (stdio), for Claude Code, Codex, Cursor, Claude Desktop and other agents.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/exodushost/exodus/internal/api"
	"github.com/exodushost/exodus/internal/core"
)

const program = "exodus-mcp"

// waitBudget caps how long one tool call waits for a server to settle, so
// clients with short tool timeouts get an answer; the agent can call
// wait_server to keep waiting.
var waitBudget = 50 * time.Second

const instructions = `exodus.host is a VPS hosting (Russian-language panel at https://exodus.host/panel).
These tools manage the servers of ONE project (the one the user approved at login) and run commands on them over SSH.

- Not logged in? Call login, show the user the link and code, then call login_status.
- Servers created on plans get their own public IPv4 (` + "`private_ip`" + ` when it is not a 10.x address) with all ports reachable unless a firewall says otherwise. Older servers are reachable only via SSH (a forwarded port on the node's IP); for them, check web apps from the server itself (curl localhost) or with ` + "`exodus tunnel <server> <port>`" + `.
- Plan servers have a monthly outbound traffic quota (traffic_quota_tb); past it the port is slowed to 100 Mbit/s (throttled) until the 1st.
- create_server, resize_server and volumes cost money (billed hourly from the project balance). Confirm the plan and name with the user before creating, and before delete_server or rollback_snapshot (irreversible).
- run_command runs as root via a non-interactive shell. For long jobs (builds, big installs) start them with nohup/systemd and poll logs, rather than one call that runs for many minutes.
- Never print the root password or API tokens back to the user unless they ask.`

// Serve runs the MCP server on stdin/stdout until the client disconnects.
func Serve(ctx context.Context) error {
	return New().Run(ctx, &mcp.StdioTransport{})
}

// New builds the server with all tools.
func New() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "exodus", Title: "exodus.host", Version: core.Version},
		&mcp.ServerOptions{Instructions: instructions})
	h := &handlers{}
	h.register(s)
	return s
}

type obj = map[string]any

type handlers struct {
	mu    sync.Mutex
	login *pendingLogin
}

type pendingLogin struct {
	start  *api.LoginStart
	done   chan struct{}
	result string // project name on success
	err    error
}

func session(ctx context.Context) (*core.Session, error) {
	s, err := core.Open(ctx, "", program)
	if errors.Is(err, core.ErrNotLoggedIn) {
		return nil, errors.New("not logged in to exodus.host: call the `login` tool and ask the user to approve access in the browser")
	}
	return s, err
}

func ptr[T any](v T) *T { return &v }

var (
	readOnly    = &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: ptr(true)}
	mutating    = &mcp.ToolAnnotations{DestructiveHint: ptr(false), OpenWorldHint: ptr(true)}
	destructive = &mcp.ToolAnnotations{DestructiveHint: ptr(true), OpenWorldHint: ptr(true)}
)

// serverView is what agents see of a server.
func serverView(srv *api.Server) obj {
	v := obj{
		"id": srv.ID, "name": srv.Name, "status": srv.Status,
		"vcpu": srv.VCPU, "ram_gb": srv.RAMMB / 1024, "disk_gb": srv.DiskGB, "dedicated_cores": srv.Dedicated,
		"image": srv.ImageID, "region": srv.RegionID, "private_ip": srv.PrivateIP,
		"firewall_ids": srv.FirewallIDs, "created_at": srv.CreatedAt,
	}
	if host, port, ok := srv.SSHAddress(); ok {
		v["ssh"] = fmt.Sprintf("ssh -p %d root@%s", port, host)
		v["ssh_cli"] = "exodus ssh " + srv.Name
		v["ssh_available"] = srv.SSHAvailable
	}
	if srv.PlanID != nil {
		v["plan"], v["port_mbps"] = *srv.PlanID, srv.NetMbps
		v["traffic_used_bytes"], v["throttled"] = srv.TrafficUsedBytes, srv.Throttled
		if srv.TrafficQuotaTB != nil {
			v["traffic_quota_tb"] = *srv.TrafficQuotaTB
		}
	}
	if srv.VPCID != nil {
		v["vpc_id"], v["vpc_ip"] = *srv.VPCID, srv.VPCIP
	}
	if srv.LastError != nil && *srv.LastError != "" {
		v["last_error"] = *srv.LastError
	}
	if srv.NetworkBlocked {
		v["network_blocked"] = true
	}
	if srv.AdminSuspended {
		v["admin_suspended"] = true
	}
	return v
}

// waitSettled waits for the server within the call budget.
func waitSettled(ctx context.Context, s *core.Session, id, want string) (*api.Server, bool, error) {
	wctx, cancel := context.WithTimeout(ctx, waitBudget)
	defer cancel()
	srv, err := s.API.WaitServer(wctx, id, want)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		srv, err = s.API.GetServer(ctx, id)
		return srv, false, err
	}
	return srv, err == nil, err
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func absPath(p string) (string, error) {
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, p[2:])
	}
	return filepath.Abs(p)
}
