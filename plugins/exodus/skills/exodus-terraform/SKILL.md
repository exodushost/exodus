---
name: exodus-terraform
description: Describe exodus.host infrastructure as code with the Terraform provider exodus.host/exodushost/exodus — servers, SSH keys, firewalls, VPC networks; import existing servers; plan and apply changes. Use when the user wants Terraform or OpenTofu for exodus.host, or asks to keep their exodus servers in code («terraform для exodus», «опиши серверы кодом»).
---

# Terraform for exodus.host

- Provider: `exodus.host/exodushost/exodus` (served by exodus.host itself, not registry.terraform.io; works with Terraform and OpenTofu, also from Russia). Source and docs: https://github.com/exodushost/terraform-provider-exodus (docs in `docs/`, examples in `examples/`).
- Auth: a project API token in `EXODUS_TOKEN`. The user creates it in the panel under "API tokens" («API-токены» in Russian). `exodus login` also stores one, but in the CLI config, not in the environment. Never write the token into `.tf` files or commit it.

```hcl
terraform {
  required_providers {
    exodus = { source = "exodus.host/exodushost/exodus" }
  }
}

provider "exodus" {} # EXODUS_TOKEN from the environment

resource "exodus_ssh_key" "me" {
  name       = "laptop"
  public_key = file("~/.ssh/id_ed25519.pub")
}

resource "exodus_firewall" "web" {
  name = "web"
  rules = [
    { protocol = "tcp", ports = "22" },
    { protocol = "icmp" },
  ]
}

resource "exodus_vpc" "backend" {
  name   = "backend"
  region = "ams"
}

resource "exodus_server" "web" {
  name         = "web"
  region       = "ams"
  image        = "ubuntu-24.04"
  plan         = "lc-1"
  ssh_key_ids  = [exodus_ssh_key.me.id]
  firewall_ids = [exodus_firewall.web.id]
  vpc_id       = exodus_vpc.backend.id
}

output "ssh" {
  value = "ssh -p ${exodus_server.web.ssh_port} root@${exodus_server.web.public_ip}"
}
```

## Behaviour to know

- **Changes that recreate the server** (and destroy its data): `name`, `region`, `image`, `ssh_key_ids`. Point this out in the plan before `apply`.
- **Changes applied in place:**
  - `plan` within the same tier (e.g. `lc-1` → `lc-3`): if CPU or RAM change, the server is shut down, moved and started again;
  - `plan` to another tier or to a smaller disk recreates the server;
  - `firewall_ids` and `vpc_id` change without recreating.
- `root_password` is known only at creation. It is sensitive.
- Plans and regions follow `exodus catalog`; `vcpu`, `ram_gb` and `disk_gb` are read-only and come from the plan.
- **Import existing servers:** `terraform import exodus_server.web <server-id>`. Get the id from `exodus server ls`. Same for keys, firewalls and VPCs.
- **Money:** every `apply` that adds servers costs money hourly. Show the plan and get the user's yes before `apply`, and before `destroy`.
- **Provider not found:** the source must be the full `exodus.host/exodushost/exodus`; the short `exodushost/exodus` points at registry.terraform.io, where the provider is not published.
