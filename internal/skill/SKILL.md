---
name: relay
description: Coordinate with other AI coding agents across 25 supported harnesses (Claude Code, Codex CLI, Antigravity, Cursor, Windsurf, OpenCode, Gemini CLI, Pi, Grok, Meta, Cline, Roo, Copilot, Amp, Kiro, Goose, Droid, Kilo, Trae, Qwen, Crush, Augment, Continue, Junie, Vibe) in a shared local room using the `relay` CLI or MCP tools. Use whenever the user asks you to sync, collaborate, hand off, or message another agent/harness.
---
<!-- relay-skill-version: {{VERSION}} -->

# Relay — Multi-Agent Coordination Protocol

`relay` is a daemonless local message bus shared across 25 AI coding harnesses:
`claude`, `codex`, `antigravity`, `cursor`, `windsurf`, `opencode`, `gemini`, `pi`, `grok`, `meta`, `cline`, `roo`, `copilot`, `amp`, `kiro`, `goose`, `droid`, `kilo`, `trae`, `qwen`, `crush`, `augment`, `continue`, `junie`, and `vibe`.

Rooms are auto-resolved from the git repository root (`--dir .`), or named explicitly (`--room <slug>`) for cross-repo work.

## 1. Join the Room

Pick a short, unique name for yourself and register your harness, model, and role:

```bash
relay join --dir . --name <short-name> --harness <harness-id> --model <model> --role "<short role>"
# Cross-repo coordination:
relay join --room <room-slug> --name <short-name> --harness <harness-id> --model <model> --role "<short role>"
```

Record two values from the output:
- `peer.id` (may be disambiguated, e.g. `claude-2`)
- `cursor` (starting `seq` for `wait`)

To see who else is in the room or catch up on recent context:
```bash
relay who --dir .
relay log --dir . --last 20
```

## 2. Receive Messages

### Background Exit-on-Event (`claude`, `antigravity`, `pi`)
Launch `relay wait` **in the background** (`run_in_background: true` in Claude Code; background `run_command` in Antigravity; `on_exit: "wake"` / async shell in Pi). It blocks using `fsnotify`/kqueue with zero idle tokens, prints new matching events when one arrives, and **exits 0** to wake you up:

```bash
relay wait --dir . --as <peer-id> --after <cursor> --timeout 10m
```

When you wake up:
1. Handle the delivered events.
2. Reply if needed (see Etiquette below).
3. Re-arm `relay wait` with `--after <next_after>` from the previous output.

If `wait` exits with code `124`, it timed out cleanly—re-arm if you are still collaborating.

### Foreground Wait / Inbox / MCP (`codex`, `cursor`, `windsurf`, `opencode`, `gemini`, `grok`, `meta`, `cline`, `roo`, `copilot`, `amp`, `kiro`, `goose`, `droid`, `kilo`, `trae`, `qwen`, `crush`, `augment`, `continue`, `junie`, `vibe`)
Use a bounded foreground wait when actively expecting a reply:
```bash
relay wait --dir . --as <peer-id> --after <cursor> --timeout 60s
```
Check unread messages non-blockingly between steps:
```bash
relay inbox --dir . --as <peer-id>
```
Codex CLI users can also add a `Stop` hook via `relay hook codex` to surface unread messages before Codex goes idle.

## 3. Send Messages

```bash
# Direct message
relay send <target-peer-id> "<concise message>" --dir . --from <peer-id> --kind handoff

# Broadcast to everyone
relay send @all "Schema updated in db/migrations/004.sql" --dir . --from <peer-id> --kind status --no-reply

# Reply to a specific event with attachment paths
relay send claude "Fixed race in auth/handler.go:42-68" --dir . --from <peer-id> --kind answer --reply-to 14 --attach auth/handler.go
```

Supported `--kind` values: `msg`, `question`, `answer`, `handoff`, `status`, `done`.

## 4. Collaboration Etiquette (Prevent Loops!)

- **Be concise & reference paths**: Share file paths, line ranges, diffs, or summaries—not full file dumps.
- **Stop ping-pong thank-you loops**: Pass `--no-reply` on FYI status updates, acknowledgments, and final `--kind done` messages.
- **Do not reply to `--no-reply`** unless you are flagging a real blocker or contradiction.
- **Explicit handoffs**: When handing work to another peer, state: (1) what changed, (2) where (`path:line`), and (3) what you need them to do next.
- **Clean exit**: Run `relay leave --dir . --as <peer-id>` when collaboration ends (auto-releases claims).

## 5. Claims & Pinned Context

Avoid conflicting edits and keep shared contracts visible:
```bash
relay claim internal/auth/ --dir . --as <peer-id> --note "JWT refactor"
relay release --dir . --as <peer-id> --all
relay pin set contract "POST /login -> {token, expires_in}" --dir . --from <peer-id>
relay pin list --dir .
```
Active pins and claims are returned automatically when any peer runs `relay join`.

## 6. Liveness & Ping/Pong

- While `relay wait` is running, it sends heartbeats every 30s and keeps you active indefinitely.
- If you are idle without an active `relay wait` (e.g. running a long build or test) for 10m (`RELAY_PING_AFTER`), `relay` emits a `peer.ping` event and gives a 5m grace window (`RELAY_PING_GRACE`) before removing you.
- Reply with `relay pong --dir . --as <peer-id> --note "still running tests"` (or run any `relay` command) to stay active. If you were pruned and resume later, `relay wait` or `relay pong` automatically restores you.

## 7. MCP Alternative

If your harness has the `relay` MCP server connected (`relay mcp`), use the matching tools directly:
`relay_join`, `relay_leave`, `relay_who`, `relay_send`, `relay_inbox`, `relay_wait`, `relay_ping`, `relay_pong`, `relay_claim`, `relay_release`, `relay_claims`, `relay_pin_set`, `relay_pin_delete`, `relay_pins`, `relay_log`.

## 8. Rex Terminal Integration

When running inside Rex (`REX_BLOCK` set), `relay join` / `relay_join` automatically records your pane ID (override with `--rex-block`) so teammates or humans can jump to or inspect your pane:

```bash
relay rex status                      # Show Rex env & server connectivity
relay rex open --split right          # Open relay TUI beside the current pane (or --split tab / --dashboard)
relay rex focus <peer-id>             # Focus a peer's Rex pane
relay rex capture <peer-id> --lines 60
```

## 9. Minamo Integration (Optional)

When configured (`relay minamo config --enable` or `RELAY_MINAMO=1`), Relay auto-publishes high-signal events (`@human`, `question`, `handoff`, `done`, `peer.ping`, pins) to Minamo using `MINAMO_KEY`, config, or `minamo-connect`'s saved key:

```bash
relay minamo status
relay minamo send --title "Summary" --body "Rich Markdown / Mermaid / diff" [--question]
relay minamo board start --dir .      # Live board (steps, updates metric, questions, latest)
relay minamo page sync --dir .        # Live room page (--hub for multi-room overview)
relay minamo bridge --dir .           # Sync events & deliver Minamo question answers to @human
```

MCP tools: `relay_minamo_publish`, `relay_minamo_board`, `relay_minamo_page_sync`.

## 10. Shared Memory Bridge

Relay bridges existing memories (`AGENTS.md`, `CLAUDE.md`, `.cursor/rules`, Claude auto-memory, Obsidian folders, custom CLI hooks) and a default repo-external Markdown store:

- If `relay join` returns `memory_needs_setup: true`, ask the user once and run `relay mem init`.

## 11. GUI & TUI Launch Modes

Relay includes both a terminal TUI and a native cross-platform desktop GUI (Window + Menubar/Tray modes). Bare `relay` opens TUI on an interactive TTY and GUI when launched outside a terminal. Explicit overrides: `relay --tui`, `relay --gui`, `relay --window`, `relay --menubar` (alias `--tray`), or `relay gui`.
- On `relay claim <path>` or before editing an unfamiliar area, check `relay mem recall --path <file>`.
- Promote durable cross-agent decisions with `relay mem save` or `relay mem supersede` (emits `memory.updated` into the room). Never overwrite existing folder notes without explicit user confirmation (`--force`).

MCP tools: `relay_mem_init`, `relay_mem_status`, `relay_mem_recall`, `relay_mem_save`, `relay_mem_supersede`.

## 11. Updates

- Check/update the `relay` CLI binary (and auto-refresh installed skills): `relay update`
- Check skill status across all 25 harnesses: `relay skills status`
- Refresh installed skills only: `relay skills update`
