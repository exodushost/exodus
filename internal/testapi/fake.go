// Package testapi is a fake exodus.host API for tests.
package testapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const (
	Token     = "exo_test"
	ProjectID = "11111111-1111-1111-1111-111111111111"
)

// Plans in the fake catalog: two Low Cost, one Turbo.
var Plans = []map[string]any{
	plan("lc-1", "lowcost", "LC-1", 1, 1, 15, 100, 1, 249),
	plan("lc-2", "lowcost", "LC-2", 1, 2, 25, 500, 2, 449),
	plan("tb-1", "turbo", "TB-1", 2, 4, 50, 1000, 5, 1290),
}

func plan(id, tier, name string, vcpu, ram, disk, mbps, tb, price int) map[string]any {
	return map[string]any{
		"id": id, "tier": tier, "name": name, "vcpu": vcpu, "ram_gb": ram, "disk_gb": disk,
		"net_mbps": mbps, "traffic_tb": tb, "dedicated": false, "price_month": price, "regions": []string{"ams"},
	}
}

// Fake serves a project with a couple of servers.
type Fake struct {
	*httptest.Server
	mu       sync.Mutex
	Servers  []map[string]any
	Keys     []map[string]any
	Requests []string
}

func New(t *testing.T) *Fake {
	f := &Fake{
		Servers: []map[string]any{
			server("aaaaaaaa-0000-0000-0000-000000000001", "web", "running"),
			server("bbbbbbbb-0000-0000-0000-000000000002", "db", "stopped"),
		},
		Keys: []map[string]any{},
	}
	f.Server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.Close)
	return f
}

// Endpoint is the API base URL.
func (f *Fake) Endpoint() string { return f.URL + "/api/v1" }

func server(id, name, status string) map[string]any {
	return map[string]any{
		"id": id, "name": name, "status": status, "image_id": "ubuntu-24.04", "image_name": "Ubuntu 24.04 LTS",
		"region_id": "ams", "region_code": "AMS-1", "region_name": "Амстердам",
		"vcpu": 1, "ram_mb": 1024, "disk_gb": 15, "plan_id": "lc-1", "plan_name": "LC-1", "plan_tier": "lowcost",
		"dedicated": false, "net_mbps": 100, "traffic_quota_tb": 1, "traffic_used_bytes": 0, "throttled": false,
		"private_ip": "10.10.10.5",
		"public_ip":  "203.0.113.10", "ssh_port": 22001, "ssh_available": true,
		"firewall_ids": []string{}, "created_at": "2026-11-14T10:00:00Z",
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *Fake) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Requests = append(f.Requests, r.Method+" "+r.URL.Path)
	if r.Header.Get("Authorization") != "Bearer "+Token {
		writeJSON(w, 401, map[string]any{"error": map[string]string{"code": "invalid_token", "message": "Неверный токен"}})
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/api/v1")
	proj := "/projects/" + ProjectID
	switch {
	case p == "/token":
		writeJSON(w, 200, map[string]string{"id": "t1", "name": "test", "project_id": ProjectID, "project_name": "Тест"})
	case p == proj+"/servers" && r.Method == "GET":
		writeJSON(w, 200, f.Servers)
	case strings.HasPrefix(p, proj+"/servers/") && r.Method == "GET":
		id := strings.TrimPrefix(p, proj+"/servers/")
		for _, s := range f.Servers {
			if s["id"] == id {
				writeJSON(w, 200, s)
				return
			}
		}
		writeJSON(w, 404, map[string]any{"error": map[string]string{"code": "not_found", "message": "Не найдено"}})
	case p == "/catalog":
		writeJSON(w, 200, map[string]any{
			"regions": []map[string]any{{"id": "ams", "code": "AMS-1", "name": "Амстердам", "country": "NL", "available": true}},
			"images":  []map[string]any{{"id": "ubuntu-24.04", "name": "Ubuntu 24.04 LTS", "family": "ubuntu", "version": "24.04", "min_disk_gb": 10, "regions": []string{"ams"}}},
			"plans":   Plans,
		})
	case strings.HasSuffix(p, "/actions") && r.Method == "POST":
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		s := f.find(strings.TrimSuffix(strings.TrimPrefix(p, proj+"/servers/"), "/actions"))
		if s == nil {
			writeJSON(w, 404, map[string]any{"error": map[string]string{"code": "not_found", "message": "Не найдено"}})
			return
		}
		s["status"] = map[string]string{"start": "running", "reboot": "running", "shutdown": "stopped", "stop": "stopped"}[body["action"]]
		writeJSON(w, 202, s)
	case strings.HasSuffix(p, "/resize") && r.Method == "POST":
		// like the API: CPU/RAM changes need a stopped server
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		s := f.find(strings.TrimSuffix(strings.TrimPrefix(p, proj+"/servers/"), "/resize"))
		var pl map[string]any
		for _, x := range Plans {
			if x["id"] == body["plan_id"] {
				pl = x
			}
		}
		if s == nil || pl == nil {
			writeJSON(w, 400, map[string]any{"error": map[string]string{"code": "invalid_plan", "message": "Нет тарифа"}})
			return
		}
		if s["status"] == "running" && (pl["vcpu"] != s["vcpu"] || pl["ram_gb"].(int)*1024 != s["ram_mb"]) {
			writeJSON(w, 409, map[string]any{"error": map[string]string{"code": "must_stop", "message": "Чтобы сменить тариф, выключите сервер"}})
			return
		}
		s["plan_id"], s["plan_name"], s["vcpu"], s["ram_mb"], s["disk_gb"] = pl["id"], pl["name"], pl["vcpu"], pl["ram_gb"].(int)*1024, pl["disk_gb"]
		writeJSON(w, 202, s)
	case p == proj+"/billing":
		writeJSON(w, 200, map[string]any{"balance": 100.5, "hourly": 0.5, "monthly": 360, "suspended": false, "payments_mode": "yookassa"})
	case p == proj+"/ssh-keys" && r.Method == "GET":
		writeJSON(w, 200, f.Keys)
	case p == proj+"/ssh-keys" && r.Method == "POST":
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		k := map[string]any{"id": "key-1", "name": body["name"], "public_key": body["public_key"], "fingerprint": "SHA256:x", "created_at": "2026-11-14T10:00:00Z"}
		f.Keys = append(f.Keys, k)
		writeJSON(w, 201, k)
	default:
		writeJSON(w, 404, map[string]any{"error": map[string]string{"code": "not_found", "message": "нет такого пути " + p}})
	}
}

func (f *Fake) find(id string) map[string]any {
	for _, s := range f.Servers {
		if s["id"] == id {
			return s
		}
	}
	return nil
}
