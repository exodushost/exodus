# systemd units for apps without Docker

Write the unit to `/etc/systemd/system/<app>.service`, then run:

```sh
systemctl daemon-reload && systemctl enable --now <app>
```

The app's environment goes in `/opt/<app>/.env` (mode 600). `EnvironmentFile` reads `KEY=value` lines; quotes and `export` are not supported.

## Node.js

Install dependencies first: `cd /opt/<app> && npm ci --omit=dev`. If there is a build step, also run `npm run build`.

```ini
[Unit]
Description=<app>
After=network-online.target
Wants=network-online.target

[Service]
WorkingDirectory=/opt/<app>
EnvironmentFile=-/opt/<app>/.env
Environment=NODE_ENV=production
ExecStart=/usr/bin/node /opt/<app>/server.js
Restart=always
RestartSec=3
User=root

[Install]
WantedBy=multi-user.target
```

To run a package script instead, use `ExecStart=/usr/bin/npm run start --prefix /opt/<app>`.

## Python

Install dependencies first:

```sh
cd /opt/<app> && python3 -m venv .venv && .venv/bin/pip install -r requirements.txt
```

```ini
[Unit]
Description=<app>
After=network-online.target
Wants=network-online.target

[Service]
WorkingDirectory=/opt/<app>
EnvironmentFile=-/opt/<app>/.env
ExecStart=/opt/<app>/.venv/bin/python -u main.py
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
```

- For a web app with gunicorn, use `ExecStart=/opt/<app>/.venv/bin/gunicorn -b 127.0.0.1:8000 app:app`.
- The `-u` flag keeps print output unbuffered, so it shows up in journalctl.

## Go (or any static binary)

Build locally for linux/amd64:

```sh
GOOS=linux GOARCH=amd64 go build -o <app> .
```

Then copy it: `exodus cp ./<app> server:/opt/<app>/<app>`.

```ini
[Unit]
Description=<app>
After=network-online.target
Wants=network-online.target

[Service]
WorkingDirectory=/opt/<app>
EnvironmentFile=-/opt/<app>/.env
ExecStart=/opt/<app>/<app>
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
```

## Scheduled jobs

Use a timer instead of cron, so runs show up in journalctl. Write two files.

`<job>.service`:

```ini
[Service]
Type=oneshot
WorkingDirectory=/opt/<app>
ExecStart=/opt/<app>/.venv/bin/python job.py
```

`<job>.timer`:

```ini
[Timer]
OnCalendar=*-*-* 03:00:00
Persistent=true

[Install]
WantedBy=timers.target
```

Then enable the timer: `systemctl enable --now <job>.timer`.

## Logs

```sh
journalctl -u <app> -n 100 --no-pager      # recent
journalctl -u <app> -f                     # follow (interactive only)
systemctl status <app> --no-pager
```
