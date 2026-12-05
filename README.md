# exodus

Command line tool for [exodus.host](https://exodus.host) servers, plus an MCP server and skills so AI agents (Claude Code, Codex, Cursor, Claude Desktop) can create servers and deploy to them.

## Install

```sh
brew install exodushost/tap/exodus
```

or

```sh
curl -fsSL https://exodus.host/install.sh | sh
```

On Windows, download `exodus_windows_amd64.zip` from [Releases](https://github.com/exodushost/exodus/releases).

## Quick start

```sh
exodus login                             # opens the browser to approve access
exodus server create web --plan lc-3     # 2 vCPU, 2 GB RAM, 35 GB disk (plans: exodus catalog)
exodus ssh web
```

More commands:

```sh
exodus server ls                         # list servers
exodus exec web -- apt-get update        # run a command
exodus upload . web:/opt/app             # upload a project (respects .gitignore)
exodus cp web:/var/log/syslog .          # copy files
exodus tunnel web 8080                   # open a server port on localhost
exodus server resize web --plan lc-4     # another plan of the same tier
exodus server rm web
```

Run `exodus --help` for everything else: snapshots, firewalls, private networks, volumes. Add `-o json` to any command for machine-readable output.

Only SSH is reachable from the internet for now. Use `exodus tunnel` to open a web app in your browser.

## AI agents

```sh
exodus agents install
```

This adds the exodus MCP server and skills to every agent it finds: Claude Code, Codex, Cursor, Claude Desktop. Restart the agent, then ask it something like *"create a small exodus server and deploy this project"*. If you haven't logged in, the agent will give you a link to approve.

Other ways to connect:

- **Claude Code plugin:** `/plugin marketplace add exodushost/exodus`, then `/plugin install exodus@exodus`
- **Claude Desktop without a terminal:** open the `.mcpb` file for your system from [Releases](https://github.com/exodushost/exodus/releases)
- **Any MCP client:** `{"command": "exodus", "args": ["mcp"]}`

## Configuration

Logins and the CLI's SSH key live in `~/.config/exodus`. Environment variables:

- `EXODUS_TOKEN`: API token (useful in CI), instead of `exodus login`
- `EXODUS_ENDPOINT`: API URL, default `https://exodus.host/api/v1`
- `EXODUS_CONFIG_DIR`: a different config directory

API docs: [exodus.host/api/v1/docs](https://exodus.host/api/v1/docs). Terraform: [exodushost/terraform-provider-exodus](https://github.com/exodushost/terraform-provider-exodus).

## Language

The CLI speaks English and Russian. It follows the system locale (`LANG`, or the display language on Windows); set `EXODUS_LANG=en` or `EXODUS_LANG=ru` to choose. The MCP tools always answer in English.

## License

[MPL-2.0](LICENSE)
