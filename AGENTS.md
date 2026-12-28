# AskCore

This file provides context about the project for AI assistants. Claude Code reads it through `CLAUDE.md`, which only imports this file.

## Project Overview

- **Ecosystem**: Go

## Tech Stack

Version authority is `go.mod`.

- Web Framework: echo
- Database: gorm
- API: grpc-go
- CLI: bubbletea
- Logging: zap
- Testing: gomock, testcontainers, testify, goleak, go-vcr (LLM cassettes)
- Messaging: asynq
- Observability: opentelemetry
- Validation: validator
- Code Quality: golangci-lint
- Migrations: golang-migrate
- Protobuf Tooling: buf
- Dependency Injection: fx
- ACP: `github.com/coder/acp-go-sdk` v0.13.5 (stable schema 0.13.5, wire v1); conformance evidence in `plans/reports/conformance-261007-h13a-sdk.md`
- Session ids: `github.com/bwmarrin/snowflake` (BSD-2-Clause); installed version authority is `go.mod`
- Native auth identity: `github.com/coreos/go-oidc/v3`; installed version authority is `go.mod`
- Model wire layer: `charm.land/fantasy` (see `internal/providers/fantasykit`). `go.mod` replaces it with the owner's fork `github.com/kevinle128/fantasy` (forked from `charmbracelet/fantasy`), pinned to commit `f9c19ad3b1c6`. The fork is upstream `main` at commit `ef61b44` (`v0.46.0` plus the GPT-6 reasoning fix #386) plus:
  - OpenAI Responses: replay of encrypted reasoning, message IDs, phase, and function-call item IDs; error and finish details; the echoed service tier; extra body fields; strict stream completion checks (upstream pull request #412).
  - OpenAI Responses model rules (upstream pull request #443): OpenAI reasoning families (o-series, `gpt-oss`, `codex`, `computer-use`, `gpt-5` and later) use the `developer` role and drop `temperature` and `top_p`. The ids `gpt-3*`, `gpt-4*`, `chatgpt-*`, and `*-chat` send no reasoning options. Every other id (for example `grok-*` and unknown ids) sends the reasoning effort of the caller, keeps the `system` role, and keeps `temperature` and `top_p`. A live xAI test showed that `grok-4.7` accepts `temperature` and `top_p` together with `reasoning.effort`.
  - Anthropic: tool argument numbers stay JSON numbers, also large ones.

  The upstream fixes after `v0.45.2` (jsonrepair #391, #393, #397, #398; HTTP/2 retry #395) and the revert of #367 (a failing tool reports back to the model) are now in upstream, so the fork does not carry them.

  To change the pin, review the fork commits after the current one. Remove the `replace` when upstream has all of these changes.
- Local patched copies: `third_party/acp-go-sdk` and `third_party/bubbletea` (see the `replace` lines in `go.mod`)

Some stack items are not composed in the running server yet (asynq, opentelemetry, validator, Redis cache, centrifuge). The package exists; `internal/app` does not wire it.

## Architecture

Ask (this repository) is an agent harness that runs as a local daemon or as a remote agent in the cloud. It follows the dewee package model (one package for each capability) plus the Ask import rules. Read these before you add code:

- `docs/ask-architecture-reference.md`: design, import rules, "where to put new code"
- `docs/async-task-runtime.md`: background work and its notices (task registry, `Agent.Notify`, no sleep or polling)
- `internal/README.md`: package map
- `README.md` in each package: what belongs there, file names, allowed imports. A few packages with Go code have no README yet (for example `internal/tuiclient` and some `internal/providers/*` adapters).

The users/posts demo is the reference example for a new entity (see design section 11). Front-end and web UI for chat and control are out of scope. One exception is planned: a read-only local monitoring dashboard ("Watch it think"). The daemon would serve it as embedded static files, bound to localhost with a token, and it would only read the harness event stream. It is not built yet. The WebSocket endpoint and the daemon as an ACP client of the leader are also design targets, not code.

## Project Structure

```
AskCore/
├── cmd/
│   ├── server/            # Daemon: HTTP + gRPC today; `-migrate` applies migrations and exits
│   └── tui/               # `ask` binary: TUI, headless `ask -p`, `ask auth`, `ask models`, `ask settings`, `ask acp`, `ask leader`, `ask connect`, `ask version`. See docs section 7.3
├── internal/              # Package map: internal/README.md (the owner)
│   ├── app/               # Composition root (fx)
│   ├── config/  logs/     # Config (viper) and zap logger
│   ├── gateway/           # HTTP (echo) and gRPC servers, gRPC services; methods/ for WS RPC (not built)
│   ├── http/              # REST handlers (import alias httpapi)
│   ├── agent/ pipeline/ sessions/ bus/ workspace/    # Runtime core (implemented; sessions = typed log, codec, ids; workspace in part: project root, gated files, trust decision)
│   ├── tasks/             # Per-Agent async task registry; completions wake the agent by push (docs/async-task-runtime.md)
│   ├── scheduler/ cron/                              # Runtime core (scaffold)
│   ├── auth/ settings/ providers/ tools/ sandbox/ jobs/   # Capabilities (implemented); sandbox = process runner, jobs = per-session job table; settings = user and project settings files and trust.json bytes
│   ├── acp/ leader/       # Process model: ACP adapter, local router
│   ├── tui/ tuiclient/ tuiext/   # Terminal UI, its client implementation, extension host (tuiext is a scaffold)
│   ├── skills/ bootstrap/    # Capabilities (implemented): SKILL.md metadata loader; AGENTS.md/CLAUDE.md and SYSTEM.md loaders
│   ├── mcp/ memory/ hooks/ permissions/ crypto/ channels/ tracing/   # Scaffold or parked
│   ├── store/             # Models + store interfaces; gormstore/ = GORM implementation; jsonlstore/ = session log files; storetest/ = session-store contract suites
│   ├── migrations/        # Migration runner
│   └── cache/ messaging/ realtime/ validation/ testsupport/
├── migrations/            # SQL files (SQLite), embedded into the binary
├── pkg/protocol/          # Wire contract
├── pkg/askui/             # Public UI author API (scaffold)
├── proto/                 # gRPC definitions and bindings
├── third_party/           # Patched copies of acp-go-sdk and bubbletea
├── e2e/tui/               # Independent terminal E2E runner
├── .claude/skills/        # Project skills (verify-ask and verify-tool-outcomes are links to .omp/skills/)
└── docs/  plans/
```

## TUI extension boundary

Before adding TUI components or UI extensions, read [docs/tui-architecture.md](docs/tui-architecture.md) and the owning package README.
Keep terminal rendering in `internal/tui`, the `tui.Client` implementation in `internal/tuiclient`, client-local UI child lifecycle in `internal/tuiext`, public UI author APIs in `pkg/askui`, and shared wire data in `pkg/protocol`. `internal/tuiext` and `pkg/askui` are scaffolds today.
Do not expose internal or Bubble Tea types in the public UI SDK.
For TUI design files, follow the skill `.claude/skills/ask-tui-design`.

## Documentation

- `docs/README.md` is the index of all documents and says who each one is for.
- `docs/reference/` is generated from code (built-in tools and providers). Do not edit it by hand. After a change to a tool or the provider catalog, run `ASK_UPDATE_DOCS=1 go test -run '^TestReferenceDocs$' ./cmd/tui`. The test fails when the files drift.
- `docs/cli.md` is hand-written. Update it when a subcommand, flag, environment variable, exit code, or TUI command changes.
- Every user-visible change adds one line under `[Unreleased]` in `CHANGELOG.md`.
- After a feature, run the `ask-docs-sync` skill (`.claude/skills/ask-docs-sync`). It updates the owning docs and the changelog.
- Write docs in ASD-STE100 Simplified Technical English. See `CONTRIBUTING.md`.
- CI (`.github/workflows/ci.yml`, GitHub-hosted `ubuntu-latest`) runs `go vet`, `go test` (including the drift test), and lint on every pull request and push to `master`.

## Common Commands

- `go mod tidy` - Install dependencies
- `go run ./cmd/server` - Start the server (applies pending migrations first)
- `go run ./cmd/server -migrate` - Apply migrations and exit
- `go test ./...` - Run tests
- `go vet ./...` - Run static analysis
- `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint run ./...` - Lint, including the depguard import rules
- `go fmt ./...` - Format code
- `go run github.com/bufbuild/buf/cmd/buf generate` - Regenerate protobuf code after a `.proto` change
- `ASK_RECORD=1 go test -run '^TestX$' ./cmd/tui` - Re-record the LLM cassette of one test. `ASK_CAPTURE=<dir> ask -p ...` records a real run to a cassette. See `docs/testing-llm-cassettes.md`
- `python3 e2e/tui/run.py` - Run terminal E2E checks of the built `ask` on real terminal engines (Alacritty, Ghostty); follow [setup and results](e2e/tui/README.md). `--backend` selects an engine and `--case` selects cases.
  Keep this runner outside the production Go module.
  Headless terminal results do not certify Terminal.app, iTerm2, or kitty.
- `python3 e2e/tui/real_provider_scenarios.py acceptance` - By hand only: the provider-setup run of the built `ask` against real providers (`OPENAI_API_KEY` in the environment, a copy of an OAuth home, one short prompt). The runner removes every credential variable from the child and scans its output for key values. See `e2e/tui/README.md`
- `verify-ask` skill (`.omp/skills/verify-ask`) - Drive the built `ask` as a user does and keep the proof, before you say that a change works. A new user-visible behavior gets an entry in its feature map. `verify-tool-outcomes` model-checks the tool batch; run it when a change touches a file in its Coverage table.
- `FSFAULT_ENGINE=docker internal/testsupport/fsfault/run-tests.sh` - Run optional Linux filesystem fault tests; follow the [fixture setup](internal/testsupport/README.md#filesystem-fault-tests).

### The `ask` binary

The leader flows need a binary named `ask`. A client starts the leader from a binary named `ask` that is next to the caller or on the `PATH` (`internal/leader/spawn.go`). `go run ./cmd/tui` makes a binary named `tui`, so the TUI falls back to the in-process agent and `/providers` is refused. Build a named binary for the TUI, `connect`, and `leader`: `go build -o ask ./cmd/tui`. `ask -p`, `ask auth`, `ask models`, `ask settings`, `ask version`, and `ask acp` need no leader and work with `go run ./cmd/tui`. The full CLI reference is `docs/cli.md`.

- `ask` (no arguments, on a terminal) - Open the full-screen TUI on the alternate screen. It connects to the local leader and starts one when none runs. Only when that connect fails at startup does it run an agent in process. The screen does not show the difference: `/providers` answers `Needs the leader; this session runs in process.` and `ask leader status` reports `no leader is running`. With no usable provider the session has no model: use `/providers` to sign in. Keys, folding, mouse, `/copy`, and `TEA_TRACE` are in `internal/tui/README.md` and `docs/cli.md`.
- `ask models refresh [--provider P]` - Read the model lists of the signed-in accounts and the models.dev metadata now, and write `<ASK_HOME>/model-cache.json`. It starts no leader and no database, and `ASK_DISABLE_MODEL_REFRESH` does not stop it. It prints one `<provider>  <n> models  <known|unknown|no credential>` line for each provider and one `metadata  <updated|not modified|failed>` line. Exit codes: 0 done (also with an `unknown` provider), 1 usage or local error such as a cache write that fails, 130, 143, 129.
- `ask acp` (`go run ./cmd/tui acp`) - Serve ACP v1 over stdio. One Agent per session.
  It dispatches before prompt and mode parsing. It takes only `--approve` (`-a`) or `--no-approve` (`-na`), which apply to every session of the process, and `--offline`. It takes none of the prompt, tool, and model flags; a client sends them per session in `_meta["ask.dev/session"]`.
  It uses `internal/app.ACPModule` with the shared native auth composition: no listener, no database, no leader, and no credential input on the protocol connection.
  It saves each session as a file under `<ASK_HOME>/sessions` and serves `session/load` (`loadSession` in `initialize`); `noSession` in `_meta["ask.dev/session"]` keeps one session out of the store. A session held by another process answers `session_in_use`.
  Sign in on the host with `ask auth login`; `authenticate` only checks readiness. It serves no provider-setup methods, and `faux` needs `ASK_FAUX=1`.
  Exit codes: 0 input ended, 1 error or lost output, 130 SIGINT, 143 SIGTERM, 129 SIGHUP. See [the ACP owner](internal/acp/README.md#stdio-server).
- `ask settings show [--json]` - Print the trust decision of the cwd, each settings key with its value and layer (`default`, `user`, `project`), each settings problem, the state of the user `models.json`, the key source of each provider (never the key), the context files (`AGENTS.md`, `CLAUDE.md`) with their size and skip reason, and the skills that did not load. It reads files only, starts no leader and no database, and never reads an untrusted project settings file. Exit codes: 0 done, 1 usage or read error, 130, 143, 129.
- Project settings and trust: `<project>/.ask/settings.json` loads only after a trust decision for the canonical cwd, and it overrides `<ASK_HOME>/settings.json` except for `defaultProjectTrust` and the deny list. The project `SYSTEM.md`, `APPEND_SYSTEM.md`, and skill folders also need that decision. The leader owns `<ASK_HOME>/trust.json`. `AGENTS.md` and `CLAUDE.md` are not gated: they load as an escaped user-role seed message, and the limits are 1 MiB for a file and 64 KiB in total. `ask`, `ask -p`, and `ask acp` take `--approve`/`-a` and `--no-approve`/`-na`; the TUI asks at session start and has `/trust`. See [Project trust](docs/cli.md#project-trust) and [Prompt, context files, skills, and tools](docs/cli.md#prompt-context-files-skills-and-tools).
- `ask leader` - Run the local leader: one agent for all local clients on `<ASK_HOME>/leader.sock`, owner only.
  `ask leader status|list|stop` never start a leader. Clients start it on demand through `leader.ConnectOrSpawn`.
  A client of a newer build replaces an older leader that a client started, also when it is busy (its sessions and background jobs end). For `go run` builds the binary written last wins unless its bytes are the same. On Linux a leader that holds the lock without a socket is stopped.
  The leader keeps a session, and its write lock, after the TUI quits, so `ask -p -c` on that session fails until `ask leader stop`.
  See [the leader owner](internal/leader/README.md).
- `ask connect` - Line-oriented leader client (`ask connect --help`). It starts the leader when none runs and never falls back to an agent of its own.
- `ask version --json` - Build, protocol versions and `commitTime` (or `devStamp` for a build without a VCS stamp) on one line; a client reads it before it starts a leader from that binary.
- `ask -p "hello"` - Run a headless prompt in process and print the reply.
  Every run saves its session as `<ASK_HOME>/sessions/<encoded-cwd>/<id>.jsonl` (id: snowflake decimal string; Unix only, one `flock` writer for each session). `-c`/`--continue` continues the newest session of the folder that has an assistant reply (with none, it starts a new session), `--session <id>` one session, and `--no-session` saves nothing; the TUI takes the same flags. A continued session starts on the logged model and level unless `--model` is given. `--mode json` writes a `session` record first. A write error stops the run, so a read-only `ASK_HOME` fails unless `--no-session`. See [Sessions](docs/cli.md#sessions) and [ADR 0006](docs/adr/0006-session-logs-as-jsonl-files.md).
  `--mode json` writes each agent event as one JSON line instead.
  `--system-prompt <text|file>`, `--append-system-prompt <text|file>`, `-t/--tools <names>`, and `-nt/--no-tools` set the system prompt and the built-in tools of one run. The TUI sends them to a leader or an in-process agent in `_meta["ask.dev/session"]`. The `defaultTools` setting is the saved tool selection. See [docs/cli.md](docs/cli.md#prompt-context-files-skills-and-tools).
  `faux` is the default provider (no `ASK_FAUX` needed), a scripted demo: `echo <text>` calls the echo tool, `fail <text>` ends in an assistant error, anything else is said back. `ASK_FAUX_TPS` paces it in tokens per second. `--provider` also takes `alibaba-token-plan`, `anthropic`, `openai`, `xai`, and the providers of `<ASK_HOME>/models.json`.
  `--model` takes a pattern `[provider/]id[@api][:level]`; a bare id resolves across providers. `--models` (and the `enabledModels` setting) gives the start model and the TUI cycle list (`ctrl+p`). `--offline` on `ask`, `ask acp`, and `ask leader` equals `ASK_DISABLE_MODEL_REFRESH=1`. The user `models.json` adds providers and models; Ask reads no project `.ask/models.json`. See [docs/cli.md](docs/cli.md#modelsjson).
  Use [native auth and headless guidance](README.md#native-auth-and-headless-prompts) for provider login, host selection, and local logout.
  Auth and headless composition must not start a database or leader.
  Reuse `internal/app.NewNativeAuth` and `BindAuth`; do not add a command-specific auth service.
  Keep the private auth HTTP client outside inference capture.
  Every agent (print mode, leader, `ask acp`, in-process TUI) has the built-in tools `read`, `write`, `edit`, `ls`, `grep` (needs `rg`), `find`, `bash`, `job_output`, `job_kill`, `job_list`, and `monitor`, plus the demo tool `echo`; see `docs/reference/tools.md` and `internal/tools/README.md`. A `bash` call that runs past its wait budget (default 120 s, maximum 600 s) continues as a background job, and a finished job sends the model a `<system-reminder>` notice. A `bash` job with no output for 5 minutes (`ASK_BG_STALL_MS`) sends a stall notice and runs on; the leader, `ask acp`, and the in-process TUI stop a `bash` job after 2 hours (`ASK_BG_LIMIT_MS`) and keep the timeouts of monitors. A job belongs to the conversation that started it: after a conversation reset the old jobs run on, hidden, and their notices are dropped. Background jobs end when the session ends. `ask -p` does not stop them after the last reply: it waits for them, prints the reply of each run that a notice starts, and stops the jobs that still run only when it exits. In print mode a background job has a time limit (10 min by default, 2 h at most; `ASK_PRINT_BG_LIMIT_MS`), the wait has an idle cap (`ASK_PRINT_BG_WAIT_CEILING_MS`), and `--max-turns N` ends the run after N turns. `ASK_DISABLE_BACKGROUND_TASKS=1` turns background jobs off in every mode. See [print mode background work](docs/cli.md#background-work-in-print-mode). `ASK_COMMAND_GUARD=1` blocks a short list of destructive commands (`rm -rf /`, `mkfs`, a fork bomb); it is off by default and is not a security boundary.
  A session keeps all of these tools unless `-t`, `-nt`, or the `defaultTools` setting selects fewer; see [docs/cli.md](docs/cli.md#tools).
  A context overflow (the provider refuses the prompt, or the reply reports more input than the model window) ends the run with the cause `context_overflow`, with no retry. Print mode writes `Context window exceeded: ...` on stderr and exits 1. The `agent_settled` event of `--mode json` can carry a `usage` object with the session totals. See [docs/cli.md](docs/cli.md#context-overflow-and-usage-totals).
  Exit codes: 0 done, 1 error (print mode also on an assistant error, a context overflow, and a stop for repeated tool calls; `--mode json` exits 0 on all three), 130 SIGINT, 143 SIGTERM, 129 SIGHUP.

## Better Fullstack project context

`bts.jsonc` is the authority for the current Stack Graph. Its `stackParts` array owns role selection and `ownerPartId` bindings. Top-level option fields are a compatibility projection and must not become a second mutation path.

### Stack Parts, ownership, and evidence

- `backend.api:go:grpc-go`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.buildTool:go:buf`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.caching:go:redis`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.cli:go:bubbletea`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.codeQuality:go:golangci-lint`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.config:go:viper`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.jobQueue:go:asynq`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.libraries:go:fx`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.logging:go:zap`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.migrations:go:golang-migrate`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.observability:go:opentelemetry`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.orm:go:gorm`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.realtime:go:centrifuge`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.testing:go:gomock`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.testing:go:testcontainers`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.testing:go:testify`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend.validation:go:validator`. It belongs to `backend:go:echo`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `backend:go:echo`. Its generated target is `apps/server`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.
- `database:universal:sqlite`. Its generated target is `packages/db`. Evidence is `listed` with `unverified` freshness. Verification maintainer: @Marve10s.

### Installed-version authority

Use `bts.jsonc` for the generator and schema version. Use local package manifests and lockfiles for installed dependency versions. Do not assume that documentation for a newer Better Fullstack release matches this project.

### Compatibility and lifecycle safety

Run `create-better-fullstack context --json` for bounded roles, capabilities, evidence, compatibility issues, and safe next actions. Run `create-better-fullstack doctor --json` before repairing graph drift. Existing-project writes must start with a plan and use the exact review token. Use `create-better-fullstack recipes check --json` before editing recipe-owned paths or managed regions, and use recipe history plus project recovery commands to undo a reviewed operation.

User code outside an explicit Better Fullstack managed region is not generator-owned. Missing or changed managed-region hashes stop recipe planning for manual review.

<!-- <better-fullstack:recipes sha256=e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855> -->

<!-- </better-fullstack:recipes> -->


## Maintenance

Keep AGENTS.md updated when:

- Adding/removing dependencies
- Changing project structure
- Adding new features or services
- Modifying build/dev workflows
- Making a user-visible change (also add a line to CHANGELOG.md)

AI assistants should suggest updates to this file when they notice relevant changes.
