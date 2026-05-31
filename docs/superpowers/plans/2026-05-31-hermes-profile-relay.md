# Hermes Profile Relay Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a Hermes plugin that exposes a single OpenAI-compatible endpoint and routes requests to multiple Hermes profile API servers by `model`.

**Architecture:** The Go binary owns HTTP routing and optional subprocess supervision. The Hermes plugin is a thin Python CLI wrapper installed under `~/.hermes/plugins/profile-relay`, so Hermes core stays untouched and update-friendly.

**Tech Stack:** Go stdlib + YAML parser, Python stdlib, Hermes general plugin CLI registration.

---

### Task 1: Go Relay Core

**Files:**
- Create: `go.mod`
- Create: `cmd/hermes-profile-relay/main.go`
- Create: `internal/relay/config.go`
- Create: `internal/relay/server.go`
- Create: `internal/relay/supervisor.go`
- Test: `internal/relay/*_test.go`

- [ ] Implement YAML config loading from `~/.hermes/profile-relay.yaml` with `--config` override.
- [ ] Implement `start`, `status`, and `stop` commands.
- [ ] Implement `/health`, `/v1/models`, and `/v1/chat/completions`.
- [ ] Route `body.model` to `profiles[].name` and proxy streaming responses without buffering the whole body.
- [ ] Run `go test ./...`.

### Task 2: Python Plugin Wrapper

**Files:**
- Create: `plugin/profile-relay/plugin.yaml`
- Create: `plugin/profile-relay/__init__.py`
- Create: `plugin/profile-relay/relay.py`
- Test: `tests/test_relay_py.py`

- [ ] Register `hermes profile-relay` through `ctx.register_cli_command`.
- [ ] Make `relay.py` locate the Go binary via `HERMES_PROFILE_RELAY_BIN`, `bin/hermes-profile-relay`, or `PATH`.
- [ ] Forward subcommands and `--config` to the Go binary.
- [ ] Provide `install-plugin` helper behavior only through repository scripts or manual symlink, not Hermes core edits.
- [ ] Run `python3 -m unittest discover -s tests -v`.

### Task 3: Local Hermes Plugin Acceptance

**Files:**
- Modify only local config/plugin install state under `~/.hermes/plugins` and `~/.hermes/config.yaml`.

- [ ] Symlink or copy `plugin/profile-relay` into `~/.hermes/plugins/profile-relay`.
- [ ] Add `profile-relay` to `plugins.enabled` in `~/.hermes/config.yaml`.
- [ ] Run `hermes plugins list` and confirm the plugin is enabled.
- [ ] Run `hermes profile-relay status --config <temp config>` and confirm it dispatches to the Go binary.
- [ ] Run an HTTP smoke test with fake backends for `/v1/models` and `/v1/chat/completions`.
