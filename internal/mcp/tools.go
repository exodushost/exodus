package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/exodushost/exodus/internal/api"
	"github.com/exodushost/exodus/internal/core"
	"github.com/exodushost/exodus/internal/sshx"
)

// ── Inputs ──────────────────────────────────────────────────────────────────

type noInput struct{}

type serverRef struct {
	Server string `json:"server" jsonschema:"server name or id"`
}

type createServerIn struct {
	Name      string   `json:"name" jsonschema:"server name, e.g. web"`
	Plan      string   `json:"plan" jsonschema:"plan id from catalog, e.g. lc-1 (Low Cost: shared vCPU), tb-2 (Turbo: higher CPU priority, faster port), tt-1 (Titan: dedicated physical cores)"`
	Image     string   `json:"image,omitempty" jsonschema:"image id from catalog; default ubuntu-24.04"`
	Region    string   `json:"region,omitempty" jsonschema:"region id; default: first available"`
	SSHKeys   []string `json:"ssh_keys,omitempty" jsonschema:"extra project SSH keys (names or ids); the exodus CLI key is always added"`
	Firewalls []string `json:"firewalls,omitempty" jsonschema:"firewalls to apply (names or ids)"`
	VPC       string   `json:"vpc,omitempty" jsonschema:"VPC to join (name or id)"`
}

type powerIn struct {
	Server string `json:"server" jsonschema:"server name or id"`
	Action string `json:"action" jsonschema:"start, shutdown (graceful), stop (hard power-off) or reboot"`
}

type waitIn struct {
	Server string `json:"server" jsonschema:"server name or id"`
	Status string `json:"status,omitempty" jsonschema:"status to wait for: running or stopped; default: any settled status"`
}

type resizeIn struct {
	Server string `json:"server" jsonschema:"server name or id"`
	Plan   string `json:"plan" jsonschema:"new plan id of the same tier (lc-*, tb-* or tt-*); its disk must not be smaller"`
}

type runIn struct {
	Server         string `json:"server" jsonschema:"server name or id"`
	Command        string `json:"command" jsonschema:"shell command, run as root with /bin/sh -c semantics"`
	Stdin          string `json:"stdin,omitempty" jsonschema:"text passed to the command's stdin"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"kill the command after this many seconds; default 300, max 1800"`
}

type uploadIn struct {
	Server     string `json:"server" jsonschema:"server name or id"`
	LocalPath  string `json:"local_path" jsonschema:"absolute path of a local file or directory on this computer"`
	RemotePath string `json:"remote_path" jsonschema:"absolute destination on the server, e.g. /opt/app; a directory's contents land inside it"`
	Clean      bool   `json:"clean,omitempty" jsonschema:"empty the remote directory first, so files deleted locally disappear too"`
}

type writeIn struct {
	Server  string `json:"server" jsonschema:"server name or id"`
	Path    string `json:"path" jsonschema:"absolute file path on the server; parent directories are created"`
	Content string `json:"content" jsonschema:"full file content"`
	Mode    string `json:"mode,omitempty" jsonschema:"chmod mode, e.g. 600 or 755"`
}

type readIn struct {
	Server   string `json:"server" jsonschema:"server name or id"`
	Path     string `json:"path" jsonschema:"absolute file path on the server"`
	MaxBytes int    `json:"max_bytes,omitempty" jsonschema:"read at most this many bytes; default 100000"`
}

type ruleIn struct {
	Protocol    string `json:"protocol" jsonschema:"tcp, udp, icmp or any"`
	Ports       string `json:"ports,omitempty" jsonschema:"e.g. 22, 80,443 or 8000-8100; empty = all ports"`
	Source      string `json:"source,omitempty" jsonschema:"IPv4 address or CIDR allowed to connect; empty = anywhere"`
	Description string `json:"description,omitempty"`
}

type firewallIn struct {
	Name  string   `json:"name" jsonschema:"firewall name"`
	Rules []ruleIn `json:"rules" jsonschema:"allowed inbound traffic; everything else is dropped"`
}

type setRulesIn struct {
	Firewall string   `json:"firewall" jsonschema:"firewall name or id"`
	Rules    []ruleIn `json:"rules" jsonschema:"the complete new rule list"`
}

type serverFirewallsIn struct {
	Server    string   `json:"server" jsonschema:"server name or id"`
	Firewalls []string `json:"firewalls" jsonschema:"the complete list of firewalls (names or ids) for the server; empty removes all"`
}

type vpcIn struct {
	Name   string `json:"name" jsonschema:"network name"`
	Region string `json:"region,omitempty" jsonschema:"region id; default: first available"`
	CIDR   string `json:"cidr,omitempty" jsonschema:"e.g. 10.20.0.0/24; default: chosen automatically"`
}

type serverVPCIn struct {
	Server string `json:"server" jsonschema:"server name or id"`
	VPC    string `json:"vpc,omitempty" jsonschema:"VPC name or id to join; empty = leave the current VPC"`
}

type snapshotIn struct {
	Server string `json:"server" jsonschema:"server name or id"`
	Name   string `json:"name,omitempty" jsonschema:"snapshot name; default server-date"`
}

type snapshotRef struct {
	Snapshot string `json:"snapshot" jsonschema:"snapshot name or id"`
}

// ── Registration ────────────────────────────────────────────────────────────

func (h *handlers) register(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{Name: "login", Annotations: mutating,
		Description: "Start logging this computer in to exodus.host. Opens the approval page in the browser and returns a link and a code: show both to the user, ask them to check the code and click the allow button (\"Allow access\"), then call login_status."},
		h.loginStart)
	mcp.AddTool(s, &mcp.Tool{Name: "login_status", Annotations: readOnly,
		Description: "Wait (up to ~45 s) for the login started by `login` to be approved. Returns state pending, done or failed."},
		h.loginStatus)
	mcp.AddTool(s, &mcp.Tool{Name: "whoami", Annotations: readOnly,
		Description: "The project these tools work in, and its balance and hourly spend (RUB)."}, whoami)
	mcp.AddTool(s, &mcp.Tool{Name: "catalog", Annotations: readOnly,
		Description: "Regions, images and server plans (CPU, RAM, disk, port speed, monthly traffic, price in RUB). Check it before create_server or resize_server."}, catalog)
	mcp.AddTool(s, &mcp.Tool{Name: "list_servers", Annotations: readOnly,
		Description: "All servers of the project with status, plan and SSH address."}, listServers)
	mcp.AddTool(s, &mcp.Tool{Name: "get_server", Annotations: readOnly,
		Description: "One server by name or id."}, getServer)
	mcp.AddTool(s, &mcp.Tool{Name: "create_server", Annotations: mutating,
		Description: "Create a server on a plan (costs money hourly; confirm name and plan with the user). The exodus CLI SSH key is added, so run_command works right away. Waits up to ~50 s for it to run; if still creating, call wait_server."}, createServer)
	mcp.AddTool(s, &mcp.Tool{Name: "wait_server", Annotations: readOnly,
		Description: "Wait (up to ~50 s per call) until the server's current operation finishes."}, waitServer)
	mcp.AddTool(s, &mcp.Tool{Name: "power_server", Annotations: mutating,
		Description: "Start, shut down (graceful), stop (hard power-off) or reboot a server."}, powerServer)
	mcp.AddTool(s, &mcp.Tool{Name: "resize_server", Annotations: mutating,
		Description: "Move a server to another plan of the same tier. If CPU or RAM change, a running server is shut down and started again (about a minute of downtime); the disk can only grow. Confirm with the user."}, resizeServer)
	mcp.AddTool(s, &mcp.Tool{Name: "delete_server", Annotations: destructive,
		Description: "Delete a server with its disk and snapshots. Irreversible: get explicit confirmation from the user first."}, deleteServer)
	mcp.AddTool(s, &mcp.Tool{Name: "authorize_ssh_key", Annotations: mutating,
		Description: "Add the exodus CLI SSH key to root's authorized_keys on a running server (through the guest agent). run_command does this automatically when the key is missing."}, authorizeKey)
	mcp.AddTool(s, &mcp.Tool{Name: "run_command", Annotations: destructive,
		Description: "Run a shell command as root on a running server over SSH. Returns exit code, stdout and stderr (the last 100 KB of each)."}, runCommand)
	mcp.AddTool(s, &mcp.Tool{Name: "upload", Annotations: mutating,
		Description: "Copy a local file or directory to a server. In a git repository only files git tracks or doesn't ignore are sent (no .git); otherwise node_modules, .venv and similar are skipped."}, upload)
	mcp.AddTool(s, &mcp.Tool{Name: "write_file", Annotations: mutating,
		Description: "Write a text file on a server (e.g. a config, docker-compose.yml or systemd unit)."}, writeFile)
	mcp.AddTool(s, &mcp.Tool{Name: "read_file", Annotations: readOnly,
		Description: "Read a text file from a server."}, readFile)
	mcp.AddTool(s, &mcp.Tool{Name: "list_ssh_keys", Annotations: readOnly,
		Description: "SSH keys of the project."}, listKeys)
	mcp.AddTool(s, &mcp.Tool{Name: "list_firewalls", Annotations: readOnly,
		Description: "Firewalls of the project with their rules and servers."}, listFirewalls)
	mcp.AddTool(s, &mcp.Tool{Name: "create_firewall", Annotations: mutating,
		Description: "Create a firewall: a list of allowed inbound rules. Apply it with set_server_firewalls."}, createFirewall)
	mcp.AddTool(s, &mcp.Tool{Name: "set_firewall_rules", Annotations: mutating,
		Description: "Replace all rules of a firewall."}, setFirewallRules)
	mcp.AddTool(s, &mcp.Tool{Name: "set_server_firewalls", Annotations: mutating,
		Description: "Set the complete list of firewalls applied to a server."}, setServerFirewalls)
	mcp.AddTool(s, &mcp.Tool{Name: "list_vpcs", Annotations: readOnly,
		Description: "Private networks (VPC) of the project with member servers and their addresses."}, listVPCs)
	mcp.AddTool(s, &mcp.Tool{Name: "create_vpc", Annotations: mutating,
		Description: "Create a private network between servers of one region."}, createVPC)
	mcp.AddTool(s, &mcp.Tool{Name: "set_server_vpc", Annotations: mutating,
		Description: "Join a server to a VPC, or leave it (empty vpc). A running server gets the address after a reboot."}, setServerVPC)
	mcp.AddTool(s, &mcp.Tool{Name: "list_snapshots", Annotations: readOnly,
		Description: "Disk snapshots of the project's servers."}, listSnapshots)
	mcp.AddTool(s, &mcp.Tool{Name: "create_snapshot", Annotations: mutating,
		Description: "Snapshot a server's disk, e.g. before a risky deploy or upgrade."}, createSnapshot)
	mcp.AddTool(s, &mcp.Tool{Name: "rollback_snapshot", Annotations: destructive,
		Description: "Restore a server's disk to a snapshot; changes made after it are lost. Get explicit confirmation from the user first."}, rollbackSnapshot)
}

// ── Login ───────────────────────────────────────────────────────────────────

func (h *handlers) loginStart(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, obj, error) {
	c, start, err := core.StartLogin(ctx, "", program)
	if err != nil {
		return nil, nil, err
	}
	p := &pendingLogin{start: start, done: make(chan struct{})}
	h.mu.Lock()
	h.login = p
	h.mu.Unlock()
	go func() {
		defer close(p.done)
		bg, cancel := context.WithTimeout(context.Background(), time.Duration(start.ExpiresIn+5)*time.Second)
		defer cancel()
		tok, err := core.PollLogin(bg, c, start)
		if err != nil {
			p.err = err
			return
		}
		s, _, err := core.SaveLogin(bg, "", tok.Token, program)
		if s == nil {
			p.err = err
			return
		}
		p.result = s.Project
	}()
	openBrowser(start.VerificationURL)
	return nil, obj{
		"verification_url": start.VerificationURL,
		"user_code":        start.UserCode,
		"expires_in":       start.ExpiresIn,
		"next":             "Show the user the link and the code. They open the link (it may already be open), check the code and click the allow button (\"Allow access\"). Then call login_status.",
	}, nil
}

func (h *handlers) loginStatus(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, obj, error) {
	h.mu.Lock()
	p := h.login
	h.mu.Unlock()
	if p == nil {
		if s, err := core.Open(ctx, "", program); err == nil {
			return nil, obj{"state": "done", "project": s.Project, "note": "already logged in"}, nil
		}
		return nil, obj{"state": "failed", "error": "no login in progress: call login"}, nil
	}
	select {
	case <-p.done:
	case <-time.After(45 * time.Second):
		return nil, obj{"state": "pending", "user_code": p.start.UserCode, "verification_url": p.start.VerificationURL}, nil
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	if p.err != nil {
		return nil, obj{"state": "failed", "error": p.err.Error()}, nil
	}
	return nil, obj{"state": "done", "project": p.result}, nil
}

// ── Account ─────────────────────────────────────────────────────────────────

func whoami(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, obj, error) {
	s, err := session(ctx)
	if err != nil {
		return nil, nil, err
	}
	tok, err := s.API.Init(ctx)
	if err != nil {
		return nil, nil, core.Explain(err)
	}
	b, err := s.API.Billing(ctx)
	if err != nil {
		return nil, nil, core.Explain(err)
	}
	return nil, obj{
		"project_id": tok.ProjectID, "project_name": tok.ProjectName, "token_name": tok.Name,
		"balance_rub": b.Balance, "spend_per_hour_rub": b.Hourly, "spend_per_month_rub": b.Monthly, "suspended": b.Suspended,
	}, nil
}

func catalog(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, obj, error) {
	s, err := session(ctx)
	if err != nil {
		return nil, nil, err
	}
	cat, err := s.API.Catalog(ctx)
	if err != nil {
		return nil, nil, core.Explain(err)
	}
	price, err := s.API.Pricing(ctx)
	if err != nil {
		return nil, nil, core.Explain(err)
	}
	return nil, obj{
		"regions": cat.Regions, "images": cat.Images,
		"plans":                   cat.Plans,
		"volume_price_per_gb_rub": price.VolumeGB,
		"pricing_note": "Servers are sold as plans: price_month RUB, billed hourly (1/720) while the server exists, running or not. " +
			"traffic_tb is outbound traffic per calendar month; past it the port drops to 100 Mbit/s until the 1st. " +
			"A plan with empty regions is sold out. Tiers: lowcost = shared vCPU, turbo = shared vCPU with higher priority, titan = dedicated physical cores.",
	}, nil
}

// ── Servers ─────────────────────────────────────────────────────────────────

func listServers(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, obj, error) {
	s, err := session(ctx)
	if err != nil {
		return nil, nil, err
	}
	all, err := s.API.Servers(ctx)
	if err != nil {
		return nil, nil, core.Explain(err)
	}
	out := make([]obj, len(all))
	for i := range all {
		out[i] = serverView(&all[i])
	}
	return nil, obj{"servers": out}, nil
}

func resolve(ctx context.Context, ref string) (*core.Session, *api.Server, error) {
	s, err := session(ctx)
	if err != nil {
		return nil, nil, err
	}
	srv, err := s.ResolveServer(ctx, ref)
	return s, srv, err
}

func getServer(ctx context.Context, _ *mcp.CallToolRequest, in serverRef) (*mcp.CallToolResult, obj, error) {
	_, srv, err := resolve(ctx, in.Server)
	if err != nil {
		return nil, nil, err
	}
	return nil, serverView(srv), nil
}

func createServer(ctx context.Context, _ *mcp.CallToolRequest, in createServerIn) (*mcp.CallToolResult, obj, error) {
	s, err := session(ctx)
	if err != nil {
		return nil, nil, err
	}
	srv, _, err := s.CreateServer(ctx, core.CreateOptions{
		Name: in.Name, Image: in.Image, Region: in.Region,
		Plan:    in.Plan,
		SSHKeys: in.SSHKeys, Firewalls: in.Firewalls, VPC: in.VPC,
	})
	if err != nil {
		return nil, nil, err
	}
	srv, ready, err := waitSettled(ctx, s, srv.ID, "running")
	if err != nil {
		return nil, nil, err
	}
	out := serverView(srv)
	if !ready {
		out["note"] = "still creating: call wait_server"
	} else {
		out["note"] = "running; use run_command to work on it. The root password is not returned here; set one with the panel or `exodus server password` if the user needs it."
	}
	return nil, out, nil
}

func waitServer(ctx context.Context, _ *mcp.CallToolRequest, in waitIn) (*mcp.CallToolResult, obj, error) {
	s, srv, err := resolve(ctx, in.Server)
	if err != nil {
		return nil, nil, err
	}
	srv, ready, err := waitSettled(ctx, s, srv.ID, in.Status)
	if err != nil {
		return nil, nil, err
	}
	out := serverView(srv)
	if !ready {
		out["note"] = "still busy: call wait_server again"
	}
	return nil, out, nil
}

func powerServer(ctx context.Context, _ *mcp.CallToolRequest, in powerIn) (*mcp.CallToolResult, obj, error) {
	s, srv, err := resolve(ctx, in.Server)
	if err != nil {
		return nil, nil, err
	}
	if _, err := s.Power(ctx, srv, in.Action, false); err != nil {
		return nil, nil, err
	}
	want := map[string]string{"start": "running", "reboot": "running", "shutdown": "stopped", "stop": "stopped"}[in.Action]
	out, ready, err := waitSettled(ctx, s, srv.ID, want)
	if err != nil {
		return nil, nil, err
	}
	v := serverView(out)
	if !ready {
		v["note"] = "still in progress: call wait_server"
	}
	return nil, v, nil
}

func resizeServer(ctx context.Context, _ *mcp.CallToolRequest, in resizeIn) (*mcp.CallToolResult, obj, error) {
	s, srv, err := resolve(ctx, in.Server)
	if err != nil {
		return nil, nil, err
	}
	var steps []string
	out, err := s.Resize(ctx, srv, in.Plan, func(step string) { steps = append(steps, step) })
	if err != nil {
		return nil, nil, err
	}
	v := serverView(out)
	v["steps"] = steps
	return nil, v, nil
}

func deleteServer(ctx context.Context, _ *mcp.CallToolRequest, in serverRef) (*mcp.CallToolResult, obj, error) {
	s, srv, err := resolve(ctx, in.Server)
	if err != nil {
		return nil, nil, err
	}
	if err := s.API.DeleteServer(ctx, srv.ID); err != nil {
		return nil, nil, core.Explain(err)
	}
	wctx, cancel := context.WithTimeout(ctx, waitBudget)
	defer cancel()
	if err := s.API.WaitServerGone(wctx, srv.ID); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return nil, nil, err
	}
	return nil, obj{"deleted": srv.Name, "id": srv.ID}, nil
}

func authorizeKey(ctx context.Context, _ *mcp.CallToolRequest, in serverRef) (*mcp.CallToolResult, obj, error) {
	s, srv, err := resolve(ctx, in.Server)
	if err != nil {
		return nil, nil, err
	}
	if err := s.Authorize(ctx, srv); err != nil {
		return nil, nil, err
	}
	return nil, obj{"server": srv.Name, "authorized": true}, nil
}

// ── Commands and files ──────────────────────────────────────────────────────

const outputLimit = 100 * 1024

func runCommand(ctx context.Context, _ *mcp.CallToolRequest, in runIn) (*mcp.CallToolResult, obj, error) {
	if strings.TrimSpace(in.Command) == "" {
		return nil, nil, errors.New("command is empty")
	}
	s, srv, err := resolve(ctx, in.Server)
	if err != nil {
		return nil, nil, err
	}
	timeout := 300
	if in.TimeoutSeconds > 0 {
		timeout = min(in.TimeoutSeconds, 1800)
	}
	c, err := s.Dial(ctx, srv)
	if err != nil {
		return nil, nil, err
	}
	defer c.Close()
	var stdin *strings.Reader
	if in.Stdin != "" {
		stdin = strings.NewReader(in.Stdin)
	}
	var res *sshx.Result
	if stdin != nil {
		res, err = sshx.Exec(ctx, c, in.Command, stdin, outputLimit, time.Duration(timeout)*time.Second)
	} else {
		res, err = sshx.Exec(ctx, c, in.Command, nil, outputLimit, time.Duration(timeout)*time.Second)
	}
	if err != nil {
		return nil, nil, err
	}
	out := obj{"exit_code": res.ExitCode, "stdout": res.Stdout, "stderr": res.Stderr}
	if res.Truncated {
		out["truncated"] = "output was longer than 100 KB per stream; only the end is shown"
	}
	if res.TimedOut {
		out["timed_out"] = fmt.Sprintf("killed after %d s; run long jobs in the background (nohup … &, systemd) and poll their logs", timeout)
	}
	return nil, out, nil
}

func upload(ctx context.Context, _ *mcp.CallToolRequest, in uploadIn) (*mcp.CallToolResult, obj, error) {
	if !strings.HasPrefix(in.RemotePath, "/") {
		return nil, nil, errors.New("remote_path must be absolute, e.g. /opt/app")
	}
	local, err := absPath(in.LocalPath)
	if err != nil {
		return nil, nil, err
	}
	s, srv, err := resolve(ctx, in.Server)
	if err != nil {
		return nil, nil, err
	}
	c, err := s.Dial(ctx, srv)
	if err != nil {
		return nil, nil, err
	}
	defer c.Close()
	stats, err := sshx.Upload(ctx, c, local, in.RemotePath, in.Clean)
	if err != nil {
		return nil, nil, err
	}
	return nil, obj{"local_path": local, "remote_path": stats.Dest, "files": stats.Files, "bytes": stats.Bytes, "respected_gitignore": stats.ViaGit}, nil
}

func writeFile(ctx context.Context, _ *mcp.CallToolRequest, in writeIn) (*mcp.CallToolResult, obj, error) {
	if !strings.HasPrefix(in.Path, "/") {
		return nil, nil, errors.New("path must be absolute")
	}
	s, srv, err := resolve(ctx, in.Server)
	if err != nil {
		return nil, nil, err
	}
	c, err := s.Dial(ctx, srv)
	if err != nil {
		return nil, nil, err
	}
	defer c.Close()
	if err := sshx.WriteFile(ctx, c, in.Path, []byte(in.Content), in.Mode); err != nil {
		return nil, nil, err
	}
	return nil, obj{"path": in.Path, "bytes": len(in.Content)}, nil
}

func readFile(ctx context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, obj, error) {
	limit := 100_000
	if in.MaxBytes > 0 {
		limit = min(in.MaxBytes, 1_000_000)
	}
	s, srv, err := resolve(ctx, in.Server)
	if err != nil {
		return nil, nil, err
	}
	c, err := s.Dial(ctx, srv)
	if err != nil {
		return nil, nil, err
	}
	defer c.Close()
	content, size, err := sshx.ReadFile(ctx, c, in.Path, limit)
	if err != nil {
		return nil, nil, err
	}
	out := obj{"path": in.Path, "size": size, "content": content}
	if size > int64(len(content)) {
		out["truncated"] = true
	}
	return nil, out, nil
}

// ── Keys, firewalls, VPCs, snapshots ────────────────────────────────────────

func listKeys(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, obj, error) {
	s, err := session(ctx)
	if err != nil {
		return nil, nil, err
	}
	keys, err := s.API.SSHKeys(ctx)
	if err != nil {
		return nil, nil, core.Explain(err)
	}
	out := make([]obj, len(keys))
	for i, k := range keys {
		out[i] = obj{"id": k.ID, "name": k.Name, "fingerprint": k.Fingerprint}
	}
	return nil, obj{"ssh_keys": out}, nil
}

func listFirewalls(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, obj, error) {
	s, err := session(ctx)
	if err != nil {
		return nil, nil, err
	}
	all, err := s.API.Firewalls(ctx)
	if err != nil {
		return nil, nil, core.Explain(err)
	}
	return nil, obj{"firewalls": all}, nil
}

func toRules(in []ruleIn) []api.Rule {
	rules := []api.Rule{}
	for _, r := range in {
		rule := api.Rule{Protocol: r.Protocol, Description: r.Description}
		if r.Ports != "" {
			rule.Ports = ptr(r.Ports)
		}
		if r.Source != "" {
			rule.Source = ptr(r.Source)
		}
		rules = append(rules, rule)
	}
	return rules
}

func createFirewall(ctx context.Context, _ *mcp.CallToolRequest, in firewallIn) (*mcp.CallToolResult, obj, error) {
	s, err := session(ctx)
	if err != nil {
		return nil, nil, err
	}
	f, err := s.API.CreateFirewall(ctx, in.Name, toRules(in.Rules))
	if err != nil {
		return nil, nil, core.Explain(err)
	}
	return nil, obj{"firewall": f}, nil
}

func setFirewallRules(ctx context.Context, _ *mcp.CallToolRequest, in setRulesIn) (*mcp.CallToolResult, obj, error) {
	s, err := session(ctx)
	if err != nil {
		return nil, nil, err
	}
	f, err := s.ResolveFirewall(ctx, in.Firewall)
	if err != nil {
		return nil, nil, err
	}
	out, err := s.API.UpdateFirewall(ctx, f.ID, f.Name, toRules(in.Rules))
	if err != nil {
		return nil, nil, core.Explain(err)
	}
	return nil, obj{"firewall": out}, nil
}

func setServerFirewalls(ctx context.Context, _ *mcp.CallToolRequest, in serverFirewallsIn) (*mcp.CallToolResult, obj, error) {
	s, srv, err := resolve(ctx, in.Server)
	if err != nil {
		return nil, nil, err
	}
	ids, err := s.ResolveFirewalls(ctx, in.Firewalls)
	if err != nil {
		return nil, nil, err
	}
	if err := s.API.SetServerFirewalls(ctx, srv.ID, ids); err != nil {
		return nil, nil, core.Explain(err)
	}
	return nil, obj{"server": srv.Name, "firewall_ids": ids}, nil
}

func listVPCs(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, obj, error) {
	s, err := session(ctx)
	if err != nil {
		return nil, nil, err
	}
	all, err := s.API.VPCs(ctx)
	if err != nil {
		return nil, nil, core.Explain(err)
	}
	return nil, obj{"vpcs": all}, nil
}

func createVPC(ctx context.Context, _ *mcp.CallToolRequest, in vpcIn) (*mcp.CallToolResult, obj, error) {
	s, err := session(ctx)
	if err != nil {
		return nil, nil, err
	}
	region := in.Region
	if region == "" {
		cat, err := s.API.Catalog(ctx)
		if err != nil {
			return nil, nil, core.Explain(err)
		}
		for _, r := range cat.Regions {
			if r.Available {
				region = r.ID
				break
			}
		}
	}
	var cidr *string
	if in.CIDR != "" {
		cidr = ptr(in.CIDR)
	}
	v, err := s.API.CreateVPC(ctx, in.Name, region, cidr)
	if err != nil {
		return nil, nil, core.Explain(err)
	}
	wctx, cancel := context.WithTimeout(ctx, waitBudget)
	defer cancel()
	if ready, err := s.API.WaitVPC(wctx, v.ID, false); err == nil {
		v = ready
	} else if !errors.Is(err, context.DeadlineExceeded) {
		return nil, nil, err
	}
	return nil, obj{"vpc": v}, nil
}

func setServerVPC(ctx context.Context, _ *mcp.CallToolRequest, in serverVPCIn) (*mcp.CallToolResult, obj, error) {
	s, srv, err := resolve(ctx, in.Server)
	if err != nil {
		return nil, nil, err
	}
	var id *string
	if in.VPC != "" {
		v, err := s.ResolveVPC(ctx, in.VPC)
		if err != nil {
			return nil, nil, err
		}
		id = &v.ID
	}
	if err := s.API.SetServerVPC(ctx, srv.ID, id); err != nil {
		return nil, nil, core.Explain(err)
	}
	out, _, err := waitSettled(ctx, s, srv.ID, "")
	if err != nil {
		return nil, nil, err
	}
	v := serverView(out)
	if id != nil && out.Status == "running" {
		v["note"] = "reboot the server (power_server reboot) for the VPC interface to come up"
	}
	return nil, v, nil
}

func listSnapshots(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, obj, error) {
	s, err := session(ctx)
	if err != nil {
		return nil, nil, err
	}
	all, err := s.API.Snapshots(ctx)
	if err != nil {
		return nil, nil, core.Explain(err)
	}
	return nil, obj{"snapshots": all}, nil
}

func createSnapshot(ctx context.Context, _ *mcp.CallToolRequest, in snapshotIn) (*mcp.CallToolResult, obj, error) {
	s, srv, err := resolve(ctx, in.Server)
	if err != nil {
		return nil, nil, err
	}
	name := in.Name
	if name == "" {
		name = srv.Name + "-" + time.Now().Format("2006-01-02-1504")
	}
	snap, err := s.API.CreateSnapshot(ctx, srv.ID, name)
	if err != nil {
		return nil, nil, core.Explain(err)
	}
	deadline := time.Now().Add(waitBudget)
	for snap.Status != "ready" && snap.Status != "error" && time.Now().Before(deadline) {
		time.Sleep(api.PollInterval)
		all, err := s.API.Snapshots(ctx)
		if err != nil {
			return nil, nil, core.Explain(err)
		}
		for i := range all {
			if all[i].ID == snap.ID {
				snap = &all[i]
			}
		}
	}
	return nil, obj{"snapshot": snap}, nil
}

func rollbackSnapshot(ctx context.Context, _ *mcp.CallToolRequest, in snapshotRef) (*mcp.CallToolResult, obj, error) {
	s, err := session(ctx)
	if err != nil {
		return nil, nil, err
	}
	snap, err := s.ResolveSnapshot(ctx, in.Snapshot)
	if err != nil {
		return nil, nil, err
	}
	if err := s.API.RollbackSnapshot(ctx, snap.ID); err != nil {
		return nil, nil, core.Explain(err)
	}
	out, ready, err := waitSettled(ctx, s, snap.ServerID, "")
	if err != nil {
		return nil, nil, err
	}
	v := serverView(out)
	if !ready {
		v["note"] = "still restoring: call wait_server"
	}
	return nil, v, nil
}
