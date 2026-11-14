package cmd

import "testing"

func TestParseRule(t *testing.T) {
	r, err := ParseRule("tcp 5432 from 10.0.0.0/8")
	if err != nil || r.Protocol != "tcp" || *r.Ports != "5432" || *r.Source != "10.0.0.0/8" {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err := ParseRule("ICMP"); err != nil || r.Protocol != "icmp" || r.Ports != nil {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err := ParseRule("any from 1.2.3.4"); err != nil || r.Ports != nil || *r.Source != "1.2.3.4" {
		t.Fatalf("%+v %v", r, err)
	}
	for _, bad := range []string{"", "http 80", "tcp 80 to 1.2.3.4", "tcp 80 from"} {
		if _, err := ParseRule(bad); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
}

func TestSplitRemote(t *testing.T) {
	if s, p, ok := splitRemote("web:/opt/app"); !ok || s != "web" || p != "/opt/app" {
		t.Fatal(s, p, ok)
	}
	for _, local := range []string{"./a:b", "/tmp/x", "file.txt"} {
		if _, _, ok := splitRemote(local); ok {
			t.Errorf("%q is local", local)
		}
	}
}
