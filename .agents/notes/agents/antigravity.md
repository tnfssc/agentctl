---
name: antigravity
description: How agentctl routes the Antigravity CLI (agy) to a proxy, why it needs a launcher, and agy facts that shaped it (verified 2026-12-14, agy 1.5.30)
---

Decided 2026-12-14 with the user: agy is a routed agent started through `agentctl agy`, an exception to
`switching/edit-configs-not-shims` forced by agy.

- agy takes a custom endpoint only from its environment. Documented path: `modelProvider: "gemini"` in
  `~/.gemini/antigravity-cli/settings.json` + `GEMINI_API_KEY` + `GOOGLE_GEMINI_BASE_URL`; with that setting but no
  key, plain `agy` refuses to start, so it can't live in the file. No key command, no `env` block in settings.
- Used instead: the enterprise LLM gateway env, `AGY_LLM_GATEWAY_URL` (no `/v1beta`), `AGY_LLM_GATEWAY_API_KEY` (sent
  as a bearer token, which CLIProxyAPI accepts) and `AGY_LLM_GATEWAY_MODELS` (comma list; replaces the catalog, first
  is the default; without it agy lists the proxy's `/v1beta/models`, Claude included). It skips Google sign-in, works
  in the TUI, `-p` and `agy acp` alike, and ignores settings.json's auth. Undocumented: re-check after agy updates.
  agy refuses a plain-http gateway that isn't on loopback, so `use agy` refuses those proxies too.
- Rejected: `customModelsConfig` (`gemini-api://models/<id>`; a host in the URL breaks the request path) works in the
  TUI but `agy acp` ignores it and lists only Gemini, and a saved `model` for a custom model fails to resolve.
- CLIProxyAPI translates Gemini-format requests to any provider: GPT models with tool calls work through agy.
- Route = agentctl's own `agy.json` (`{proxy, models}`, models already filtered by `app.UsableModels`). `agentctl
  agy` (DisableFlagParsing) execs the real agy with the gateway env; it skips agentctl's launcher on PATH and falls
  back to `~/.local/bin/agy`, the installer's default.
- T3 Code runs Antigravity itself as `<binaryPath> acp --gemini-dir <profile> --app-data-dir antigravity-acp`, with
  the instance's own env (it strips GEMINI_API_KEY and friends, not AGY_LLM_GATEWAY_*). `agentctl t3 antigravity on`
  writes `<config>/bin/agy` (`exec agentctl agy "$@"`) and sets `providerInstances.antigravity.config.binaryPath` in
  T3's `userdata/settings.json` (creating the instance if missing); state remembers what off restores. T3 watches
  that file. Verified by spawning the launcher the way T3 does (ACP initialize, session/new, set_model, prompt), not
  through a live T3 server.
- Updates: `agy update`; the newest version is in the installer's manifest
  `.../manifests/<os>_<arch>.json` (`version`), not npm.
