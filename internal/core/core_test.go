package core

import (
	"strings"
	"testing"

	"github.com/exodushost/exodus/internal/api"
)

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

func TestParseSize(t *testing.T) {
	v, r, d, err := ParseSize("2/4/40")
	if err != nil || v != 2 || r != 4 || d != 40 {
		t.Fatalf("got %d %d %d %v", v, r, d, err)
	}
	for _, bad := range []string{"2/4", "a/b/c", "0/1/20", "2/4/40/1", ""} {
		if _, _, _, err := ParseSize(bad); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
}

func TestCheckSize(t *testing.T) {
	cat := &api.Catalog{VCPUOptions: []int64{1, 2, 4}, RAMGBOptions: []int64{1, 2, 4}, DiskGB: api.DiskRange{Min: 20, Max: 500, Step: 10}}
	if err := CheckSize(cat, 2, 4, 40); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][3]int64{{3, 4, 40}, {2, 3, 40}, {2, 4, 45}, {2, 4, 10}, {2, 4, 510}} {
		if err := CheckSize(cat, c[0], c[1], c[2]); err == nil {
			t.Errorf("%v should fail", c)
		}
	}
}
