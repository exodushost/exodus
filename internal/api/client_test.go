package api_test

import (
	"context"
	"testing"

	"github.com/exodushost/exodus/internal/api"
	"github.com/exodushost/exodus/internal/testapi"
)

func TestClient(t *testing.T) {
	fake := testapi.New(t)
	ctx := context.Background()

	bad := api.New(fake.Endpoint(), "exo_wrong", "test")
	if _, err := bad.Init(ctx); !api.IsUnauthorized(err) {
		t.Fatalf("want 401, got %v", err)
	}

	c := api.New(fake.Endpoint(), testapi.Token, "test")
	info, err := c.Init(ctx)
	if err != nil || info.ProjectID != testapi.ProjectID || c.ProjectID != testapi.ProjectID {
		t.Fatalf("%+v %v", info, err)
	}
	servers, err := c.Servers(ctx)
	if err != nil || len(servers) != 2 {
		t.Fatal(servers, err)
	}
	host, port, ok := servers[0].SSHAddress()
	if !ok || host != "203.0.113.10" || port != 22001 {
		t.Fatal(host, port, ok)
	}
	_, err = c.GetServer(ctx, "missing")
	if !api.IsNotFound(err) || err.Error() != "Не найдено" {
		t.Fatalf("want 404 with the API's message, got %v", err)
	}
	b, err := c.Billing(ctx)
	if err != nil || b.Balance != 100.5 {
		t.Fatal(b, err)
	}
}
