package config

import "testing"

func TestSlug(t *testing.T) {
	cases := map[string]string{"Мой проект": "мой-проект", "Prod / EU": "prod-eu", "  ": "project", "a--b": "a-b"}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPutSaveLoad(t *testing.T) {
	t.Setenv("EXODUS_CONFIG_DIR", t.TempDir())
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	a := c.Put(&Context{Token: "exo_a", ProjectID: "p1", ProjectName: "Main"})
	b := c.Put(&Context{Token: "exo_b", ProjectID: "p2", ProjectName: "Main"})
	if a != "main" || b != "main-2" || c.Current != "main-2" {
		t.Fatalf("names %q %q current %q", a, b, c.Current)
	}
	c.Contexts["main"].SSHKeyID = "k1"
	// Logging in to the same project again replaces the token, keeps the key id.
	if again := c.Put(&Context{Token: "exo_a2", ProjectID: "p1", ProjectName: "Main"}); again != "main" {
		t.Fatalf("relogin got %q", again)
	}
	if c.Contexts["main"].Token != "exo_a2" || c.Contexts["main"].SSHKeyID != "k1" {
		t.Fatalf("relogin lost data: %+v", c.Contexts["main"])
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	d, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if name, ctx, err := d.Active(""); err != nil || name != "main" || ctx.Token != "exo_a2" {
		t.Fatalf("active %q %+v %v", name, ctx, err)
	}
	if _, _, err := d.Active("nope"); err == nil {
		t.Fatal("unknown context must fail")
	}
}
