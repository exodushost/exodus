---
name: exodus-deploy
description: Deploy a project (Docker Compose, Dockerfile, Node.js, Python, Go, Telegram/Discord bots, workers, cron jobs) to an exodus.host server and keep it running — prepare the server, ship the code, start it with Docker or systemd, check logs, redeploy, roll back. Use when the user asks to deploy, publish, host or run their project on exodus or on their server («задеплой», «выложи на сервер», «запусти бота на сервере», «обнови на сервере»).
---

# Deploy to an exodus.host server

Read the `exodus` skill first: logging in, the money rules, and the CLI and MCP basics. This skill is the deploy workflow on top of it.

**Before you start, tell the user the limitation:** servers have no public HTTP/HTTPS yet, only SSH. Bots, workers, schedulers and anything that connects outward run fine. A web app will run, but nobody can open it from the internet yet. The user can open it locally with `exodus tunnel <server> <port>`.

## 1. Understand the project

Look at the repo before touching the server.

| File | What it means |
|---|---|
| `compose.yaml` / `docker-compose.yml` | Deploy with Docker Compose (preferred). |
| `Dockerfile` only | Build and run the image with a restart policy. |
| `package.json`, `requirements.txt` / `pyproject.toml`, `go.mod`, … | Run natively under systemd, or write a small Dockerfile if the user agrees. |

Also find:
- the port it listens on;
- the env vars it needs (`.env.example`, README);
- whether it needs a database or Redis. Add them as compose services, or install them on the server.

## 2. Choose or create the server

- Run `exodus server ls`. Reuse a server if the user names one.
- To create one, propose a plan and get a yes on the price (`exodus catalog`):

| Workload | Plan |
|---|---|
| Bot or small worker | `lc-1` (1 vCPU, 1 GB) |
| Small web app + Postgres, or Docker builds of modest size | `lc-3` (2 vCPU, 2 GB) |
| Heavier builds (Next.js, Rust) or several services | `lc-4` (2 vCPU, 4 GB) or a Turbo plan (`tb-*`) |
| Steady CPU load that must not share cores | Titan (`tt-*`, dedicated cores) |

  `exodus server create <name> --plan lc-1` waits until the server is running; the CLI key is already on it. MCP: `create_server`, then `wait_server` if it is still creating.
- On a fresh server, wait for cloud-init first: `exodus exec <server> -- cloud-init status --wait`.

## 3. Prepare the server (once)

**Docker** (official script; installs the Compose plugin too):

```sh
exodus exec app -- 'command -v docker >/dev/null || curl -fsSL https://get.docker.com | sh'
```

**Native runtimes** (no Docker), e.g. Node.js LTS or Python:

```sh
exodus exec app -- 'curl -fsSL https://deb.nodesource.com/setup_lts.x | bash - && DEBIAN_FRONTEND=noninteractive apt-get install -y nodejs'
exodus exec app -- 'DEBIAN_FRONTEND=noninteractive apt-get install -y python3-venv'
```

The image is Ubuntu 24.04 unless the user chose another.

## 4. Ship the code

```sh
exodus upload . app:/opt/<app> --clean
```

- In a git repo `upload` sends what git tracks plus new non-ignored files. `.git`, `node_modules` and the like are left out. `--clean` removes files deleted locally.
- **MCP:** `upload` with an absolute `local_path`.
- **Secrets.** `.env` is usually git-ignored, so it is not sent. Ask the user before copying secrets, then send the file explicitly:

  ```sh
  exodus upload .env.production app:/opt/<app>/.env
  ```

  Or write it with `write_file` and mode `600`. Never print secret values in the chat.
- **Private repo, pulled on the server.** Possible with a deploy key, but uploading from the user's machine is simpler.

## 5. Start it

**Docker Compose:**

```sh
exodus exec app -- 'cd /opt/<app> && docker compose up -d --build'
```

- Make sure services have `restart: unless-stopped` so they survive reboots.
- For builds longer than a couple of minutes, run them in the background and poll:

  ```sh
  exodus exec app -- 'cd /opt/<app> && nohup docker compose up -d --build > /var/log/deploy.log 2>&1 &'
  exodus exec app -- 'tail -n 30 /var/log/deploy.log; docker compose -f /opt/<app>/compose.yaml ps'
  ```

**Dockerfile only:**

```sh
exodus exec app -- 'cd /opt/<app> && docker build -t <app> . && (docker rm -f <app> 2>/dev/null; docker run -d --name <app> --restart unless-stopped --env-file .env -p 127.0.0.1:<port>:<port> <app>)'
```

**Without Docker:** install dependencies, then create a systemd unit from [references/systemd.md](references/systemd.md) with `write_file`, or `exodus upload` a unit file. Then:

```sh
systemctl daemon-reload && systemctl enable --now <app>
```

Bind web apps to `127.0.0.1` or `0.0.0.0` as the app expects. Nothing is public anyway until exodus opens HTTP.

## 6. Verify

```sh
exodus exec app -- 'cd /opt/<app> && docker compose ps && docker compose logs --tail 50'
exodus exec app -- 'systemctl status <app> --no-pager; journalctl -u <app> -n 50 --no-pager'
exodus exec app -- 'curl -fsS -o /dev/null -w "%{http_code}\n" http://localhost:<port>/'
```

- For a bot: check the logs for a successful start or connection.
- Fix and repeat until it is healthy. Don't hand back a crashing service.

## 7. Report to the user

Tell them:
- the server, plan and monthly price;
- where the app lives (`/opt/<app>`);
- how it runs (compose or a systemd unit name);
- how to see logs;
- how to redeploy: `exodus upload . app:/opt/<app> --clean`, then the start command again;
- for web apps: `exodus tunnel app <port>` to open it locally, and that public HTTP will come later.

## Updates and rollback

- Before a risky update (migrations, major upgrades), take a snapshot:

  ```sh
  exodus snapshot create app --name before-<change>
  ```

- To redeploy, upload again, then:
  - Compose: `docker compose up -d --build`;
  - systemd: `systemctl restart <app>`.
- **Rollback options:**
  - redeploy the previous git revision;
  - `exodus snapshot rollback <snapshot>`. This restores the whole disk and loses everything since the snapshot, so ask first.
