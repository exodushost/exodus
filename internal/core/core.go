// Package core is what the CLI and the MCP server share: the logged-in
// session, finding servers by name, the CLI's SSH key in the project, and
// the multi-step operations (create and wait, resize with restart, login).
package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/exodushost/exodus/internal/api"
	"github.com/exodushost/exodus/internal/config"
	"github.com/exodushost/exodus/internal/i18n"
	"github.com/exodushost/exodus/internal/sshx"
)

// Version is set at build time (goreleaser ldflags).
var Version = "dev"

// UserAgent identifies the program to the API.
func UserAgent(program string) string { return program + "/" + Version }

// ErrNotLoggedIn: no saved login and no EXODUS_TOKEN.
var ErrNotLoggedIn = i18n.Error("вы не вошли в exodus.host: выполните `exodus login`", "you are not logged in to exodus.host: run `exodus login`")

// Session is a client for the active login.
type Session struct {
	API     *api.Client
	Dir     string
	Config  *config.Config
	Name    string          // context name; empty when the token comes from EXODUS_TOKEN
	Context *config.Context // nil when the token comes from EXODUS_TOKEN
	Project string          // project name
	// Progress, if set, hears about waits (e.g. for a fresh server's SSH).
	Progress func(string)
}

func (s *Session) progress(msg string) {
	if s.Progress != nil {
		s.Progress(msg)
	}
}

// Open picks the login: EXODUS_TOKEN (and EXODUS_ENDPOINT) win, then the
// named context, then the current one.
func Open(ctx context.Context, contextName, program string) (*Session, error) {
	dir, err := config.Dir()
	if err != nil {
		return nil, err
	}
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	s := &Session{Dir: dir, Config: cfg}
	if tok := os.Getenv("EXODUS_TOKEN"); tok != "" && contextName == "" {
		s.API = api.New(os.Getenv("EXODUS_ENDPOINT"), tok, UserAgent(program))
		info, err := s.API.Init(ctx)
		if err != nil {
			return nil, fmt.Errorf("EXODUS_TOKEN: %w", err)
		}
		s.Project = info.ProjectName
		return s, nil
	}
	name, c, err := cfg.Active(contextName)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, ErrNotLoggedIn
	}
	s.Name, s.Context, s.Project = name, c, c.ProjectName
	s.API = api.New(c.Endpoint, c.Token, UserAgent(program))
	s.API.ProjectID = c.ProjectID
	return s, nil
}

// Explain turns a revoked-token error into advice.
func Explain(err error) error {
	if api.IsUnauthorized(err) {
		return fmt.Errorf(i18n.T("%w. Войдите заново: exodus login", "%w. Log in again: exodus login"), err)
	}
	return err
}

// ── Servers by name ─────────────────────────────────────────────────────────

// ResolveServer finds a server by id, exact name, or id prefix (6+ chars).
func (s *Session) ResolveServer(ctx context.Context, ref string) (*api.Server, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, errors.New(i18n.T("укажите сервер: имя или id", "name a server: its name or id"))
	}
	all, err := s.API.Servers(ctx)
	if err != nil {
		return nil, Explain(err)
	}
	return pickServer(all, ref)
}

func pickServer(all []api.Server, ref string) (*api.Server, error) {
	var byName, byPrefix []api.Server
	for _, srv := range all {
		if srv.ID == ref {
			return &srv, nil
		}
		if srv.Name == ref {
			byName = append(byName, srv)
		}
		if len(ref) >= 6 && strings.HasPrefix(srv.ID, ref) {
			byPrefix = append(byPrefix, srv)
		}
	}
	for _, list := range [][]api.Server{byName, byPrefix} {
		switch len(list) {
		case 0:
			continue
		case 1:
			return &list[0], nil
		default:
			ids := make([]string, len(list))
			for i, srv := range list {
				ids[i] = srv.ID
			}
			sort.Strings(ids)
			return nil, fmt.Errorf(i18n.T("под именем %q несколько серверов, укажите id: %s", "several servers are named %q, give an id: %s"), ref, strings.Join(ids, ", "))
		}
	}
	return nil, fmt.Errorf(i18n.T("сервер %q не найден (список: exodus server ls)", "server %q not found (list: exodus server ls)"), ref)
}

// ── The CLI's SSH key ───────────────────────────────────────────────────────

func hostname() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "computer"
	}
	return strings.TrimSuffix(h, ".local")
}

// Hostname is this computer's name, as shown in the panel.
func Hostname() string { return hostname() }

// Key returns the CLI's SSH key, or nil if none was created yet.
func (s *Session) Key() (*sshx.Key, error) {
	k, ok, err := sshx.LoadKey(s.Dir)
	if err != nil || !ok {
		return nil, err
	}
	return k, nil
}

// EnsureProjectKey creates the CLI's key if needed and makes sure the
// project has it; returns its id in the project.
func (s *Session) EnsureProjectKey(ctx context.Context) (string, error) {
	key, _, err := sshx.EnsureKey(s.Dir, "exodus-cli@"+hostname())
	if err != nil {
		return "", err
	}
	fp := key.Fingerprint()
	find := func() (string, error) {
		keys, err := s.API.SSHKeys(ctx)
		if err != nil {
			return "", Explain(err)
		}
		for _, k := range keys {
			if k.Fingerprint == fp {
				return k.ID, nil
			}
		}
		return "", nil
	}
	id, err := find()
	if err != nil {
		return "", err
	}
	if id == "" {
		created, err := s.API.CreateSSHKey(ctx, "exodus-cli ("+hostname()+")", key.Authorized)
		switch {
		case err == nil:
			id = created.ID
		case api.HasCode(err, "ssh_key_exists"):
			if id, err = find(); err != nil {
				return "", err
			}
		default:
			return "", Explain(err)
		}
	}
	if s.Context != nil && s.Context.SSHKeyID != id {
		s.Context.SSHKeyID = id
		_ = s.Config.Save()
	}
	return id, nil
}

// ── Connecting ──────────────────────────────────────────────────────────────

// Target is where to SSH to; the server must be running with SSH forwarded.
func Target(srv *api.Server) (sshx.Target, error) {
	if srv.Status != "running" {
		return sshx.Target{}, fmt.Errorf(i18n.T("сервер %s в статусе %s, а подключиться можно к запущенному (exodus server start %s)", "server %s is %s, and only a running server can be connected to (exodus server start %s)"), srv.Name, srv.Status, srv.Name)
	}
	host, port, ok := srv.SSHAddress()
	if !ok {
		return sshx.Target{}, fmt.Errorf(i18n.T("у сервера %s ещё нет SSH-адреса", "server %s has no SSH address yet"), srv.Name)
	}
	return sshx.Target{ServerID: srv.ID, Name: srv.Name, Host: host, Port: port}, nil
}

// Dial opens an SSH connection to a running server with the CLI's key (and
// agent/default keys). If no key works, it adds the CLI key through the API
// once and retries.
func (s *Session) Dial(ctx context.Context, srv *api.Server) (*ssh.Client, error) {
	t, err := Target(srv)
	if err != nil {
		return nil, err
	}
	key, err := s.Key()
	if err != nil {
		return nil, err
	}
	c, err := s.dialRetry(ctx, t, key, srv)
	if err == nil || !errors.Is(err, sshx.ErrAuth) {
		return c, err
	}
	if aerr := s.Authorize(ctx, srv); aerr != nil {
		return nil, fmt.Errorf(i18n.T("%w; добавить ключ автоматически не вышло: %v", "%w; adding the key automatically failed: %v"), err, aerr)
	}
	if key, err = s.Key(); err != nil {
		return nil, err
	}
	return s.dialRetry(ctx, t, key, srv)
}

// freshWindow: a new VM's sshd comes up about a minute after the VM starts
// (first-boot cloud-init), so connections to recently created or started
// servers are retried for this long.
const freshWindow = 3 * time.Minute

// dialRetry retries while sshd is unreachable: a few seconds normally,
// up to freshWindow on a server created in the last few minutes.
func (s *Session) dialRetry(ctx context.Context, t sshx.Target, key *sshx.Key, srv *api.Server) (*ssh.Client, error) {
	deadline := time.Now().Add(6 * time.Second)
	if time.Since(srv.CreatedAt) < 5*time.Minute {
		deadline = time.Now().Add(freshWindow)
	}
	told := false
	for {
		c, err := sshx.Dial(ctx, s.Dir, t, key)
		var transient *sshx.TransientError
		if err == nil || !errors.As(err, &transient) || time.Now().After(deadline) {
			return c, err
		}
		if !told {
			s.progress(fmt.Sprintf(i18n.T("жду, пока на %s запустится SSH…", "waiting for SSH to start on %s…"), srv.Name))
			told = true
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// WaitSSH waits until the server's sshd answers, up to timeout.
func WaitSSH(ctx context.Context, srv *api.Server, timeout time.Duration) bool {
	t, err := Target(srv)
	if err != nil {
		return false
	}
	deadline := time.Now().Add(timeout)
	for {
		if sshx.Ready(ctx, t) {
			return true
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(3 * time.Second):
		}
	}
}

// Authorize puts the CLI's key into root's authorized_keys on a running
// server (through the guest agent, no SSH needed).
func (s *Session) Authorize(ctx context.Context, srv *api.Server) error {
	id, err := s.EnsureProjectKey(ctx)
	if err != nil {
		return err
	}
	return Explain(s.API.AuthorizeKey(ctx, srv.ID, id))
}

// ── Plans ───────────────────────────────────────────────────────────────────

// Tiers in display order with their names.
var Tiers = []struct{ ID, Name, AboutRu, AboutEn string }{
	{"lowcost", "Low Cost", "общие vCPU, порт до 1 Гбит/с", "shared vCPUs, port up to 1 Gbit/s"},
	{"turbo", "Turbo", "vCPU с повышенным приоритетом, порт до 10 Гбит/с", "vCPUs with raised priority, port up to 10 Gbit/s"},
	{"titan", "Titan", "выделенные физические ядра, порт до 10 Гбит/с", "dedicated physical cores, port up to 10 Gbit/s"},
}

// TierName is the display name of a tier id.
func TierName(id string) string {
	for _, t := range Tiers {
		if t.ID == id {
			return t.Name
		}
	}
	return id
}

// FindPlan looks a plan up by id (case-insensitive, «TB-2» works too).
func FindPlan(cat *api.Catalog, id string) (*api.CatalogPlan, error) {
	ids := make([]string, len(cat.Plans))
	for i := range cat.Plans {
		if strings.EqualFold(cat.Plans[i].ID, strings.TrimSpace(id)) {
			return &cat.Plans[i], nil
		}
		ids[i] = cat.Plans[i].ID
	}
	return nil, fmt.Errorf(i18n.T("тарифа %q нет; есть: %s (подробно: exodus catalog)", "no plan %q; available: %s (details: exodus catalog)"), id, strings.Join(ids, ", "))
}

// CPULabel is «4 vCPU» or, for dedicated cores, «2 ядра» / "2 cores".
func CPULabel(vcpu int64, dedicated bool) string {
	if !dedicated {
		return fmt.Sprintf("%d vCPU", vcpu)
	}
	return fmt.Sprintf("%d %s", vcpu, i18n.Plural(vcpu, "ядро", "ядра", "ядер", "core", "cores"))
}

// PortSpeed is «100 Мбит/с» or «10 Гбит/с».
func PortSpeed(mbps int64) string {
	if mbps >= 1000 && mbps%1000 == 0 {
		return fmt.Sprintf(i18n.T("%d Гбит/с", "%d Gbit/s"), mbps/1000)
	}
	return fmt.Sprintf(i18n.T("%d Мбит/с", "%d Mbit/s"), mbps)
}

// Traffic is bytes as «1.2 ТБ» or «340 ГБ».
func Traffic(bytes int64) string {
	if bytes >= 1e12 {
		return strings.TrimSuffix(strconv.FormatFloat(float64(bytes)/1e12, 'f', 1, 64), ".0") + i18n.T(" ТБ", " TB")
	}
	return fmt.Sprintf(i18n.T("%d ГБ", "%d GB"), (bytes+5e8)/1e9)
}
