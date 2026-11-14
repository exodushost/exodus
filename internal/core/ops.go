package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/exodushost/exodus/internal/api"
	"github.com/exodushost/exodus/internal/config"
)

// DefaultImage is used when no image is given.
const DefaultImage = "ubuntu-24.04"

// CreateOptions describe a new server. Names or ids are accepted for keys,
// firewalls and the VPC.
type CreateOptions struct {
	Name      string
	Region    string // region id or code; empty = first available for the image
	Image     string // empty = DefaultImage
	VCPU      int64
	RAMGB     int64
	DiskGB    int64
	SSHKeys   []string
	Firewalls []string
	VPC       string
	// NoCLIKey skips adding the CLI's own key (it is added by default so
	// `exodus ssh` works right away).
	NoCLIKey bool
	Wait     bool
}

// CreateServer validates against the catalog, creates the server and, with
// Wait, waits until it runs. The root password is returned once.
func (s *Session) CreateServer(ctx context.Context, o CreateOptions) (*api.Server, string, error) {
	if strings.TrimSpace(o.Name) == "" {
		return nil, "", errors.New("укажите имя сервера")
	}
	cat, err := s.API.Catalog(ctx)
	if err != nil {
		return nil, "", Explain(err)
	}
	if o.Image == "" {
		o.Image = DefaultImage
	}
	var image *api.CatalogImage
	for i := range cat.Images {
		if cat.Images[i].ID == o.Image {
			image = &cat.Images[i]
		}
	}
	if image == nil {
		ids := make([]string, len(cat.Images))
		for i, im := range cat.Images {
			ids[i] = im.ID
		}
		return nil, "", fmt.Errorf("образа %q нет; есть: %s", o.Image, strings.Join(ids, ", "))
	}
	region, err := pickRegion(cat, image, o.Region)
	if err != nil {
		return nil, "", err
	}
	if o.DiskGB < image.MinDiskGB {
		return nil, "", fmt.Errorf("образу %s нужен диск от %d ГБ", image.ID, image.MinDiskGB)
	}
	if err := CheckSize(cat, o.VCPU, o.RAMGB, o.DiskGB); err != nil {
		return nil, "", err
	}

	req := api.CreateServerRequest{
		Name: o.Name, RegionID: region, ImageID: image.ID,
		VCPU: o.VCPU, RAMGB: o.RAMGB, DiskGB: o.DiskGB,
	}
	if !o.NoCLIKey {
		id, err := s.EnsureProjectKey(ctx)
		if err != nil {
			return nil, "", err
		}
		req.SSHKeyIDs = append(req.SSHKeyIDs, id)
	}
	if len(o.SSHKeys) > 0 {
		ids, err := s.resolveKeys(ctx, o.SSHKeys)
		if err != nil {
			return nil, "", err
		}
		for _, id := range ids {
			if !containsStr(req.SSHKeyIDs, id) {
				req.SSHKeyIDs = append(req.SSHKeyIDs, id)
			}
		}
	}
	if len(o.Firewalls) > 0 {
		if req.FirewallIDs, err = s.ResolveFirewalls(ctx, o.Firewalls); err != nil {
			return nil, "", err
		}
	}
	if o.VPC != "" {
		v, err := s.ResolveVPC(ctx, o.VPC)
		if err != nil {
			return nil, "", err
		}
		req.VPCID = &v.ID
	}
	srv, password, err := s.API.CreateServer(ctx, req)
	if err != nil {
		return nil, "", Explain(err)
	}
	if o.Wait {
		ready, err := s.API.WaitServer(ctx, srv.ID, "running")
		if ready != nil {
			srv = ready
		}
		if err != nil {
			return srv, password, err
		}
	}
	return srv, password, nil
}

func pickRegion(cat *api.Catalog, image *api.CatalogImage, want string) (string, error) {
	offered := func(id string) bool { return containsStr(image.Regions, id) }
	if want != "" {
		for _, r := range cat.Regions {
			if strings.EqualFold(r.ID, want) || strings.EqualFold(r.Code, want) {
				if !r.Available || !offered(r.ID) {
					return "", fmt.Errorf("в регионе %s (%s) сейчас нельзя создать сервер с %s", r.ID, r.Name, image.ID)
				}
				return r.ID, nil
			}
		}
		return "", fmt.Errorf("региона %q нет (список: exodus catalog)", want)
	}
	for _, r := range cat.Regions {
		if r.Available && offered(r.ID) {
			return r.ID, nil
		}
	}
	return "", errors.New("сейчас нет региона, где можно создать сервер")
}

// Resize changes the size. CPU/RAM need the server stopped: a running server
// is shut down, resized and started again. The disk can only grow.
func (s *Session) Resize(ctx context.Context, srv *api.Server, vcpu, ramGB, diskGB int64, progress func(string)) (*api.Server, error) {
	if progress == nil {
		progress = func(string) {}
	}
	cat, err := s.API.Catalog(ctx)
	if err != nil {
		return nil, Explain(err)
	}
	if err := CheckSize(cat, vcpu, ramGB, diskGB); err != nil {
		return nil, err
	}
	if diskGB < srv.DiskGB {
		return nil, fmt.Errorf("диск нельзя уменьшить: сейчас %d ГБ", srv.DiskGB)
	}
	computeChanges := vcpu != srv.VCPU || ramGB*1024 != srv.RAMMB
	if !computeChanges && diskGB == srv.DiskGB {
		return srv, nil
	}
	restart := computeChanges && srv.Status == "running"
	if restart {
		progress("выключаю сервер")
		if err := s.API.ServerAction(ctx, srv.ID, "shutdown"); err != nil {
			return nil, Explain(err)
		}
		if _, err := s.API.WaitServer(ctx, srv.ID, "stopped"); err != nil {
			return nil, err
		}
	}
	progress("меняю размер")
	if err := s.API.ResizeServer(ctx, srv.ID, vcpu, ramGB, diskGB); err != nil {
		return nil, Explain(err)
	}
	out, err := s.API.WaitServer(ctx, srv.ID, "")
	if err != nil {
		return out, err
	}
	if restart {
		progress("включаю сервер")
		if err := s.API.ServerAction(ctx, srv.ID, "start"); err != nil {
			return nil, Explain(err)
		}
		return s.API.WaitServer(ctx, srv.ID, "running")
	}
	return out, nil
}

// Power runs start, shutdown, stop or reboot and waits for it to settle.
func (s *Session) Power(ctx context.Context, srv *api.Server, action string, wait bool) (*api.Server, error) {
	want := map[string]string{"start": "running", "reboot": "running", "shutdown": "stopped", "stop": "stopped"}[action]
	if want == "" {
		return nil, fmt.Errorf("действие %q: можно start, shutdown, stop, reboot", action)
	}
	if err := s.API.ServerAction(ctx, srv.ID, action); err != nil {
		return nil, Explain(err)
	}
	if !wait {
		return s.API.GetServer(ctx, srv.ID)
	}
	return s.API.WaitServer(ctx, srv.ID, want)
}

// ── Names → ids ─────────────────────────────────────────────────────────────

func (s *Session) resolveKeys(ctx context.Context, refs []string) ([]string, error) {
	keys, err := s.API.SSHKeys(ctx)
	if err != nil {
		return nil, Explain(err)
	}
	var ids []string
	for _, ref := range refs {
		found := ""
		for _, k := range keys {
			if k.ID == ref || k.Name == ref || k.Fingerprint == ref {
				found = k.ID
			}
		}
		if found == "" {
			return nil, fmt.Errorf("SSH-ключ %q не найден (список: exodus ssh-key ls)", ref)
		}
		ids = append(ids, found)
	}
	return ids, nil
}

// ResolveFirewalls maps firewall names or ids to ids.
func (s *Session) ResolveFirewalls(ctx context.Context, refs []string) ([]string, error) {
	all, err := s.API.Firewalls(ctx)
	if err != nil {
		return nil, Explain(err)
	}
	ids := []string{}
	for _, ref := range refs {
		f, err := pickFirewall(all, ref)
		if err != nil {
			return nil, err
		}
		ids = append(ids, f.ID)
	}
	return ids, nil
}

// ResolveFirewall finds one firewall by name or id.
func (s *Session) ResolveFirewall(ctx context.Context, ref string) (*api.Firewall, error) {
	all, err := s.API.Firewalls(ctx)
	if err != nil {
		return nil, Explain(err)
	}
	return pickFirewall(all, ref)
}

func pickFirewall(all []api.Firewall, ref string) (*api.Firewall, error) {
	var match []api.Firewall
	for _, f := range all {
		if f.ID == ref {
			return &f, nil
		}
		if f.Name == ref {
			match = append(match, f)
		}
	}
	switch len(match) {
	case 1:
		return &match[0], nil
	case 0:
		return nil, fmt.Errorf("firewall %q не найден (список: exodus firewall ls)", ref)
	}
	return nil, fmt.Errorf("firewall с именем %q не один, укажите id", ref)
}

// ResolveVPC finds a VPC by name or id.
func (s *Session) ResolveVPC(ctx context.Context, ref string) (*api.VPC, error) {
	all, err := s.API.VPCs(ctx)
	if err != nil {
		return nil, Explain(err)
	}
	var match []api.VPC
	for _, v := range all {
		if v.ID == ref {
			return &v, nil
		}
		if v.Name == ref {
			match = append(match, v)
		}
	}
	switch len(match) {
	case 1:
		return &match[0], nil
	case 0:
		return nil, fmt.Errorf("сеть VPC %q не найдена (список: exodus vpc ls)", ref)
	}
	return nil, fmt.Errorf("сетей с именем %q несколько, укажите id", ref)
}

// ResolveSnapshot finds a snapshot by name or id.
func (s *Session) ResolveSnapshot(ctx context.Context, ref string) (*api.Snapshot, error) {
	all, err := s.API.Snapshots(ctx)
	if err != nil {
		return nil, Explain(err)
	}
	var match []api.Snapshot
	for _, v := range all {
		if v.ID == ref {
			return &v, nil
		}
		if v.Name == ref {
			match = append(match, v)
		}
	}
	switch len(match) {
	case 1:
		return &match[0], nil
	case 0:
		return nil, fmt.Errorf("снапшот %q не найден (список: exodus snapshot ls)", ref)
	}
	return nil, fmt.Errorf("снапшотов с именем %q несколько, укажите id", ref)
}

// ResolveVolume finds a volume by name or id.
func (s *Session) ResolveVolume(ctx context.Context, ref string) (*api.Volume, error) {
	all, err := s.API.Volumes(ctx)
	if err != nil {
		return nil, Explain(err)
	}
	var match []api.Volume
	for _, v := range all {
		if v.ID == ref {
			return &v, nil
		}
		if v.Name == ref {
			match = append(match, v)
		}
	}
	switch len(match) {
	case 1:
		return &match[0], nil
	case 0:
		return nil, fmt.Errorf("диск %q не найден (список: exodus volume ls)", ref)
	}
	return nil, fmt.Errorf("дисков с именем %q несколько, укажите id", ref)
}

func containsStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// ── Login ───────────────────────────────────────────────────────────────────

// StartLogin begins a browser login against endpoint ("" = production).
func StartLogin(ctx context.Context, endpoint, program string) (*api.Client, *api.LoginStart, error) {
	c := api.New(endpoint, "", UserAgent(program))
	start, err := c.StartLogin(ctx, program+" "+Version, hostname())
	if err != nil {
		return nil, nil, err
	}
	return c, start, nil
}

// PollLogin waits until the login is approved, denied or expired.
func PollLogin(ctx context.Context, c *api.Client, start *api.LoginStart) (*api.LoginToken, error) {
	interval := time.Duration(start.Interval) * time.Second
	if interval < time.Second {
		interval = 2 * time.Second
	}
	deadline := time.Now().Add(time.Duration(start.ExpiresIn) * time.Second)
	for time.Now().Before(deadline) {
		tok, err := c.PollLogin(ctx, start.DeviceCode)
		switch {
		case err == nil:
			return tok, nil
		case api.HasCode(err, "authorization_pending"):
		default:
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
	}
	return nil, errors.New("код входа истёк, запустите вход ещё раз")
}

// SaveLogin checks a token, stores it as the current login and registers the
// CLI's SSH key in the project. Returns the session and the context name.
func SaveLogin(ctx context.Context, endpoint, token, program string) (*Session, string, error) {
	if endpoint == api.DefaultEndpoint {
		endpoint = ""
	}
	c := api.New(endpoint, token, UserAgent(program))
	info, err := c.Init(ctx)
	if err != nil {
		return nil, "", err
	}
	cfg, err := config.Load()
	if err != nil {
		return nil, "", err
	}
	dir, err := config.Dir()
	if err != nil {
		return nil, "", err
	}
	entry := &config.Context{Endpoint: endpoint, Token: token, ProjectID: info.ProjectID, ProjectName: info.ProjectName}
	name := cfg.Put(entry)
	if err := cfg.Save(); err != nil {
		return nil, "", err
	}
	s := &Session{API: c, Dir: dir, Config: cfg, Name: name, Context: entry, Project: info.ProjectName}
	if _, err := s.EnsureProjectKey(ctx); err != nil {
		return s, name, fmt.Errorf("вход сохранён, но SSH-ключ CLI не добавлен в проект: %w", err)
	}
	return s, name, nil
}
