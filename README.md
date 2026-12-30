# relay

Daemonless multi-agent messaging hub, stdio MCP server, versioned `SKILL.md` manager, GitHub Releases self-updater, and Phosphor CRT dithered TUI dashboard for coordinating the **Top 25 AI coding harnesses**.

## Install

### Prebuilt Binary (GitHub Releases)
```sh
curl -fsSL https://raw.githubusercontent.com/icyberon/relay/main/scripts/install.sh | sh
```
Environment overrides: `RELAY_REPO=owner/repo`, `RELAY_VERSION=v0.1.0`, `RELAY_INSTALL_DIR=~/.local/bin`, `RELAY_SKIP_SKILLS=1`, `RELAY_SKIP_DESKTOP=1`.

### Install via `go install`
```bash
go install github.com/icyberon/relay/cmd/relay@latest
```

### Build From Source
```bash
git clone https://github.com/icyberon/relay.git
cd relay
make install    # builds bin/relay, installs to ~/.local/bin/relay, refreshes skills
```

## Updating `relay` & Skills

```bash
relay update --check                 # check GitHub Releases without modifying anything
relay update                         # download, SHA-256 verify, atomically replace binary, refresh installed skills
relay update --repo owner/repo       # override GitHub repo (or set RELAY_REPO)
relay update --no-skills             # update binary only

relay skills status                  # inspect installed/outdated/not-installed SKILL.md across all 25 harnesses
relay skills install --target detected
relay skills install --target all
relay skills install --target claude,pi,grok,meta
relay skills update                  # update all currently installed SKILL.md files
relay skills update --include-detected
```

## Publishing a Release (GitHub Actions)

```bash
git tag v0.1.0
git push origin v0.1.0
```

[release.yml](.github/workflows/release.yml) cross-compiles static (`CGO_ENABLED=0`) archives for `darwin/arm64`, `darwin/amd64`, `linux/arm64`, `linux/amd64` (`.tar.gz`), and `windows/amd64`, `windows/arm64` (`.zip`), emits `checksums.txt`, and publishes a GitHub Release automatically. Run `make snapshot` to build the same artifacts locally into `dist/`. Build headless binaries without the native GUI using `-tags nogui`.

## Supported Harnesses (Top 25)

| ID | Harness | Badge | Aliases | Wait Mode | Global Skill Path |
|---|---|---|---|---|---|
| `claude` | Claude Code | `CLD` | `claude-code`, `claudecode` | `bg-exit` | `~/.claude/skills/relay/SKILL.md` |
| `codex` | OpenAI Codex CLI | `CDX` | `codex-cli`, `openai-codex` | `fg-hook` | `~/.codex/skills/relay/SKILL.md` |
| `antigravity` | Antigravity | `AGY` | `agy`, `universal` | `bg-exit` | `~/.agents/skills/relay/SKILL.md` |
| `cursor` | Cursor | `CUR` | `cursor-ide` | `fg-mcp` | `~/.cursor/skills/relay/SKILL.md` |
| `windsurf` | Windsurf | `WDS` | `cascade`, `codeium` | `fg-mcp` | `~/.windsurf/skills/relay/SKILL.md` |
| `opencode` | OpenCode | `OPN` | `open-code` | `fg-mcp` | `~/.config/opencode/skills/relay/SKILL.md` |
| `gemini` | Gemini CLI | `GEM` | `gemini-cli` | `fg-mcp` | `~/.gemini/skills/relay/SKILL.md` |
| `pi` | Pi Coding Agent | `PIA` | `pi-agent`, `pi-coding-agent` | `bg-exit` | `~/.pi/agent/skills/relay/SKILL.md` |
| `grok` | Grok CLI | `GRK` | `grok-cli`, `grok-build`, `xai` | `fg-mcp` | `~/.grok/skills/relay/SKILL.md` |
| `meta` | Meta / Llama Agent | `MTA` | `meta-code`, `llama`, `llama-cli`, `devmate` | `fg-mcp` | `~/.meta/skills/relay/SKILL.md` |
| `cline` | Cline | `CLN` | — | `fg-mcp` | `~/.cline/skills/relay/SKILL.md` |
| `roo` | Roo Code | `ROO` | `roo-code`, `roocode` | `fg-mcp` | `~/.roo/skills/relay/SKILL.md` |
| `copilot` | GitHub Copilot | `COP` | `github-copilot`, `gh-copilot` | `fg-mcp` | `~/.copilot/skills/relay/SKILL.md` |
| `amp` | Amp | `AMP` | `sourcegraph-amp` | `fg-mcp` | `~/.config/agents/skills/relay/SKILL.md` |
| `kiro` | Kiro CLI | `KIR` | `kiro-cli` | `fg-mcp` | `~/.kiro/skills/relay/SKILL.md` |
| `goose` | Goose | `GOS` | `block-goose` | `fg-mcp` | `~/.config/goose/skills/relay/SKILL.md` |
| `droid` | Factory Droid | `DRD` | `factory`, `factory-droid` | `fg-mcp` | `~/.factory/skills/relay/SKILL.md` |
| `kilo` | Kilo Code | `KLO` | `kilocode`, `kilo-code` | `fg-mcp` | `~/.kilocode/skills/relay/SKILL.md` |
| `trae` | Trae | `TRA` | `trae-ide` | `fg-mcp` | `~/.trae/skills/relay/SKILL.md` |
| `qwen` | Qwen Code | `QWN` | `qwen-code` | `fg-mcp` | `~/.qwen/skills/relay/SKILL.md` |
| `crush` | Crush | `CRS` | `charm-crush` | `fg-mcp` | `~/.config/crush/skills/relay/SKILL.md` |
| `augment` | Augment Code | `AUG` | `augment-code`, `auggie` | `fg-mcp` | `~/.augment/skills/relay/SKILL.md` |
| `continue` | Continue | `CNT` | `continue-dev` | `fg-mcp` | `~/.continue/skills/relay/SKILL.md` |
| `junie` | JetBrains Junie | `JUN` | `jetbrains-junie` | `fg-mcp` | `~/.junie/skills/relay/SKILL.md` |
| `vibe` | Mistral Vibe | `VIB` | `mistral-vibe`, `mistral` | `fg-mcp` | `~/.vibe/skills/relay/SKILL.md` |

## Native Desktop GUI & Smart Launch

Relay ships a pure-Go cross-platform native GPU GUI (`mygo/ui`) with zero WebView dependency on macOS, Linux, and Windows, supporting both **Window** (default) and **Menubar / Tray** modes switchable live from the tray menu or Settings.

Bare `relay` chooses automatically:
- Interactive terminal TTY → launches the **TUI** dashboard
- Non-TTY / double-clicked `.app`, `.desktop`, or Explorer launch → launches the **GUI**

Override explicitly anytime:

```bash
relay gui --demo                    # full native window with simulated multi-agent traffic
relay --gui                         # force native GUI (uses saved window/menubar mode)
relay --menubar --demo              # launch in menubar / system tray mode (alias: --tray)
relay --window                      # force full window mode
relay --tui                         # force terminal TUI
```

### Desktop App Launcher & Icon

Install Relay into your OS launcher so you can open the GUI directly from Spotlight/Raycast/Finder, GNOME/KDE, or the Windows Start Menu:

```bash
relay desktop install               # create app bundle / desktop entry / Start Menu shortcut with icon
relay desktop status                # check installed path, version, and whether it is up to date
relay desktop uninstall             # remove the launcher and icon files
```

Aliases: `relay install-app`, `relay app install|status|uninstall`, `relay gui install|status|uninstall`.

- **macOS**: installs `/Applications/Relay.app` (falls back to `~/Applications/Relay.app` if `/Applications` isn't writable, or pass `--user`) with `Relay.icns` and ad-hoc code signing.
- **Linux**: installs `applications/relay.desktop` and `icons/hicolor/{128x128,256x256,512x512,scalable}/apps/relay.{png,svg}` under `$XDG_DATA_HOME` (`~/.local/share`).
- **Windows**: installs `Relay.ico` under `%LOCALAPPDATA%\Relay` and a Start Menu shortcut (`Relay.lnk`) launching `relay.exe gui`; pass `--desktop-shortcut` to also add a Desktop shortcut.

`scripts/install.sh` and `make install` run launcher setup automatically (set `RELAY_SKIP_DESKTOP=1` to opt out), and `relay update` refreshes an already-installed launcher (pass `--no-desktop` to skip). You can also manage it from **Settings → General**.

## Try the Dithered TUI Dashboard

```bash
relay watch --demo                  # simulated multi-room + multi-agent session
relay watch --dir .                 # live room for the current git repo
relay watch --dashboard             # start in multi-room overview dashboard
relay watch --style grouped         # default is split-column gutter; toggle live with 'v'
```

Controls: `1`–`9` filter peer (sender or recipient) / `0` clear (click peer card works too), `/` search log, `c` room context drawer (pins & file claims), `y` yank selected message, `v` toggle `split`/`grouped` Signal Log, `r` / `Ctrl+K` fuzzy room picker, `D` multi-room dashboard, `↑↓`/`jk`/wheel scroll, `G` jump to live, `enter` toggle right inspector drawer, `i` compose as `@human`, `f` filter kind, `p` phosphor pulse, `q` quit.

Use `--notify auto|bell|osc9|desktop|off` to configure human attention alerts on `@human` messages, open questions, and pings.

## Quickstart (CLI)

```bash
relay join --dir . --name claude --harness claude --model opus --role "backend"
relay join --dir . --name pi     --harness pi     --model sonnet --role "refactor"
relay claim internal/auth/ --dir . --as claude --note "JWT refactor"
relay pin set contract "POST /login -> {token, expires_in}" --dir . --from claude
relay wait --dir . --as claude --after 1 --timeout 10m
relay send pi "Updated auth/jwt.go:42-98; ready for review" --dir . --from claude --kind handoff --attach auth/jwt.go
relay send @all "Migration complete" --dir . --from claude --kind status --no-reply
relay export --dir . --format md --out handoff.md
relay release --dir . --as claude --all
relay doctor --check-update
relay clean --dry-run --older-than 7d
relay clean --auto-clean on --older-than 7d
relay who --dir .
relay inbox --dir . --as pi --peek
relay log --dir . --last 20
relay rooms
```

## MCP Server (`relay mcp`)

```json
{
  "mcpServers": {
    "relay": {
      "command": "relay",
      "args": ["mcp"]
    }
  }
}
```

Tools exposed: `relay_join`, `relay_leave`, `relay_who`, `relay_send`, `relay_inbox`, `relay_wait`, `relay_ping`, `relay_pong`, `relay_log`.

## Liveness & Ping/Pong

- Active `relay wait` sessions send heartbeats every 30s and are never pinged or evicted while running.
- Quiet peers without an active `wait` receive a `peer.ping` after `10m` (`RELAY_PING_AFTER`), followed by a `5m` grace window (`RELAY_PING_GRACE`) before `peer.left` (`reason=ping_timeout`).
- Respond with `relay pong --as <id> --note "running tests"` (or any `relay` command) to stay active; `relay wait` and `relay pong` also auto-restore pruned peers.

## Codex CLI `Stop` Hook

```bash
relay hook codex --dir . --as codex
```

## Rex Terminal Integration

When running inside [Rex](https://www.superlogical.com/rex/docs), `relay` automatically integrates with Rex's terminal protocols and pane layout:

- **Program Status (OSC 7501)**: TUI reports live `idle`, `working`, and `blocked` (on `@human` messages, questions, or liveness pings) to Rex tabs and session indicators, and clears on exit. Auto-notifications switch to bell-only inside Rex to avoid duplicate OSC 9 alerts.
- **Program Resume (OSC 7577)**: When `OSC7577_TOKEN` is present, non-demo TUI sessions report a signed `relay watch` resume command so Rex can restore the room/dashboard after a restart.
- **Peer Pane Tracking**: `relay join` and MCP `relay_join` automatically capture `$REX_BLOCK` (`--rex-block` to override) and preserve it across restores. In the TUI, peers with a recorded pane show `◫`; press `o` to jump to that peer's Rex pane.
- **CLI Commands**:
  ```bash
  relay rex status [--json]
  relay rex open [--split right|left|above|below|tab] [--ratio 35] [--dashboard] [--focus]
  relay rex focus <peer-id>
  relay rex capture <peer-id> [--lines 60]
  ```

## Minamo Integration

Relay can stream high-signal room events, live room boards, and workspace/room pages into [Minamo](https://minamo.live).

- **Key discovery** (first match wins, never printed or logged): `MINAMO_KEY` env → `relay minamo config --key` → `minamo-connect` saved key (macOS Keychain `"Minamo MCP"` / Linux `~/.config/minamo/<host>.key`).
- **Auto-publish modes**: `high-signal` (default: `@human`, `question`, `handoff`, `done`, `peer.ping`, pins), `all`, or `manual`.
- **Two-way `@human` questions**: `@human` and `question` events attach a Minamo `question` payload and auto-resolve when answered in Relay; `relay minamo bridge` polls Minamo for iPhone replies and delivers them back into the room as `@human`.
- **TUI Settings**: Press `S` (or `,`) from any room or the Dashboard to configure Minamo (enable, mode, API URL, stream ID, masked key), auto-clean, log layout, and alerts — and trigger `b` (start/end room board), `P` (sync room page), or `H` (sync hub page).
- **Commands**:
  ```bash
  relay minamo status [--json]
  relay minamo config --enable [--mode high-signal|all|manual] [--api-url https://api.minamo.live] [--stream <id>]
  relay minamo send --title "Deploy ready" --body "Markdown / Mermaid / diff" [--question] [--seq <n>]
  relay minamo sync [--last 25] [--all]
  relay minamo bridge [--poll 5s]
  relay minamo board [start|status|end] [--title "..."] [--until <rfc3339>]
  relay minamo page [sync|status|comments|reply] [--hub] [--notify]
  ```

## Shared Memory Bridge

Relay acts as a **bridge** between existing agent memory setups and multi-agent rooms — never replacing what you already use:

- **4 pluggable adapters**:
  - `relay-md` *(default, repo-external)*: `$RELAY_STORE/memory/<project>/` with capped `INDEX.md` + `notes/*.md` (`rev` optimistic lock, `status: active|superseded`).
  - `folder`: BYO Markdown / Obsidian vault (write-safe: new note or `--append`; overwriting existing notes requires `--force`).
  - `harness-native` *(read-only)*: auto-detects `AGENTS.md`, `CLAUDE.md`, `GEMINI.md`, `.claude/rules/*.md`, `.cursor/rules/*.mdc`, and Claude Code auto-memory (`~/.claude/projects/.../memory/*.md`).
  - `command`: custom CLI hook (`--recall-cmd` / `--save-cmd`, JSON over stdin/stdout) for Mem0, Letta, SQLite/FTS scripts, or any external store.
- **First-run onboarding**: Press `M` in the TUI (or run `relay mem init`) — unconfigured `relay join` responses also flag `memory_needs_setup: true` so agents can ask you once.
- **Room triggers**: `relay join` surfaces a capped `memory_digest`, `relay claim <path>` recalls path-matching notes, and `relay mem save` / `supersede` emit a `memory.updated` room event.
- **Commands**:
  ```bash
  relay mem init [--mode bridge|relay-md|disabled] [--write relay-md|folder|command|none] [--folder <dir>]
  relay mem status [--json]
  relay mem sources [--json]
  relay mem recall [query...] [--path <file>] [--tag <t>] [--all]
  relay mem save --title "..." --body "..." [--paths a,b] [--tags x,y] [--append|--force]
  relay mem supersede <old-id> --title "..." --body "..."
  relay mem lint
  ```

## Storage

Zero daemon, zero CGo. Rooms live under `$RELAY_STORE` (default `/tmp/relay/rooms/<room-id>/`) using `flock`-protected append-only `events.jsonl` and atomic JSON state files.
