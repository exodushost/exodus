# exodus

Серверы [exodus.host](https://exodus.host) из терминала и для AI-агентов. Это один бинарник, в котором есть:

- **CLI** `exodus`. Он создаёт серверы, подключается по SSH, заливает файлы, меняет размер, управляет снапшотами, firewall и VPC.
- **MCP-сервер** `exodus mcp`. Через него те же действия доступны Claude Code, Codex, Cursor и Claude Desktop.
- **Скиллы** для агентов. Они объясняют агенту, как работать с exodus.host и как задеплоить проект на сервер.

```sh
brew install exodushost/tap/exodus
exodus login                              # вход через браузер
exodus server create web --size 2/4/40    # 2 vCPU, 4 ГБ RAM, 40 ГБ диск
exodus ssh web
exodus agents install                     # MCP и скиллы для ваших агентов
```

## Установка

**macOS и Linux:**

```sh
brew install exodushost/tap/exodus
# или
curl -fsSL https://exodus.host/install.sh | sh
```

Скрипт качает последний релиз, сверяет sha256 и ставит бинарник в `/usr/local/bin`. Если туда нет прав на запись, то в `~/.local/bin`. Конкретную версию можно выбрать так: `EXODUS_VERSION=0.1.0`. Каталог установки задаётся через `EXODUS_INSTALL_DIR`.

**Windows:** скачайте `exodus_windows_amd64.zip` со страницы [релизов](https://github.com/exodushost/exodus/releases) и положите `exodus.exe` в любой каталог из `PATH`. Для `exodus ssh`, `cp` и `tunnel` нужен OpenSSH-клиент. В Windows 10 и 11 он встроен.

**Из исходников:** `go install github.com/exodushost/exodus@latest` (Go 1.27+).

## Вход

```sh
exodus login
```

1. Команда откроет в браузере страницу панели `/panel/cli` и покажет код.
2. Сверьте код и нажмите «Разрешить». Если проектов несколько, сначала выберите нужный.
3. CLI получит API-токен «CLI · имя-компьютера» этого проекта.
4. CLI создаст свой SSH-ключ `~/.config/exodus/id_ed25519` и добавит его в проект как «exodus-cli (имя-компьютера)». Этот ключ кладётся на новые серверы.

Другие способы входа:
- `exodus login --no-browser` печатает ссылку и код, браузер не открывается. Подходит для сервера без браузера и для агента.
- `exodus login --token -` читает токен из stdin. Токен создаётся в панели, раздел «API-токены».
- Переменная `EXODUS_TOKEN` перекрывает сохранённый вход. Удобно для CI.

Каждый вход привязан к одному проекту. Чтобы работать с несколькими проектами, войдите в каждый: `exodus context ls`, `exodus context use <имя>` или флаг `--context` у любой команды.

`exodus logout` забывает токен на этом компьютере. Сам токен остаётся в панели, отзовите его там.

## Команды

Сервер можно указать именем, полным id или началом id (от 6 символов). У всех команд есть `-o json` для скриптов и `-y` / `--yes`, чтобы не спрашивать подтверждений.

| Команда | Что делает |
|---|---|
| `exodus whoami` | проект, токен, баланс и расход |
| `exodus catalog` | регионы, образы, размеры и цены |
| `exodus balance` | баланс и расход в час и в месяц |
| `exodus server ls` | список серверов: статус, размер, адрес SSH |
| `exodus server create web --size 2/4/40` | создать сервер, дождаться запуска SSH, показать root-пароль один раз. Флаги: `--image`, `--region`, `--ssh-key`, `--firewall`, `--vpc`, `--no-wait` |
| `exodus server show web` | подробности о сервере |
| `exodus server resize web --size 4/8/80` | изменить размер; если нужно, сервер сам выключается и включается обратно. Диск только увеличивается |
| `exodus server start\|shutdown\|stop\|reboot web` | питание |
| `exodus server password web` | новый root-пароль |
| `exodus server authorize web` | добавить ключ CLI на сервер, созданный без него (через гостевой агент) |
| `exodus server history web` | журнал действий |
| `exodus server rm web` | удалить сервер вместе с диском и снапшотами |
| `exodus ssh web` | интерактивный SSH (системный `ssh`) |
| `exodus ssh web -- uptime` | одна команда через системный `ssh` |
| `exodus exec web -- 'apt-get update'` | команда без интерактива; вывод потоком, код выхода сохраняется, stdin передаётся |
| `exodus cp ./file web:/opt/app/` | копирование в стиле scp, в обе стороны, `-r` по умолчанию |
| `exodus upload . web:/opt/app [--clean]` | залить проект с учётом `.gitignore` (tar поверх SSH) |
| `exodus tunnel web 8080[:80]` | проброс порта сервера на `127.0.0.1` (ssh -L) |
| `exodus ssh-config` | блоки `Host exodus-web` для `~/.ssh/config`: VS Code Remote, обычный `ssh`, `rsync` |
| `exodus ssh-key ls\|add\|rm` | SSH-ключи проекта |
| `exodus firewall ls\|create\|rules\|attach\|detach\|rm` | firewall; правила вида `tcp 80,443`, `udp 51820 from 10.0.0.0/8`, `icmp` |
| `exodus vpc ls\|create\|attach\|detach\|rm` | частные сети между серверами |
| `exodus snapshot ls\|create\|rollback\|rm` | снапшоты дисков |
| `exodus volume ls\|create\|resize\|attach\|detach\|rm` | дополнительные диски |
| `exodus agents install\|status\|uninstall` | подключение AI-агентов |
| `exodus completion zsh\|bash\|fish\|powershell` | автодополнение |

### Доступ к серверам

- **SSH.** Серверы доступны по SSH на общем IP узла, у каждого сервера свой порт. Адрес показывает `exodus server ls`.
- **Ключи хостов.** Они хранятся отдельно, в `~/.config/exodus/known_hosts`, под псевдонимом `exodus-<id сервера>`. Причина в том, что порт после удаления сервера может достаться новому.
- **Публичные порты.** Пока открыт только SSH. HTTP вашего приложения можно открыть у себя на компьютере через `exodus tunnel`. Боты, воркеры и всё, что само ходит в интернет, работают без ограничений.

## AI-агенты

```sh
exodus agents install            # все найденные агенты
exodus agents install codex      # или выборочно: claude-code, codex, cursor, claude-desktop
exodus agents status
```

Что делает команда для каждого агента:

| Агент | MCP | Скиллы |
|---|---|---|
| Claude Code | `claude mcp add --scope user exodus -- exodus mcp` | `~/.claude/skills/` |
| Codex | блок `[mcp_servers.exodus]` в `~/.codex/config.toml` (`tool_timeout_sec = 1800` для долгих команд) | `~/.agents/skills/` |
| Cursor | `mcpServers.exodus` в `~/.cursor/mcp.json` | `~/.agents/skills/` |
| Claude Desktop | `mcpServers.exodus` в `claude_desktop_config.json` | zip-архивы в `~/Downloads/exodus-skills`; загрузите их в Customize → Skills |

Перед правкой чужого конфига команда сохраняет копию `*.bak`. Остальные настройки в файле остаются как были. Повторный запуск обновляет скиллы до версии бинарника. `exodus agents uninstall` убирает всё, что было добавлено.

После установки перезапустите агента и попросите, например: «создай на exodus сервер 1/1/20 и задеплой туда этот проект».

Если вход ещё не выполнен, агент сам вызовет инструмент `login` и даст вам ссылку для подтверждения.

### Другие способы подключения

**Плагин Claude Code** (MCP и скиллы одним пакетом, нужен `exodus` в `PATH`):

```
/plugin marketplace add exodushost/exodus
/plugin install exodus@exodus
```

**Cursor одной кнопкой:** [Add to Cursor](cursor://anysphere.cursor-deeplink/mcp/install?name=exodus&config=eyJjb21tYW5kIjoiZXhvZHVzIiwiYXJncyI6WyJtY3AiXX0=)

**Claude Desktop без терминала:**
1. Скачайте `exodus-darwin-arm64.mcpb` (Mac на Apple Silicon), `exodus-darwin-amd64.mcpb` (Mac на Intel) или `exodus-windows-amd64.mcpb` со страницы [релизов](https://github.com/exodushost/exodus/releases).
2. Откройте файл двойным щелчком.
3. Скиллы `exodus.zip`, `exodus-deploy.zip` и `exodus-terraform.zip` лежат там же. Загрузите их в Customize → Skills.

**Любой другой MCP-клиент** (stdio):

```json
{ "mcpServers": { "exodus": { "command": "exodus", "args": ["mcp"] } } }
```

### Инструменты MCP

| Группа | Инструменты |
|---|---|
| Вход | `login`, `login_status`, `whoami` |
| Серверы | `catalog`, `list_servers`, `get_server`, `create_server`, `wait_server`, `power_server`, `resize_server`, `delete_server`, `authorize_ssh_key` |
| На сервере | `run_command` (таймаут до 30 минут, хвост вывода до 100 КБ, код выхода), `upload` (каталог или файл с компьютера), `write_file`, `read_file` |
| Сеть и диски | `list_ssh_keys`, `list_firewalls`, `create_firewall`, `set_firewall_rules`, `set_server_firewalls`, `list_vpcs`, `create_vpc`, `set_server_vpc`, `list_snapshots`, `create_snapshot`, `rollback_snapshot` |

Инструменты помечены как readOnly или destructive, чтобы агент мог спрашивать подтверждение перед удалением и откатом. `create_server` не возвращает root-пароль: агент входит по ключу CLI.

### Скиллы

- **exodus**: вход, шпаргалка по CLI и MCP, размеры и цены, подключение. Правила: подтверждать траты и удаление, не печатать секреты, делать снапшот перед рискованными изменениями.
- **exodus-deploy**: деплой проекта. Docker Compose или systemd, доставка кода (`upload`, `git clone`), секреты, логи, обновление, откат, проверка через туннель.
- **exodus-terraform**: инфраструктура через [Terraform-провайдер](https://github.com/exodushost/terraform-provider-exodus).

Исходники скиллов лежат в [`plugins/exodus/skills`](plugins/exodus/skills) и встроены в бинарник.

## Файлы и переменные окружения

| | |
|---|---|
| `~/.config/exodus/config.json` | входы (контексты), права 0600 |
| `~/.config/exodus/id_ed25519` | SSH-ключ CLI |
| `~/.config/exodus/known_hosts` | ключи хостов серверов |
| `EXODUS_CONFIG_DIR` | другой каталог вместо `~/.config/exodus` (по умолчанию `$XDG_CONFIG_HOME/exodus`, на Windows `%APPDATA%\exodus`) |
| `EXODUS_TOKEN` | API-токен вместо сохранённого входа |
| `EXODUS_ENDPOINT` | адрес API (по умолчанию `https://exodus.host/api/v1`) |

REST API: [exodus.host/api/v1/docs](https://exodus.host/api/v1/docs).

## Разработка

```sh
go test ./...
go run . --help
```

Релиз выпускается тегом `vX.Y.Z`. GitHub Actions запускает goreleaser, и он собирает архивы для macOS, Linux и Windows. К релизу прикладываются Homebrew cask `exodus.rb`, скиллы и `.mcpb`. Tap [exodushost/homebrew-tap](https://github.com/exodushost/homebrew-tap) забирает cask в течение часа. Чтобы обновить его сразу, выполните `gh workflow run update.yml --repo exodushost/homebrew-tap`.

## Лицензия

[MPL-2.0](LICENSE)
