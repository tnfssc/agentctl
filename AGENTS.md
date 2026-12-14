# agentctl

Go CLI that routes Claude Code, Codex, OpenCode (v2), Pi and the Antigravity CLI (agy) to their own login or to
CLIProxyAPI servers, and runs T3 Code, OpenCode's web server and a CLIProxyAPI server on the same machine. Module
`github.com/tnfssc/agentctl`, binary `agentctl`. Decisions and research live in `.agents/notes/`; read the notes for a
feature before changing it.

## Rules that are product decisions

- Claude models only ever run through Claude Code: other agents' model lists leave them out, and OpenCode reaches them
  only through claude-agent, which runs the real `claude`. Model classification fails safe: unknown counts as Anthropic.
- Agent configs are edited surgically and must round-trip: proxy then local restores the file byte-for-byte. Keys never
  go into agent configs; agents call `agentctl token <proxy>`. OpenCode can't run a command, so its config points at a
  0600 copy in agentctl's own `keys/` directory.
- agy is the one agent routed without editing its config: it reads a proxy only from `AGY_LLM_GATEWAY_*` env, so the
  route lives in agentctl's `agy.json` and `agentctl agy` execs agy with that env (key resolved at launch, never
  written). T3 Code reaches it through a launcher script set as its Antigravity binary path.
- Never write to a user's real `~/.claude`, `~/.codex`, `~/.config/opencode`, `~/.pi` or `~/.gemini` while
  developing (agy has no config-dir variable: point `HOME` into `.tmp/`); use `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `XDG_CONFIG_HOME`/`XDG_DATA_HOME` and `PI_CODING_AGENT_DIR` pointing into `.tmp/`
  (tests do this via `internal/testutil`). OpenCode and Pi configs are JSONC: edit them with `internal/jsonc`, never
  gjson/sjson, which match keys inside comments.
- T3 Code is managed only through the upstream `t3` CLI and the state it writes (`internal/t3`); agentctl never writes
  T3's units, plists or `service.env`. Never run `t3` or agentctl's T3 commands against the real `~/.t3` while
  developing: they install launchd/systemd services and migrate its database. Set `T3CODE_HOME` into `.tmp/` (tests
  use `testutil.T3`, a fake `t3`).
- OpenCode's web server is managed only through the upstream `opencode` CLI (`internal/ocweb`); it is not a system
  service and agentctl writes no unit for it. Run real `opencode service ...` only with `XDG_CONFIG_HOME`,
  `XDG_STATE_HOME` and `XDG_DATA_HOME` in `.tmp/` and a spare port (`opencode service set port`); tests use
  `testutil.OpenCode`, a fake `opencode`.
- agentctl owns its CLIProxyAPI install (`internal/cliproxy`): upstream has no service manager, so agentctl writes
  the launchd agent / systemd user unit and the config. Never run `agentctl cliproxy` install/start/stop against a real
  `HOME` while developing: it loads a real launchd/systemd service. Point `HOME`, `XDG_CONFIG_HOME` and
  `XDG_DATA_HOME` into `.tmp/`, put the env first so a failed build can't skip it, and fake `launchctl`/`systemctl`
  (tests use `testutil.CLIProxy`).

## Tooling

Go and golangci-lint come from `mise.toml`; run everything through mise (`mise run check`, `mise exec -- go ...`)
so the pinned Go is used. `GOTOOLCHAIN=local` is set there so Go never silently downloads another toolchain.

## Stack

Charm v2 under `charm.land/*/v2` import paths (Bubble Tea, Bubbles, Lip Gloss, fang). Never mix in the
pre-v2 `github.com/charmbracelet/<lib>` paths for libraries that share types; a v1 `lipgloss.Style` does not satisfy
a v2 API. The `charmed-*` skills in `.agents/skills` describe the pinned v2 APIs; prefer `go doc` over upstream
READMEs, which still show v1 signatures.

Commands are cobra, executed through `fang.Execute`, which already sets `SilenceUsage`/`SilenceErrors` and prints
errors styled to stderr. Commands write through `cmd.OutOrStdout()` so tests can capture them.

## UI conventions

- Styled output goes through lipgloss print functions (downsampled, dropped when piped); prompts are huh forms on
  stderr, only when stdin and stdout are terminals, otherwise commands need `--yes`.
- Styles come from `internal/tui/theme`.

## No layout shift (hard rule)

Nothing on screen may move or resize because of hover, selection, scrolling, focus, spinners, loading, status
messages, probe results or dialogs opening. Reserve space for anything that can appear (fixed-width columns, fixed
rows for messages, padded labels, scroll windows of constant height with constant-size indicators). Every UI change
must keep this; tests in `internal/tui/dash` check it.

## Dashboard

Everything the CLI can do, the dashboard can do too; a feature isn't done until both have it. Plumbing that only
agents or shells call (`token`, `completion`) and `uninstall` (the user's call) are the exceptions.

Bare `agentctl` opens a small dashboard (`internal/tui/dash`, look in `internal/tui/skin`, after voidzero.dev):
hairlines, a sidebar, a detail pane, outlined buttons, mouse click/hover/wheel via `View().OnMouse` and compositor
hit testing. Keep it simple and cheap over SSH: nothing animates except spinners while loading, an idle dashboard
schedules no frames, and SSH sessions get no hover tracking. Lip Gloss resets styles after every span, so text inside
a filled shape must carry the fill (`skin.On`).

It must work on phones over SSH. Below 80 columns or 20 rows it switches to the compact layout (`layout.go`): one page at
a time, full-screen dialogs, buttons in fixed full-width slots; below 24 rows the header is one line. 40×16 is the
minimum. List items and options are two rows tall everywhere so a finger can hit them; the layout tests run at phone
sizes and check targets (`TestTouchTargets`). Layout is still chosen from the terminal size alone.

## Verifying interactive flows by hand

Run under tmux with a script (tmux's default shell is fish, so wrap commands in `sh`), then `tmux capture-pane -p`.
Agent shells may export `NO_COLOR=1`, which the app honors; unset it when checking colors.
