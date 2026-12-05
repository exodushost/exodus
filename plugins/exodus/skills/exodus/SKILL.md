---
name: exodus
description: Manage exodus.host VPS servers with the `exodus` CLI or the exodus MCP tools — create servers, connect over SSH, run commands, copy files, resize, power, snapshots, firewalls, private networks (VPC), balance. Use when the user mentions exodus or exodus.host, wants a server/VPS there, or asks to connect to, inspect or change one of their exodus servers («создай сервер», «подключись к серверу», «что на сервере», «сервер на exodus»).
---

# exodus.host servers

exodus.host is a VPS hosting with hourly billing in rubles. Everything happens inside **one project**: the one the user approved when logging in. The user reads Russian; the CLI prints Russian.

## Pick the interface

- **MCP tools available** (`list_servers`, `run_command`, …, server name `exodus`): use them. They need no shell.
- **Otherwise use the CLI** through the shell. Check it with `exodus version`. If it is missing, ask the user before installing it:
  - macOS/Linux: `brew install exodushost/tap/exodus` or `curl -fsSL https://exodus.host/install.sh | sh`.
  - Windows: download a release from https://github.com/exodushost/exodus/releases.
- Add `-o json` to CLI commands whenever you parse their output.
- The CLI prints English or Russian, following the system locale. `EXODUS_LANG=en` (or `ru`) forces one. The MCP tools always answer in English.

## Log in

1. Check the login: `exodus whoami` (MCP: `whoami`).
2. If not logged in, the user has to approve access in the browser. You cannot do that for them.
   - **CLI:** run `exodus login --no-browser`. It prints a link and a code, then waits up to 10 minutes. Give it a long timeout or run it in the background. Show the user the link and code and ask them to click "Allow access" («Разрешить доступ» in the Russian panel).
   - **MCP:** call `login`, show `verification_url` and `user_code`, then call `login_status` until it returns `done`.
3. Headless alternative: the user creates a token in the panel ("API tokens", «API-токены» in Russian) and you run `exodus login --token -`, feeding the token on stdin. Never echo the token.

## Rules

- **Money.** Creating or growing a server or volume costs money every hour.
  - Before creating, tell the user the plan and its monthly price from `exodus catalog` (MCP: `catalog`), and get a yes.
  - Start small: `lc-1` (1 vCPU, 1 GB RAM, 15 GB disk) is enough for bots and small services.
  - Plans come in tiers: Low Cost (`lc-*`, shared vCPU), Turbo (`tb-*`, higher CPU priority, faster port), Titan (`tt-*`, dedicated cores). A server can move only to another plan of its tier.
  - Each plan has a monthly outbound traffic quota; past it the port drops to 100 Mbit/s until the 1st.
- **Irreversible actions.** Get explicit confirmation before:
  - `server rm` / `delete_server`;
  - `snapshot rollback` / `rollback_snapshot`;
  - `volume rm`;
  - `server stop` (hard power-off).
  
  Pass `--yes` only after the user said yes.
- **Snapshots.** Take one before risky changes: `exodus snapshot create <server> --name before-<what>`.
- **Secrets.** Don't print root passwords, API tokens or `.env` contents back to the user unless asked. `server create` prints the root password once. SSH works with keys, so the password is rarely needed.

## Networking (important)

- Each server has a private IP behind NAT. From the outside **only SSH is reachable**, on a per-server port of the node's IP: `ssh -p <port> root@<ip>` (`exodus ssh <name>` does this for you).
- **There is no public HTTP/HTTPS for servers yet.** A web app on a server cannot be opened from the internet. Do not promise a public URL. Check apps from the server (`curl -fsS localhost:PORT`). The user can open one locally with `exodus tunnel <server> <port>` → http://localhost:PORT.
- Outbound internet works (apt, docker pull, git clone, APIs). Bots, workers, cron jobs and anything that only connects outward work fully.
- Servers in the same region can talk privately through a VPC (`exodus vpc …`). A running server gets its VPC address after a reboot.

## CLI cheatsheet

Servers are referenced by name or id.

```sh
exodus catalog                                   # regions, images, plans, prices
exodus server ls                                 # all servers
exodus server show web
exodus server create web --plan lc-1            # waits until running; default image ubuntu-24.04
exodus server create db --plan tb-1 --image debian-13 --firewall db --vpc backend
exodus exec web -- 'uname -a && df -h /'         # non-interactive; exit code is preserved
exodus ssh web                                   # interactive shell (user's terminal only)
exodus upload . web:/opt/app --clean             # project dir → server, respects .gitignore
exodus cp ./file web:/etc/app/file               # scp either direction
exodus cp web:/var/log/app.log ./app.log
exodus tunnel web 3000                           # localhost:3000 → web:3000 (blocks)
exodus server resize web --plan lc-3            # same tier; CPU/RAM change restarts it
exodus server start|shutdown|reboot web          # stop = hard power-off
exodus server authorize web                      # add the CLI's SSH key to an existing server
exodus snapshot create web --name before-upgrade
exodus snapshot ls
exodus firewall create web --rule "tcp 22" --rule "tcp 80,443" --rule icmp
exodus firewall attach web web
exodus vpc create backend
exodus vpc attach backend web
exodus balance
exodus server rm web --yes                       # only after the user confirmed
```

The MCP tools mirror these:

| Task | Tools |
|---|---|
| Servers | `list_servers`, `get_server`, `create_server` (+ `wait_server`), `power_server`, `resize_server`, `delete_server` |
| Shell and files | `run_command`, `upload`, `write_file`, `read_file` |
| SSH key | `authorize_ssh_key` |
| Firewalls | `create_firewall`, `set_firewall_rules`, `set_server_firewalls` |
| VPC | `create_vpc`, `set_server_vpc` |
| Snapshots | `create_snapshot`, `rollback_snapshot` |
| Account | `whoami`, `catalog` |

## Running commands well

- Commands run as root in a non-interactive shell. Use non-interactive flags:
  - Debian/Ubuntu: `DEBIAN_FRONTEND=noninteractive apt-get install -y …`;
  - add `-y` and `--yes` wherever a tool asks.
- Fresh servers run cloud-init for about a minute after first boot. If apt is locked, wait: `cloud-init status --wait`.
- **Long jobs.** For big builds, compiles and multi-GB pulls, avoid one call that runs for many minutes. Start the job in the background and poll it:

  ```sh
  nohup sh -c '<job>' > /var/log/job.log 2>&1 &
  tail -n 50 /var/log/job.log
  ```

  MCP `run_command` has `timeout_seconds` (default 300, max 1800).
- **Output.** Keep it small: `| tail -n 100`, `--quiet`, `journalctl -n 100 --no-pager`.

## Troubleshooting

| Message / symptom | Fix |
|---|---|
| "you are not logged in" / «вы не вошли» | Log in (see above). |
| "the token was rejected" / «токен не принят» | The token was deleted in the panel: `exodus login` again. |
| "rejected the CLI's SSH key" / «сервер не принял SSH-ключ CLI» | `exodus server authorize <server>` (needs the server running; the CLI and MCP also do this automatically). |
| "the node agent is not responding" / «агент ноды не отвечает» / `ssh_available: false` | SSH forwarding on the node is down. Retry in a minute; if it persists, the user should contact support. |
| Server status `error` | See `exodus server show <server>` and `exodus server history <server>`. |
| Balance suspended | Servers are stopped until the user tops up at https://exodus.host/panel/billing. |
| "the host key … has changed" / «ключ хоста … изменился» | The host key changed. Only expected after a reinstall; otherwise treat it as suspicious and tell the user. |

For deploying an application, see the `exodus-deploy` skill. For infrastructure as code, see `exodus-terraform`.
