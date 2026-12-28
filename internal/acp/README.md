# `internal/acp`

The Agent Client Protocol adapter over the agent's Go API. It is the server side: it lets clients (the leader, an editor over stdio) talk to the agent. It is not `internal/providers/acp`, which is the client side and runs other coding agents as subprocess providers. ACP plus the `_ask/*` methods is the only protocol between the agent process and anything outside it. Inside the process, packages call each other as Go code.

## What belongs here

- The implementation of the ACP `Agent` interface on top of the `agent` Go API (`agent.go`): `Adapter`, its `Config` callbacks and the connection binding
- The session host (`host.go`): one Agent and one ordered writer for each session, and the write barrier that holds a prompt result until the settled event is written
- The mapping from internal events to `session/update` notifications and the follow subscriptions (`updates.go`)
- `_meta` fields for Ask-only data such as `seq`, `epoch` and `runId` (`meta.go`)
- `session/load` (`load.go`): `initialize` advertises `loadSession`. The `Factory` opens the stored session (it takes the write lock), the adapter writes the history as `session/update` frames (`historyUpdates`: user text and images, assistant text and thinking, each tool call with the status of its result and then the result; seed, notice and non-message entries are left out), and then it answers. The frames come before the answer, in log order. A write error fails the connection; any other failure after the open closes the session again, so its lock is free for the next try.
- `session/close` disposes one session through `Session.Close`: the run stops, background jobs end and the host forgets the session. `initialize` advertises `sessionCapabilities.close`. A routed close needs the current driver generation (`agent.go`).
- The `_ask/*` method handlers: state, models, controls, steer and follow-up, usage, skills; compact, fork and tree answer "unsupported" (`ask_methods.go`)
- The leader-only provider method handlers and the `ProviderSetup` interface (`provider_methods.go`)
- The project trust method handlers, the `TrustSetup` interface and the per-session trust override (`trust_methods.go`) and the per-session flags of `session/new` (`session_options.go`)
- The one error mapper (`errors.go`)
- The stdio server for `ask acp` (`stdio.go`)
- The route context of the shared leader link: parsing, the driver generation guard, `take` and the quiesce check (`route.go`, `host.go`)
- The stdio guards `wire.go`: `CheckedWriter` turns a lost write into a connection failure, and `LineLimitReader` caps one inbound frame before the SDK scanner buffers it

## What does not belong here

| Code | Put it in |
|---|---|
| Frame, method and `_meta` type definitions | `pkg/protocol` |
| The agent loop | `internal/agent` |
| Subprocess agents as providers | `internal/providers/acp` |
| Socket routing | `internal/leader` |

## Main interfaces

- Implements the ACP `Agent` interface from the ACP Go SDK

## File names

`agent.go`, `host.go`, `updates.go`, `meta.go`, `ask_methods.go`, `provider_methods.go`, `trust_methods.go`, `session_options.go`, `load.go`, `errors.go`, `stdio.go`, `wire.go`, `route.go`

## Imports

- Allowed: `agent`, `sessions`, `bus`, `providers` (model types and `Ref` only), `tools` (tests only), `pkg/protocol`, the ACP Go SDK (`github.com/coder/acp-go-sdk` v0.13.5, stable schema 0.13.5, ACP wire v1; the repository holds a copy with one patch, see below)
- Denied: `internal/leader`; `internal/gateway`, `internal/http`, `internal/channels/<vendor>`; `internal/config`

## The SDK copy

`go.mod` replaces `github.com/coder/acp-go-sdk` with `third_party/acp-go-sdk`: upstream v0.13.5 with one change. The scanner of the SDK stops a line at 10 MiB. The leader carries messages of up to 64 MiB, so the copy raises the limit to 65 MiB plus one byte. [PATCH.txt](../../third_party/acp-go-sdk/PATCH.txt) records the source, the licence (Apache-2.0), the change and the steps to update it. `TestSDKAcceptsLeaderLineLimit` fails if the patch is lost. The conformance tests still pin the version and the schema hashes. `ask acp` keeps its own 8 MiB input guard.

## SDK contract limits

The conformance tests in `conformance_test.go` pin the SDK and its schema, and record these limits. The report is [conformance-261007-h13a-sdk.md](../../plans/reports/conformance-261007-h13a-sdk.md).

- Wrap the SDK output in `CheckedWriter` and the input in `LineLimitReader`. The SDK ignores short writes and discards the error of a response write.
- Do not block in a notification handler: `session/cancel` is queued behind it. `$/cancel_request` and requests are not.
- Map every error before it returns. The SDK puts the text of an unmapped error into the error data.
- Send Ask counters as decimal strings. Typed `_meta` decodes numbers as float64. Extension params are raw JSON and stay exact.
- `usage_update` is not in the stable schema. Report usage with `_ask/session/usage`.

## Adapter contract

- Dependencies from the application come as function fields of `Config` (`Authenticate`, `Models`, `FindModel`, `ModelAuth`, `NotInConfig`). The package never imports `auth`, `app` or `config`. A callback error is shown as "not signed in"; its text never leaves.
- `Bind(conn, checkedWriter, out)` connects the SDK connection. The adapter learns from the checked writer when a follow result is on the wire, and it closes `out` when the output fails. The owner of the writer calls `Fail` from the failure hook of the writer and `CloseOutput` on a signal path.
- Every error goes through `requestError`: a fixed text for each kind from `pkg/protocol` and the kind in the error data. Only a short failure code of a model request is added to the text.
- `session/prompt` and `_ask/session/continue` return after the run settled and every update of the run was written. A request that the Agent refuses (busy, disposed, empty log) returns at once and never waits for the events of another run.
- The answer of `session/prompt` names the reason of the last cycle of the run in `_meta["ask.dev/stop"]` as `{"reason": "<cycle reason>"}`, and the answer of `_ask/session/continue` names it in `reason`. A run with no cycle has neither. The cycle reasons `tool-loop` and `continuation-limit` give the ACP stop reason `max_turn_requests`.
- `session/cancel` calls `Agent.Abort`. A cancelled request (`$/cancel_request`, or a second prompt on the same session) does not stop a run and does not release the write barrier. The run ends by `session/cancel` only, and a started tool body drains without a time limit.
- While a reset runs, steer and follow-up answer busy and admission stays closed until the held events are queued, so every event carries the epoch it belongs to and leaves in Agent order.
- A call binds only its own run: the Agent reports the run ID of the call through `agent.WithRunStart` before any event of that run, so a run that a notice or a queued input started is never taken for the call. A `session/cancel` that comes after admission but before the run exists is kept and stops the call's run when it starts. A prompt waits up to 250 ms for an Agent that is busy with work it does not own (a queue_update delivery, a notice run, or a run that a queued input started), on the idle signal and without polling; a longer run still gives busy.
- Repeating `_ask/session/unfollow` succeeds after the subscription has ended. A subscription of another session gives `unknown_subscription`.
- A model request that fails gives a failure frame after its updates: `no_api_key` for an AUTH failure, `config` (text `model configuration changed; choose the model again`) for a `MODEL_CONFIG` failure, `context_overflow` (a fixed text) for a `CONTEXT_WINDOW_EXCEEDED` failure, an explicit or a silent overflow, `internal` with the failure code for any other.
- `Config.NotInConfig` reports a session row that the user models.json made and no longer has. `_ask/session/models` marks that row `notInConfig` (and not `notInAccount`); when the list has a row with the same id, that row carries the mark, and choosing it again with `setModel` takes the new row.
- Model names are `provider/id@api`, split by `providers.ParseRef`. Two catalog rows can share provider and id, so a name without `@api` that matches both is refused.
- An explicit follow keeps its own follower. The result holds the cut (snapshot, open stream baseline, cursor) and `head`, the last event that was published when the follow was answered. A resumed follow keeps the cursor of the client, so the events above the cursor up to `head` are a replay of what the client missed. Events above the cut leave only after the result is on the wire. A follower that falls behind, or meets an event over the ring size limit, ends with `_ask/session/resync`; the client follows again and nothing is sent twice.
- Standard `session/update` frames are written by the session writer, so an explicit follow does not duplicate them.
The writer waits for each active subscription to write through the same event sequence, or to end with detach/resync, before it advances the prompt barrier.
- Usage rows come from the committed `AttemptSettled` entries of the session log. A row has the outcome, the usage and `costUnknown`, never the failure text. `_ask/session/usage` also returns the totals of `sessions.FoldUsage` (`total`, `complete`, `costComplete`) with the context estimate and the window of the current model (`contextTokens`, `contextWindow`). The adapter adds nothing up itself.
- Follow entries leave out request deltas and system snapshots.
- A follower gets Agent events as the Agent publishes them. Those events, and the message entries of a snapshot, hold the cleaned failure text of a model request, as the headless JSON stream does. The adapter does not rewrite them. Any redaction for a wider audience belongs to the stdio and gateway composition.

## Provider methods

- `_ask/providers/list`, `api_key`, `login/start`, `login/input`, `login/wait`, `login/cancel`, `logout` and the router-only `release_client` are served only when the link has `RequireRoute` and `Config.ProviderSetup` is set. Only the leader composition sets both. Any other link, `ask acp` and the in-process link included, answers `unsupported` whatever `_meta` holds, so an editor can never reach a secret.
- The route client id is the owner of a sign-in. The adapter imports no credential code: `ProviderSetup` is the seam, with `pkg/protocol` shapes and the sentinels `ErrProviderBusy`, `ErrLoginNotFound`, `ErrLoginState` and `ErrLoginMethod`. Every error reaches the wire as a fixed kind and text.
- `login/wait` blocks on the request context. A cancel of the request ends the wait with `cancelled`; the sign-in itself goes on.
- `Adapter.ProvidersChanged` is the change callback: for a removal it clears the model of each live session whose provider is no longer usable (a running session clears when its run ends), then sends `_ask/providers/changed`. `logout` with a `sessionId` reports `clearedModel` and `clearPending` for that session.

## Models, no model and the default

- A session can have no model. `_ask/session/state` has an empty `modelId` and `get_available_models` an empty `current`. A prompt, continue, steer or follow-up answers `no_model` before any run starts.
- `get_available_models` takes `usableOnly`. A host with provider setup keeps rows of usable providers and echoes the flag; a host without provider setup gives the full list and no echo. It names the saved default in `default`.
- `set_model` with `saveDefault` stores the choice through `Config.SaveDefault` with the settings scope of the session (its cwd and its trust) and answers `defaultSaved`. A refused save gives the reason in `defaultNotSaved`: `shadowed` (the trusted project settings set another `defaultModel`), `unsafe_file` (the user file is not safe or not valid), or `failed`. A failed save never undoes the switch. A call without the flag saves nothing.
- `_ask/session/state` carries `modelFallback` while a session still runs on the model that replaced an unusable saved default (`Config.StartFallback`).
- `Config.StartModel` gives the model start of a new session once (`ModelStart`): the raw scope entries (`--models`, else the `enabledModels` setting) and the requested thinking level that the start model dropped because it has no thinking. `_ask/session/state` reports the dropped level in `levelDropped` (its own field, never in `diagnostics`) until the model changes, as `modelFallback`.
- `get_available_models` fills `scope`: the adapter expands the scope entries of the session with `providers.ExpandScope` against the rows of the same call, in entry order, each row once, with the level of its entry. A host with provider setup keeps only the rows of usable providers. An empty `scope` means no scope; the client then cycles the rows of `models`. `diagnostics` holds the problems of the user models.json of that list (`Config.ModelProblems`).
- `set_model` takes an optional `thinkingLevel`. The adapter sets the model and then the level in the same call, under the one session guard, and answers the level that the new model allows. A level that is not a level word answers `invalid_params` and changes nothing. The level words are `default` and the levels from `off` to `max`. `default` removes the chosen level with no clamp; `_ask/session/state`, `set_model` and `set_thinking` answer `default` when no level is chosen. The model id stays the exact `provider/id@api` name.

## Project trust

- `session/new` takes the override `_meta["ask.dev/trust"]` (`protocol.ACPTrustMetaKey`): `"approve"` or `"deny"` for this session only. Another value answers `invalid_params`. The host saves nothing for it. It passes the override to the `Factory` in `SessionRequest.Trust`. The composition decides the trust of the cwd, loads the settings layers and builds the agent.
- `session/new` also takes `_meta["ask.dev/session"]` (`protocol.ACPSessionOptionsMetaKey`), one object of per-session flags (`protocol.ACPSessionOptions`: `systemPrompt`, `appendSystemPrompt`, `tools`, `noTools`, `model`, `thinking`, `models`, `noSession`). Unknown fields are ignored. A value that is not an object, a field of the wrong type, prompt text over `protocol.ACPSessionPromptMaxBytes` in total, a tool name outside `^[a-z][a-z0-9_]*$`, a `model` or a `models` entry over `protocol.ACPSessionModelMaxBytes` (256), more than `protocol.ACPSessionModelsMax` (64) `models` entries, or a `thinking` that is not a level word answers `invalid_params` with a fixed text. The adapter does not resolve the model patterns: the `Factory` does, against its model list, and a pattern that does not resolve fails the start with `invalid_params` and the resolver text. The adapter passes the value to the `Factory` in `SessionRequest.Flags`. When the flags are not the zero value and the `Factory` succeeded, the result `_meta` carries `ask.dev/session: true`, and when the request had a model option it also carries `ask.dev/appliedOptions` (`protocol.ACPAppliedOptions`: the `model`, `thinking` and `models` of the request). An older host sends neither; a client that sent a model option fails the start without the echo. A `Factory` rejects a failure that the client caused (for example an unknown tool name) with `acp.InvalidParams(detail)`; any other error text is never sent. `session/load` reads the same `_meta` keys. `noSession` keeps the session in memory (the `Factory` makes no file), and `noSession` on a load answers `invalid_params`: a stored session cannot be loaded without saving.
- `Config.StartTrust` gives the trust decision (`trusted`, `source`), the settings diagnostics and the effective `thinkingFold` of a new session once. `_ask/session/state` reports them in the optional fields `trust`, `diagnostics` and `thinkingFold`.
- `Config.StartSkills` gives the skills of a new session once (name, description, path, scope, whether the model can invoke it). `_ask/session/skills` reports them, so a client can offer `/skill:<name>`. The skills are fixed at the start of the session; a host without `StartSkills` answers an empty list. The adapter never reads a skill file and never expands `/skill:<name>`: the Agent does that through `Config.RewriteInput` (see `internal/app`), so the prompt, steer and follow-up calls carry the text as the user typed it.
- `_ask/trust/state` and `_ask/trust/set` name no session. They need `Config.TrustSetup`; without it both answer `unsupported`. The leader and the in-process TUI link set it (`app.ACPParams.TrustRequests`); `ask acp` does not, because an editor link has no trust question. A route is not needed on a link without routes, and the leader link needs one.
- Both methods need an absolute `cwd`. `_ask/trust/set` takes `target` (`folder` or `parent`) and `decision` (`trust`, `distrust` or `clear`) and returns the new state. A trust store that cannot be changed answers `invalid_state` with the fixed warning text and the path of the store. A change applies to the next session.
- `ask acp --approve` or `--no-approve` sets a process-wide override (`app.ACPParams.TrustOverride`). The override of one session wins over it.

## Leader link

The shared host behind `ask leader` uses the same `Adapter` with `Config.RequireRoute` set. `internal/app` builds the byte link; `internal/leader` is the router on the other end and never imports this package.

- **Route context.** Every call on the link carries `_meta["ask.dev/route"]` (client, the session that the router checked, driver generation as decimal text, live-driver flag, driver capabilities). The host refuses a call whose own session id differs from the route, and on the leader link a call without the session in the route. `route.go` reads it for standard calls and for `_ask` calls (checked once in `HandleExtensionMethod`). A route that is present but not valid is refused on every link, so it never falls back to the editor path. The editor link has no route and no generation check, and its results carry no `_meta`.
- **Driver generation.** The host is the only place that changes it. A session starts at generation 1. `Session.guard` checks the generation at admission and counts the change as in flight.
A separate session commit lock checks it again and orders the actual mutation against `take`, including cancel.
Prompt and continue check at Agent run admission, and set model checks after model/auth readiness.
The commit lock is released before the run or tool drain; Agent listeners never acquire it.
`session/cancel` is dropped when its generation is old.
`_ask/session/take` commits under the same lock and returns the new generation: with a live driver it needs an idle session (otherwise `busy`), without one it works at any time and the run goes on.
- **Load session.** `Host.LoadSessionWith` makes the session under the stored id and refuses an id that this host runs (`ErrSessionInUse`). The `Factory` fails with `ErrSessionInUse` when another process holds the lock, with `ErrUnknownSession` when the folder has no such session, and with `InvalidState(detail)` for a newer or unreadable file. Each answers with a fixed text and never with a path. `session_in_use` has its own kind and code (`protocol.ACPErrSessionInUse`); its text names the cause and the way out. A load of a live session joins it only on the leader link: the router names the session with a driver generation in the route context, the history goes to the calling client only (the frames name the client in `ask.dev/route`), and no second writer opens. A join leaves the driver, the model and the run alone, so flags of the call do not apply. The id of a log that a live session writes after a reset (`_ask/session/reset`, the TUI `/new`) joins that session too, and the result `_meta["ask.dev/sessionId"]` names it. A load on any other link of a live session answers `session_in_use`. Live output of a run that is active during a join can interleave with the history frames.
- **New session.** With a route, `session/new` stores the capabilities of the creator and returns the generation in the result `_meta` for the router.
- **Idle.** `Adapter.QuiesceIfIdle` closes admission of new sessions and new changes, only when no session is being built, no authentication check is active, no run is active, no input is queued and no change is in flight. It holds the admission lock while it looks for work, so no work is admitted during the check, and a false answer leaves the host exactly as it was. `ActiveRuns` counts the sessions that are not idle. `Adapter.Session` gives the composition a live session.
- A client that leaves does not call `Adapter.Fail` or `Adapter.Close`.
The router calls the provider host to release that client's pending sign-ins; see [Provider methods](#provider-methods).

## Stdio server

`ServeStdio` ([stdio.go](stdio.go)) serves one connection over a reader and a writer. `cmd/tui/acp.go` registers it as `ask acp`, before prompt and mode parsing, with the composition of `internal/app.ACPModule`. The command takes only `--approve` (`-a`) or `--no-approve` (`-na`); see [Project trust](#project-trust). There is no TCP or Unix listener.

- One framed reader owns stdin and one checked writer owns stdout. Diagnostics go to stderr only, with no raw input and no attribute (`NewQuietLogger`). An inbound frame over 8 MiB ends the connection.
- Authentication uses the credentials that `ask auth login` saved on the host, or the environment key. `authenticate` and `_ask/session/set_model` with `authMethodId` check readiness and refresh an expired native credential through the normal resolver. They never read stdin, never start a sign-in and never change a credential. A mismatch answers `no_api_key` with the text that names `ask auth`.
- Shutdown runs on end of input, on a lost output and on SIGINT, SIGTERM or SIGHUP. It closes admission, disposes the host (an ordinary cancel keeps the unbounded drain of a started tool), runs the owned cleanup (`AuthWait`) in parallel, waits for the active handlers, and then closes the output. Exit codes: 0, 1, 130, 143, 129.
- A signal closes the output first, so a blocked write ends and no prompt result can follow. A second signal returns at once with `Forced` set and the command prints that the cleanup did not drain; it never reports completed work.
- The server keeps the ID of each JSON-RPC request from the input line, including a final line without a newline, and waits until its response frame is written, so end of input never closes the output before a response. During shutdown a single output write that runs longer than `WriteStall` (default 2 s) closes the output; an ordinary tool drain is not bounded by it.
- The host never gets a success after a lost output: the failure is latched by the checked writer.
- A model failure text reaches `_ask/session/event` as the provider layer cleaned it. The stdio tests send a credential in a provider error body and check that no credential appears on any frame or on stderr.
- The SDK sets its logger when it is bound, and reads at once. The server holds the first read until the bind ends, so an input that fails at once cannot race with the logger.

Tests: `stdio_test.go` uses real pipes and Agent owners with the approved controlled tool and faulting log.
`cmd/tui/acp_e2e_test.go` drives the built binary for every public operation.
Provider and OAuth tests use an external HTTPS fixture through a CONNECT proxy and a temporary CA file.
The tests use production HTTP clients, supported host login, real retry delays, and real credential expiry.

## Rules

- One model is shared everywhere. Add a DTO or a separate type with a mapper only when the data is really different (design section 6).
- Receive dependencies and typed config through constructors. `internal/app` wires them with fx.
- Create an interface only when there is a second implementation or a test seam.
- Hooks never travel over ACP. ACP has no sync-hook concept.
- Headless mode does not use this package. It calls the `agent` Go API directly.

Design reference: [docs/ask-architecture-reference.md](../../docs/ask-architecture-reference.md)
