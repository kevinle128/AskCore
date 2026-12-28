# `internal/agent`

The Agent is the execution owner for one session.
It owns input delivery, lifecycle order, model recovery, tool coordination, and local observation.
Control handlers and observers must not become a second loop or writer.

## Source owners

| Responsibility | Owner |
|---|---|
| Public API, one active run, failure guard, abort, and disposal | [agent.go](agent.go), [types.go](types.go) |
| Turn stages and transitions | [loop_stage.go](loop_stage.go), [loop_run.go](loop_run.go) |
| Steering, follow-up, removal, and non-waking tool context | [queue.go](queue.go) |
| Preparation, staged input commit, and settled model attempts | [loop_stream.go](loop_stream.go), [attempt.go](attempt.go), [context_source.go](context_source.go) |
| Captured retry policy and Pi projection | [recover.go](recover.go), [retry_events.go](retry_events.go) |
| Safe request deltas and exact in-memory rebuild | [request_log.go](request_log.go) |
| Tool snapshot, body pool, exclusive barriers, and ordered outcomes | [tool_coordinator.go](tool_coordinator.go), [loop_tools.go](loop_tools.go) |
| Repair of an uncertain open turn without re-execution; closing of the turn and cycle that a dead process left open | [tool_repair.go](tool_repair.go) |
| Model and thinking entries at run start, and the selection that a resumed log holds | [selection_log.go](selection_log.go) |
| ID of the log that the Agent writes now | [log_id.go](log_id.go) |
| Cycle identity and termination reasons, the overflow cause, and the attempt settlement with its price and output marks | [lifecycle.go](lifecycle.go) |
| Reminders for repeated tool calls and the counters of the `tool-loop` stop | [repeat.go](repeat.go) |
| Ordered local listeners and posted events | [emit.go](emit.go) |
| Consistent follow snapshot, stream baseline, cursor, and epoch | [follow.go](follow.go) |
| System prompt and tool declaration changes | [systemprompt.go](systemprompt.go), [loop_tool_changes.go](loop_tool_changes.go) |
| Named system prompt sections and `SystemPrompt(PromptParts)` | [systemprompt_sections.go](systemprompt_sections.go) |
| `Config.Seed`: tagged items committed first in every fresh log, also after Reset | [seed.go](seed.go) |
| `Config.RewriteInput`: replaces the text of the first block of a human prompt, steer or follow-up before it is queued or run, for example to expand a command. The agent does not know what the rewrite means | [input_rewrite.go](input_rewrite.go) |

## Lifecycle decisions

A cycle is the work for one admitted input batch.
A durable Ask turn can contain retry attempts; the Pi event projection starts a wire turn for each attempt.
This distinction preserves the public JSON contract without making retry repeat admission.
See [protocol terminology](../../pkg/protocol/README.md).

Preparation must succeed before admitted input enters history.
A preparation failure publishes the failure tail but saves neither the staged input nor its error wrapper.
The sole-writer and safe request-record constraints are in [sessions](../sessions/README.md).
Failed attempts record safe outcome, failure, usage, and binding facts.
Their assistant content stays outside model history; visible streamed output remains visible through the Pi retry sequence.
Retry must preserve the selected credential's method, profile, and billing class.

A context overflow ends the run. The reason stage marks the turn as an overflow when the failure code is `CONTEXT_WINDOW_EXCEEDED` or when `providers.UsageOverflow` says the reported input filled the window (a silent overflow). The turn then runs no tool and the decision stage ends the run with reason `error`, code `CONTEXT_WINDOW_EXCEEDED` and cause `context_overflow`. There is no retry and no model switch. A silent overflow keeps its reply in the log and in the model history, and its attempt stays `completed`.
Each attempt is settled with `costUnknown` (the price state of the request model when it opened) and, for a failure with no usage and no streamed output, `noOutput`. `agent_settled` carries the totals of `sessions.FoldUsage`, the context estimate and the window of the current model; it has none when the log has no model attempt.

`Config.NewContext` opens a log and can fail: `New` returns its error, and `Reset` returns it and keeps the current log. The first call may return a log that holds entries already (a resumed session); each later call returns a fresh log. The owner of the log decides where it is saved; the Agent only appends to it.
When the Agent opens a log, it first closes what a dead process left open: an error result for each tool call with no result (`outcome unknown` when the log holds the intent to run it, else `not started`), the end of the turn, and the end of the cycle with the cause `interrupted`. A log that no process left open is not changed.
At the start of each run the Agent appends a model entry and a thinking entry when the selection differs from the last logged one. `LoggedSelection` reads the selection back, so the owner of a resumed session can start on the same model and level. A failed append ends the run; a writer that lost its file says so in the error.

Seed items are `protocol.CustomMessage` values that the owner supplies (context files, skill list).
They are committed first in every fresh log, in `New` and in Reset, without an input ID and without events; the first Follow snapshot holds them and the request record rebuilds them like any other message.
A seed item is skipped when the newest logged item of its `CustomType` has the same content, so a prefilled log is not seeded twice. An item whose content changed is appended after the log: the logged history stays, and the model gets the new text.
A log that holds only seed items is empty for `Continue`.
`Continue` with an empty context, or with an assistant message at the tail, runs the input that is already queued. When none is queued, the run is marked as closing, so input that arrives later starts the next run and does not wait in an idle Agent.

Input uses claims rather than delivery modes.
Steering is claimed at a turn boundary; a cycle claim also takes one follow-up.
AfterTool context uses the same staged admission path without waking an idle Agent.
Abort and disposal are separate operations because stopping current work must not always end the session.
The Agent owns one task registry ([tasks.go](tasks.go)) on a lifetime context that only disposal cancels. `Notify` is the only entry for task notices. Abort keeps tasks running and moves queued notices to the context queue. Reset stops the old tasks and refuses their late notices and events. Disposal stops and waits for every task, including the old tasks that a concurrent Reset is still closing. A wake notice sets the wake latch, so a run that ends without claiming it (failed turn, End decision, rejected admission) is followed by exactly one run; a run that claims it starts no extra run. A context notice never starts a request on its own. A wake notice that arrives after Abort of an active run, until the next human input, or on an idle Agent with no model, waits in the context queue instead of starting a run. `Config.Background` is outside work that `WaitForQuiescence` also waits for (the job table). `WithRunStart` lets a caller of `Prompt` or `Continue` learn the ID of the run it starts before any event of that run; ACP binds a call to its own run with it. A source outside the registry (the job table) uses `tasks.Port`: each run gets the port of its generation together with the registry, the tool coordinator pins both against ExecuteTool handlers, and the port's `Remove` deletes only notices. `Idle` and `WaitForQuiescence` ([idle.go](idle.go)) wait by signal and never poll. See [async task runtime](../../docs/async-task-runtime.md).

A tool body that started must finish before the run settles or disposal completes.
Drain has no time bound; a tool must cooperate with cancellation.
Repair records uncertainty rather than repeating a potentially external side effect.
See [coordinator](tool_coordinator.go), [repair](tool_repair.go), and [tool cancellation contract](../tools/types.go).

A guard watches for repeated tool calls in one conversation. Its key is the tool name and the canonical JSON arguments. The third, fifth and eighth identical call in a row give the model a system reminder after the tool results. A claimed human input clears the guard, also when admission rejects it, and Reset starts a new guard; `Continue`, task notices and tool context do not clear it. The guard also counts the steps in a row with no new pair of call and result, and the steps in a row with the same calls in any order; when the larger count is 3, 5 or 8, it sends one reminder of its own, unless the chain of identical calls gave one in that step. The result of a pair is its content and its error flag. The count of steps with no new pair is 1 at a step with a new pair. The cycle ends with reason `tool-loop` when that count reaches 10, unless the batch asked to terminate or the run was cancelled. The stop runs no `StopTurn` and sends no reminder of its step. Queued steering and one follow-up, also a wake notice, start a new cycle, and queued context items go with it. Context items alone stay queued for the next admission.

## Extension and observation boundaries

The public control surface is [pipeline.Registry](../pipeline/registry.go).
Turn stages stay private to this package.
A new control handler registers with that surface; it does not insert a second execution driver.
The application registry and each Agent registry have separate ownership.

Local listeners are synchronous and ordered; the follow path provides bounded nonblocking observation.
A listener failure must not alter the model or tool outcome.
Callbacks can queue input or abort, but must not call blocking Dispose or WaitForIdle on their own invocation.
There is no runtime goroutine guard for those blocking calls.
The lock and re-entry contract is owned by [emit.go](emit.go) and [agent.go](agent.go).
Never hold the Agent state lock while calling handlers, providers, tools, the log, or listeners.

## Package boundaries

Tool implementations belong in tools; wire adapters belong in providers.
Control contracts belong in pipeline; log types belong in sessions; replay buffering belongs in bus.
Run lanes remain the planned responsibility of scheduler.
Transport and ACP adapters wrap this typed API and must not be imported here.
`WithMutationGuard` lets an owner check and hold authority at Prompt/Continue admission or SetModel commit after readiness.
The guard runs before Agent locks, and its release runs before events or run execution.
It must not wait for a run or call Agent methods.

## File names and imports

Keep loop topics in `loop_<topic>.go` and use existing topic files for queues, recovery, repair, and publication.
Stages stay unexported and their order is owned by loop_stage.go.
Allowed imports include pipeline, providers, tools, sessions, bus, store, settings, skills, bootstrap, hooks, tracing, and workspace.
Do not import gateway, http, channel vendors, acp, leader, or config.
The [architecture import rules](../../docs/ask-architecture-reference.md#8-import-rules) and depguard own enforcement.

[Architecture](../../docs/ask-architecture-reference.md) owns package decisions.
The [conformance matrix](../../plans/261006-0933-lifecycle-event-pipeline-redesign/conformance-matrix.md) owns tested upstream differences.
