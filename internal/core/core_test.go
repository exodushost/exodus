package core

import (
	"context"
	"strings"
	"testing"

	"github.com/exodushost/exodus/internal/api"
	"github.com/exodushost/exodus/internal/i18n"
	"github.com/exodushost/exodus/internal/testapi"
)

// The assertions below quote the Russian texts.
func init() { i18n.Use("ru") }

func TestPickServer(t *testing.T) {
	all := []api.Server{
		{ID: "aaaaaaaa-1111", Name: "web"},
		{ID: "bbbbbbbb-2222", Name: "db"},
		{ID: "cccccccc-3333", Name: "db"},
	}
	if s, err := pickServer(all, "web"); err != nil || s.ID != "aaaaaaaa-1111" {
		t.Fatalf("by name: %v %v", s, err)
	}
	if s, err := pickServer(all, "cccccccc-3333"); err != nil || s.Name != "db" {
		t.Fatalf("by id: %v %v", s, err)
	}
	if s, err := pickServer(all, "bbbbbb"); err != nil || s.ID != "bbbbbbbb-2222" {
		t.Fatalf("by prefix: %v %v", s, err)
	}
	if _, err := pickServer(all, "db"); err == nil || !strings.Contains(err.Error(), "bbbbbbbb-2222") {
		t.Fatalf("ambiguous name should list ids, got %v", err)
	}
	if _, err := pickServer(all, "nope"); err == nil {
		t.Fatal("unknown server must fail")
	}
	if _, err := pickServer(all, "aaa"); err == nil {
		t.Fatal("prefixes shorter than 6 must not match")
	}
}

func TestFindPlan(t *testing.T) {
	cat := &api.Catalog{Plans: []api.CatalogPlan{{ID: "lc-1"}, {ID: "tb-2"}}}
	if p, err := FindPlan(cat, "TB-2"); err != nil || p.ID != "tb-2" {
		t.Fatalf("got %v %v", p, err)
	}
	if _, err := FindPlan(cat, "2/4/40"); err == nil || !strings.Contains(err.Error(), "lc-1, tb-2") {
		t.Fatalf("unknown plan should list ids, got %v", err)
	}
}

func TestPickRegionNeedsPlan(t *testing.T) {
	cat := &api.Catalog{Regions: []api.CatalogRegion{{ID: "ams", Available: true}}}
	image := &api.CatalogImage{ID: "debian-13", Regions: []string{"ams"}}
	if r, err := pickRegion(cat, image, &api.CatalogPlan{ID: "lc-1", Regions: []string{"ams"}}, ""); err != nil || r != "ams" {
		t.Fatalf("got %q %v", r, err)
	}
	if _, err := pickRegion(cat, image, &api.CatalogPlan{ID: "tt-5"}, ""); err == nil || !strings.Contains(err.Error(), "распродан") {
		t.Fatalf("sold-out plan must fail, got %v", err)
	}
}

func TestLabels(t *testing.T) {
	for in, want := range map[[2]int64]string{{4, 0}: "4 vCPU", {1, 1}: "1 ядро", {2, 1}: "2 ядра", {6, 1}: "6 ядер", {12, 1}: "12 ядер"} {
		if got := CPULabel(in[0], in[1] == 1); got != want {
			t.Errorf("CPULabel%v = %q, want %q", in, got, want)
		}
	}
	if PortSpeed(500) != "500 Мбит/с" || PortSpeed(10000) != "10 Гбит/с" {
		t.Error("PortSpeed")
	}
	if Traffic(1_200_000_000_000) != "1.2 ТБ" || Traffic(340_000_000_000) != "340 ГБ" || Traffic(2e12) != "2 ТБ" {
		t.Errorf("Traffic: %s %s %s", Traffic(1_200_000_000_000), Traffic(340_000_000_000), Traffic(2e12))
	}

	i18n.Use("en")
	defer i18n.Use("ru")
	if CPULabel(1, true) != "1 core" || CPULabel(12, true) != "12 cores" || PortSpeed(10000) != "10 Gbit/s" || Traffic(2e12) != "2 TB" {
		t.Errorf("English labels: %s, %s, %s, %s", CPULabel(1, true), CPULabel(12, true), PortSpeed(10000), Traffic(2e12))
	}
	if !strings.Contains(ErrNotLoggedIn.Error(), "not logged in") {
		t.Errorf("a package-level error must follow the language, got %v", ErrNotLoggedIn)
	}
}

func TestResizeStopsAndStartsWhenNeeded(t *testing.T) {
	fake := testapi.New(t)
	t.Setenv("EXODUS_CONFIG_DIR", t.TempDir())
	t.Setenv("EXODUS_TOKEN", testapi.Token)
	t.Setenv("EXODUS_ENDPOINT", fake.Endpoint())
	ctx := context.Background()
	s, err := Open(ctx, "", "test")
	if err != nil {
		t.Fatal(err)
	}
	web, err := s.ResolveServer(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resize(ctx, web, "tb-1", nil); err == nil || !strings.Contains(err.Error(), "линейки") {
		t.Fatalf("other tier must fail, got %v", err)
	}
	var steps []string
	out, err := s.Resize(ctx, web, "lc-2", func(st string) { steps = append(steps, st) })
	if err != nil {
		t.Fatal(err)
	}
	if deref(out.PlanID) != "lc-2" || out.Status != "running" {
		t.Fatalf("got plan %q status %s", deref(out.PlanID), out.Status)
	}
	if strings.Join(steps, ",") != "меняю тариф,выключаю сервер,меняю тариф,включаю сервер" {
		t.Fatalf("steps: %v", steps)
	}
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
