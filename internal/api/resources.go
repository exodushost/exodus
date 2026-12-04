package api

import (
	"context"
	"net/http"
	"time"
)

// ── Catalog and billing ─────────────────────────────────────────────────────

type CatalogRegion struct {
	ID        string `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Country   string `json:"country"`
	Available bool   `json:"available"`
}

type CatalogImage struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Family    string   `json:"family"`
	Version   string   `json:"version"`
	MinDiskGB int64    `json:"min_disk_gb"`
	Regions   []string `json:"regions"`
}

// CatalogPlan is a server plan. Tiers: lowcost (shared vCPU), turbo (shared
// vCPU with a higher CPU weight), titan (dedicated physical cores).
type CatalogPlan struct {
	ID        string `json:"id"`
	Tier      string `json:"tier"`
	Name      string `json:"name"`
	VCPU      int64  `json:"vcpu"`
	RAMGB     int64  `json:"ram_gb"`
	DiskGB    int64  `json:"disk_gb"`
	NetMbps   int64  `json:"net_mbps"`
	TrafficTB int64  `json:"traffic_tb"`
	Dedicated bool   `json:"dedicated"`
	// ₽ per month, billed hourly (1/720) while the server exists.
	PriceMonth int64 `json:"price_month"`
	// Regions where the plan can be created right now; empty = sold out.
	Regions []string `json:"regions"`
}

type Catalog struct {
	Regions []CatalogRegion `json:"regions"`
	Images  []CatalogImage  `json:"images"`
	Plans   []CatalogPlan   `json:"plans"`
}

func (c *Client) Catalog(ctx context.Context) (*Catalog, error) {
	var cat Catalog
	return &cat, c.do(ctx, http.MethodGet, "/catalog", nil, &cat)
}

// Pricing is ₽ per month per unit; billed hourly as month / 720. Servers are
// billed by plan; per-unit prices apply to extra volumes (and to servers
// created before plans).
type Pricing struct {
	VolumeGB float64 `json:"volume_gb"`
}

func (c *Client) Pricing(ctx context.Context) (*Pricing, error) {
	var p Pricing
	return &p, c.do(ctx, http.MethodGet, "/pricing", nil, &p)
}

type Billing struct {
	Balance   float64 `json:"balance"`
	Hourly    float64 `json:"hourly"`
	Monthly   float64 `json:"monthly"`
	Suspended bool    `json:"suspended"`
}

func (c *Client) Billing(ctx context.Context) (*Billing, error) {
	var b Billing
	return &b, c.do(ctx, http.MethodGet, c.project("/billing"), nil, &b)
}

// ── SSH keys ────────────────────────────────────────────────────────────────

type SSHKey struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	PublicKey   string    `json:"public_key"`
	Fingerprint string    `json:"fingerprint"`
	CreatedAt   time.Time `json:"created_at"`
}

func (c *Client) SSHKeys(ctx context.Context) ([]SSHKey, error) {
	var keys []SSHKey
	return keys, c.do(ctx, http.MethodGet, c.project("/ssh-keys"), nil, &keys)
}

func (c *Client) CreateSSHKey(ctx context.Context, name, publicKey string) (*SSHKey, error) {
	var k SSHKey
	body := map[string]string{"name": name, "public_key": publicKey}
	return &k, c.do(ctx, http.MethodPost, c.project("/ssh-keys"), body, &k)
}

func (c *Client) DeleteSSHKey(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, c.project("/ssh-keys/"+id), nil, nil)
}

// ── Servers ─────────────────────────────────────────────────────────────────

type Server struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Status     string  `json:"status"`
	ImageID    string  `json:"image_id"`
	ImageName  string  `json:"image_name"`
	RegionID   string  `json:"region_id"`
	RegionCode string  `json:"region_code"`
	RegionName string  `json:"region_name"`
	VCPU       int64   `json:"vcpu"`
	RAMMB      int64   `json:"ram_mb"`
	DiskGB     int64   `json:"disk_gb"`
	PlanID     *string `json:"plan_id"`
	PlanName   *string `json:"plan_name"`
	PlanTier   *string `json:"plan_tier"`
	Dedicated  bool    `json:"dedicated"`
	NetMbps    int64   `json:"net_mbps"`
	// Outbound traffic this month and the plan's quota; past the quota the
	// port is slowed to 100 Mbit/s (Throttled) until the 1st.
	TrafficQuotaTB   *int64    `json:"traffic_quota_tb"`
	TrafficUsedBytes int64     `json:"traffic_used_bytes"`
	Throttled        bool      `json:"throttled"`
	PrivateIP        string    `json:"private_ip"`
	PublicIP         *string   `json:"public_ip"`
	SSHPort          *int64    `json:"ssh_port"`
	SSHAvailable     bool      `json:"ssh_available"`
	VPCID            *string   `json:"vpc_id"`
	VPCName          *string   `json:"vpc_name"`
	VPCIP            *string   `json:"vpc_ip"`
	FirewallIDs      []string  `json:"firewall_ids"`
	LastError        *string   `json:"last_error"`
	NetworkBlocked   bool      `json:"network_blocked"`
	AdminSuspended   bool      `json:"admin_suspended"`
	CreatedAt        time.Time `json:"created_at"`
}

// Busy reports whether an operation on the server is still running.
func (s *Server) Busy() bool {
	switch s.Status {
	case "creating", "starting", "stopping", "rebooting", "resizing", "restoring", "deleting":
		return true
	}
	return false
}

// SSHAddress is host and port for `ssh -p port root@host`, if known.
func (s *Server) SSHAddress() (host string, port int64, ok bool) {
	if s.PublicIP == nil || s.SSHPort == nil || *s.PublicIP == "" || *s.SSHPort == 0 {
		return "", 0, false
	}
	return *s.PublicIP, *s.SSHPort, true
}

type CreateServerRequest struct {
	Name        string   `json:"name"`
	RegionID    string   `json:"region_id"`
	ImageID     string   `json:"image_id"`
	PlanID      string   `json:"plan_id"`
	SSHKeyIDs   []string `json:"ssh_key_ids"`
	FirewallIDs []string `json:"firewall_ids"`
	VPCID       *string  `json:"vpc_id"`
}

func (c *Client) Servers(ctx context.Context) ([]Server, error) {
	var all []Server
	return all, c.do(ctx, http.MethodGet, c.project("/servers"), nil, &all)
}

// CreateServer starts creating a server; the root password is only ever
// returned here.
func (c *Client) CreateServer(ctx context.Context, req CreateServerRequest) (*Server, string, error) {
	var out struct {
		Server       Server `json:"server"`
		RootPassword string `json:"root_password"`
	}
	if req.SSHKeyIDs == nil {
		req.SSHKeyIDs = []string{}
	}
	if req.FirewallIDs == nil {
		req.FirewallIDs = []string{}
	}
	if err := c.do(ctx, http.MethodPost, c.project("/servers"), req, &out); err != nil {
		return nil, "", err
	}
	return &out.Server, out.RootPassword, nil
}

// GetServer returns a 404 APIError once the server is deleted.
func (c *Client) GetServer(ctx context.Context, id string) (*Server, error) {
	var s Server
	return &s, c.do(ctx, http.MethodGet, c.project("/servers/"+id), nil, &s)
}

func (c *Client) DeleteServer(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, c.project("/servers/"+id), nil, nil)
}

// ServerAction is one of start, shutdown, stop, reboot.
func (c *Client) ServerAction(ctx context.Context, id, action string) error {
	return c.do(ctx, http.MethodPost, c.project("/servers/"+id+"/actions"), map[string]string{"action": action}, nil)
}

// ResizeServer moves the server to another plan of the same tier. A change of
// CPU or RAM (or any titan plan) needs the server stopped: the API answers
// 409 must_stop otherwise. The disk never shrinks.
func (c *Client) ResizeServer(ctx context.Context, id, planID string) error {
	body := map[string]string{"plan_id": planID}
	return c.do(ctx, http.MethodPost, c.project("/servers/"+id+"/resize"), body, nil)
}

func (c *Client) SetServerFirewalls(ctx context.Context, id string, firewallIDs []string) error {
	if firewallIDs == nil {
		firewallIDs = []string{}
	}
	body := map[string][]string{"firewall_ids": firewallIDs}
	return c.do(ctx, http.MethodPut, c.project("/servers/"+id+"/firewalls"), body, nil)
}

// SetServerVPC joins vpcID, or leaves the current VPC when vpcID is nil.
func (c *Client) SetServerVPC(ctx context.Context, id string, vpcID *string) error {
	body := map[string]*string{"vpc_id": vpcID}
	return c.do(ctx, http.MethodPut, c.project("/servers/"+id+"/vpc"), body, nil)
}

// SetRootPassword changes root's password on a running server.
func (c *Client) SetRootPassword(ctx context.Context, id, password string) error {
	return c.do(ctx, http.MethodPost, c.project("/servers/"+id+"/password"), map[string]string{"password": password}, nil)
}

// AuthorizeKey adds a project SSH key to root's authorized_keys on a running server.
func (c *Client) AuthorizeKey(ctx context.Context, id, sshKeyID string) error {
	return c.do(ctx, http.MethodPost, c.project("/servers/"+id+"/authorized-keys"), map[string]string{"ssh_key_id": sshKeyID}, nil)
}

type Action struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	Status     string     `json:"status"`
	Error      *string    `json:"error"`
	UserEmail  *string    `json:"user_email"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

func (c *Client) ServerHistory(ctx context.Context, id string) ([]Action, error) {
	var all []Action
	return all, c.do(ctx, http.MethodGet, c.project("/servers/"+id+"/actions"), nil, &all)
}

// ── Firewalls ───────────────────────────────────────────────────────────────

type Rule struct {
	Protocol    string  `json:"protocol"`
	Ports       *string `json:"ports"`
	Source      *string `json:"source"`
	Description string  `json:"description"`
}

type AttachedServer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Firewall struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Rules   []Rule           `json:"rules"`
	Servers []AttachedServer `json:"servers"`
}

type firewallRequest struct {
	Name  string `json:"name"`
	Rules []Rule `json:"rules"`
}

func (c *Client) Firewalls(ctx context.Context) ([]Firewall, error) {
	var all []Firewall
	return all, c.do(ctx, http.MethodGet, c.project("/firewalls"), nil, &all)
}

func (c *Client) CreateFirewall(ctx context.Context, name string, rules []Rule) (*Firewall, error) {
	var f Firewall
	if rules == nil {
		rules = []Rule{}
	}
	return &f, c.do(ctx, http.MethodPost, c.project("/firewalls"), firewallRequest{name, rules}, &f)
}

func (c *Client) UpdateFirewall(ctx context.Context, id, name string, rules []Rule) (*Firewall, error) {
	var f Firewall
	if rules == nil {
		rules = []Rule{}
	}
	return &f, c.do(ctx, http.MethodPut, c.project("/firewalls/"+id), firewallRequest{name, rules}, &f)
}

func (c *Client) DeleteFirewall(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, c.project("/firewalls/"+id), nil, nil)
}

// ── VPCs ────────────────────────────────────────────────────────────────────

type VPCMember struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Status string  `json:"status"`
	VPCIP  *string `json:"vpc_ip"`
}

type VPC struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	RegionID   string      `json:"region_id"`
	RegionCode string      `json:"region_code"`
	CIDR       string      `json:"cidr"`
	Status     string      `json:"status"` // creating, ready, deleting, error
	LastError  *string     `json:"last_error"`
	Servers    []VPCMember `json:"servers"`
}

func (c *Client) VPCs(ctx context.Context) ([]VPC, error) {
	var all []VPC
	return all, c.do(ctx, http.MethodGet, c.project("/vpcs"), nil, &all)
}

func (c *Client) CreateVPC(ctx context.Context, name, regionID string, cidr *string) (*VPC, error) {
	var v VPC
	body := map[string]*string{"name": &name, "region_id": &regionID, "cidr": cidr}
	return &v, c.do(ctx, http.MethodPost, c.project("/vpcs"), body, &v)
}

func (c *Client) DeleteVPC(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, c.project("/vpcs/"+id), nil, nil)
}

// ── Snapshots ───────────────────────────────────────────────────────────────

type Snapshot struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	ServerID   string    `json:"server_id"`
	ServerName string    `json:"server_name"`
	Status     string    `json:"status"`
	LastError  *string   `json:"last_error"`
	CreatedAt  time.Time `json:"created_at"`
}

func (c *Client) Snapshots(ctx context.Context) ([]Snapshot, error) {
	var all []Snapshot
	return all, c.do(ctx, http.MethodGet, c.project("/snapshots"), nil, &all)
}

func (c *Client) CreateSnapshot(ctx context.Context, serverID, name string) (*Snapshot, error) {
	var s Snapshot
	return &s, c.do(ctx, http.MethodPost, c.project("/servers/"+serverID+"/snapshots"), map[string]string{"name": name}, &s)
}

func (c *Client) DeleteSnapshot(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, c.project("/snapshots/"+id), nil, nil)
}

func (c *Client) RollbackSnapshot(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, c.project("/snapshots/"+id+"/rollback"), nil, nil)
}

// ── Volumes ─────────────────────────────────────────────────────────────────

type Volume struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	SizeGB     int64     `json:"size_gb"`
	RegionID   string    `json:"region_id"`
	RegionCode string    `json:"region_code"`
	ServerID   *string   `json:"server_id"`
	ServerName *string   `json:"server_name"`
	Status     string    `json:"status"`
	LastError  *string   `json:"last_error"`
	CreatedAt  time.Time `json:"created_at"`
}

type CreateVolumeRequest struct {
	Name     string  `json:"name"`
	SizeGB   int64   `json:"size_gb"`
	RegionID *string `json:"region_id"`
	ServerID *string `json:"server_id"`
}

func (c *Client) Volumes(ctx context.Context) ([]Volume, error) {
	var all []Volume
	return all, c.do(ctx, http.MethodGet, c.project("/volumes"), nil, &all)
}

func (c *Client) CreateVolume(ctx context.Context, req CreateVolumeRequest) (*Volume, error) {
	var v Volume
	return &v, c.do(ctx, http.MethodPost, c.project("/volumes"), req, &v)
}

func (c *Client) DeleteVolume(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, c.project("/volumes/"+id), nil, nil)
}

func (c *Client) AttachVolume(ctx context.Context, id, serverID string) error {
	return c.do(ctx, http.MethodPost, c.project("/volumes/"+id+"/attach"), map[string]string{"server_id": serverID}, nil)
}

func (c *Client) DetachVolume(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodPost, c.project("/volumes/"+id+"/detach"), nil, nil)
}

func (c *Client) ResizeVolume(ctx context.Context, id string, sizeGB int64) error {
	return c.do(ctx, http.MethodPost, c.project("/volumes/"+id+"/resize"), map[string]int64{"size_gb": sizeGB}, nil)
}

// ── Browser login (device flow) ─────────────────────────────────────────────

type LoginStart struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURL string `json:"verification_url"`
	Interval        int64  `json:"interval"`
	ExpiresIn       int64  `json:"expires_in"`
}

type LoginToken struct {
	Token       string `json:"token"`
	ProjectID   string `json:"project_id"`
	ProjectName string `json:"project_name"`
}

// StartLogin asks for a code to approve in the browser; no token needed.
func (c *Client) StartLogin(ctx context.Context, client, hostname string) (*LoginStart, error) {
	var s LoginStart
	return &s, c.do(ctx, http.MethodPost, "/cli/login", map[string]string{"client": client, "hostname": hostname}, &s)
}

// PollLogin returns the token once the login is approved. Until then it
// fails with an APIError coded authorization_pending; access_denied and
// expired_token are final.
func (c *Client) PollLogin(ctx context.Context, deviceCode string) (*LoginToken, error) {
	var t LoginToken
	return &t, c.do(ctx, http.MethodPost, "/cli/login/poll", map[string]string{"device_code": deviceCode}, &t)
}
