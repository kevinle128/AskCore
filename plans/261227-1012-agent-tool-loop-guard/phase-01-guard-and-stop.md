---
phase: 1
title: "Guard, reminder and stop in the loop"
status: pending
priority: P1
effort: "5h"
dependencies: []
---

# Phase 1: Guard, reminder and stop in the loop

## Goal

The agent loop gives the DeepSeek repeat-tool reminders and the Ask reminder for loops that the DeepSeek chain does not see, and it ends a cycle with reason `tool-loop` after 10 steps with no new tool result, with no loss of queued input.

## Sources (read only)

- DeepSeek at `5badb15009ae1756c3afe0ae0cef1faafc290ccc` (the commit of the conformance matrix): `packages/guard/repeat-tool-reminder/src/index.ts` (texts `:70-86`, canonical key `:96-112`, preview `:125-128`, count `:196-214`, never veto `:216-231`, reset `:233-239`; all line numbers at `5badb15`), `tests/repeat-tool-reminder.spec.ts`, `packages/bundle/base/cordis.patch.yml:455-459` (thresholds `[3, 5, 8]`, preview 500), `packages/core/agent-loop/src/agent.ts:267-283` (the reset runs on the claim, before the admission decision), `agent.ts:536` and `inbox.ts:103-108` (a context of a step joins the next-step claim, together with steering), `agent.ts:359-363` (queued next-step input keeps the turn going).
- DeepSeek license: MIT, "Copyright (c) 2026 DeepSeek" (`LICENSE`). The two reminder texts are copied as they are; put the source path and this notice in a comment above them.
- Ask: `internal/agent/loop_stage.go:88-142` (steer), `:215-231` (act), `:264-314` (decide); `loop_run.go:78-100` (driver), `:218-234` (newLoop), `:315-366` (run); `queue.go:29-44` (origin), `:447-467` (addToolContext); `agent.go:519-576` (Reset, swapContext), `:661-725` (start and drive), `:727-768` (execute); `lifecycle.go:13-33` (reasons); `pkg/protocol/reminder.go` (`ReminderText`), `pkg/protocol/tool.go:104-122` (system reminder form).

## Contract

Names in this section are private to `internal/agent` unless marked.

**State.** The Agent owns one guard for the life of its conversation. A run gets the pointer through `driver`, read under `a.mu` together with the task registry (`agent.go` `execute`). Only the run goroutine uses the guard, and runs do not overlap, so the guard has no lock. `swapContext` (Reset) gives the Agent a fresh guard under `a.mu` while no run is active. A loop with no guard in its driver (the test helper `agent.Run`) makes its own.

**Call key (DeepSeek).** The tool name and the canonical arguments. Canonical arguments: decode `Arguments` into `any` with the default number type (`float64`, as `JSON.parse`), encode with `json.Encoder` and `SetEscapeHTML(false)` (Go map keys are sorted), drop the trailing newline. Nil or empty `Arguments` is `{}` (the `protocol.ToolCall` rule). Arguments that the decoder cannot read are used as raw text (DeepSeek keeps the raw string for argument JSON that it cannot parse). In Ask the arguments that reach the loop are always a JSON object: the assembler repairs broken JSON (`internal/providers/assembler.go:558-570`) and the session log refuses a call whose arguments are not an object (`pkg/protocol/content.go:151`). So the raw-text path is reached only by a number outside the `float64` range, such as `1e999`: Go refuses to decode it, while JavaScript reads it as `Infinity` and `JSON.stringify` writes `null`.

Three more details of the canonical form, checked by the Engineer through the real loop:
- Negative zero is written as `0`, as `JSON.stringify` does for `-0`, so `{"q":-0}` and `{"q":0}` are the same key (follow DeepSeek; Go keeps `-0` unless the guard changes it).
- A string escape with a lone surrogate (`"\ud800"`) decodes in Go to U+FFFD, so two strings that differ only in lone surrogates are the same key; in DeepSeek they are different keys. Accepted divergence (RT2c): JSON with lone surrogates is not valid Unicode text, and keeping it would need a decoder of Ask's own.
- The text form of the canonical arguments differs from DeepSeek, but which calls compare equal does not: Go sorts object keys by UTF-8 bytes and escapes U+2028 and U+2029; JavaScript puts integer-like keys first in numeric order, sorts the other keys by UTF-16 units and keeps U+2028 and U+2029. This changes only the argument text of the detailed reminder and its cut point. Accepted divergence (RT2d). `Namespace` and the call ID are not part of the key.

**Chain (DeepSeek).** For each call of a step, in call order: the count is the previous count plus 1 when the key equals the last key, else 1. At count 3 the gentle text. At counts 5 and 8 the detailed text with the tool name, the count and the canonical arguments. Arguments longer than 500 UTF-16 code units are cut to 500 units and followed by `… (+N more chars)`, N in UTF-16 units (DeepSeek uses JavaScript `length` and `slice`, `index.ts:125-128`). When the cut point falls between the two units of a surrogate pair, Ask cuts before the pair, because a Go string cannot hold a lone surrogate; N then counts the pair. The full canonical text is always compared. Every call that gets a result counts: a call that a control point denied, an unknown tool, invalid arguments, a failed control handler.

**Pair and no-progress count (Ask, P7).** The pair of a call is its call key plus the result payload of the call: the content blocks and `IsError`, which the model gets as `content` and `is_error` (`internal/providers/anthropic/document.go:351-367`). The model also gets `tool_use_id`, but that is the identity of the call, not its result: Ask refuses a call ID that the session used before (`internal/agent/tool_coordinator.go:194-198`, matrix row N4), so with the ID every pair would be new and the stop could never happen. The DeepSeek key leaves the ID out too (`index.ts:202` at `5badb15`: `[exec.name, canonical]`). `Details`, `Usage`, `NestedCalls` and `Timestamp` are not part of it. The guard may store a fixed-size digest of the pair (implementation detail); two different pairs must not compare equal in practice. The guard keeps the set of pairs seen since the last reset. For each step: when at least one pair is new, `n = 1`; else `n = n + 1`. A step with no tool call does not change the state.

**Same-batch count (Ask, P2).** The batch key of a step is the sorted list of the call keys of the step (a call that occurs twice occurs twice in the list). `s` is 1 at a step whose batch key differs from the batch key of the last step with tool calls, else `s + 1`. Results do not change `s`. A step with no tool call does not change it.

**Ask reminder (Ask, P2 and P3).** Let `c = max(s, n)`. When `c` is 3, 5 or 8 and the DeepSeek chain gave no reminder in this step, the guard gives one Ask reminder for the step. When `s == n == c`, the no-new-result text is used. The thresholds apply to each run of a counter since its last reset, so 3, 5 and 8 can come again after `s` or `n` starts again at 1. The DeepSeek chain keeps its own rule and can give more than one reminder in one batch (`index.ts:196-214`); only the Ask reminder is limited. At most one Ask reminder for each step; after `c` = 8 there is none (Human, "ok theo đề xuất", on the removal of the reminder at 20). The Ask reminder is not sent in a step that stops. Effect: a single repeated call gets only the DeepSeek reminders (its chain count, `s` and `n` reach 3, 5 and 8 in the same steps); a repeated batch with changing results gets the Ask reminder at `s` = 3, 5, 8 and never stops; A, B, A, B with stable results gets it at `n` = 3, 5, 8 (steps 4, 6, 9) and stops after step 11.

**Ask reminder words.** Frame the fixed text, quote the data (`ReminderText`). Two texts, chosen by the count that gave `c`:
- When `n == c` (no new result): `Repeated tool steps detected:\n- steps_without_new_result: <n>\n- last_calls: <preview>\nThe recent tool calls only repeat calls and results that you already saw. Do not repeat them. Inspect the results that you have and choose a different action, or finish the task if enough evidence has been gathered. After 10 steps without a new result, the run stops.`
- Else (`s == c`, the results change): `Repeated tool steps detected:\n- same_calls_in_a_row: <s>\n- last_calls: <preview>\nYou are repeating the same set of tool calls. Carefully analyze the latest results before calling again: if the task is not complete, try a different approach or different arguments instead of repeating the calls.`
- `<preview>` is the batch key of the step written as a JSON array of `[name, canonical arguments]` pairs, cut with the same 500-unit rule as the DeepSeek text.

**Stop (Ask).** `n >= 10` is checked at each step; it is not a stored flag.

**Reset.** At the steer stage, before `AdmitStep`, when the claimed input of the turn holds an input of `originHuman`: clear the chain, `n`, `s`, the last batch key and the set. A rejected input still resets (DeepSeek resets on the claim). Notices of tasks, AfterTool context and the reminders do not reset. `Continue` claims no input and resets nothing (DeepSeek resets only on a user-source message). Abort resets nothing; the run after an Abort starts from human input.

**Reminder message.** A `protocol.UserMessage` with one text block, built with `protocol.ReminderText`: `Frame` for the fixed DeepSeek text, `Quote` for the tool name and the argument preview. This is the Ask form of a DeepSeek context message (`pkg/protocol/tool.go:108-112`). Each reminder is an `input` with a fresh ID (`l.in.nextID()`, or `newRunID()` with no queue) and `originTool`. Make the message as other loop-made messages are made (timestamp from the loop clock if they have one).

**Delivery.** The reminders of a step (DeepSeek reminders first, then the Ask reminder) go into `l.pending` before the input that the turn boundary claims (AfterTool context, then steering), so the next request holds them after the tool results. They are delivered also when the same boundary claims human input, and also when the batch asks to terminate: then the pending reminders start one more turn, as queued next-step input does in DeepSeek (row 19 of the matrix). The order differs from DeepSeek only when an AfterTool handler adds context to an earlier call of the same step than the reminder: DeepSeek interleaves per call, Ask puts all reminders of the step first.

## Files

- Create `internal/agent/repeat.go`: the guard type, the call key, the pair digest, the batch key, the two DeepSeek texts, the two Ask texts, the constants 3, 5, 8, 500 and 10, each with its source in a comment.
- Create `internal/agent/repeat_guard_test.go` (package `agent_test`): every test of "Tests After" through the real loop with the faux provider.
- Modify `internal/agent/loop_run.go`: `driver` and `loop` get the guard; `newLoop` makes one when the driver has none.
- Modify `internal/agent/loop_stage.go`: reset in `steerStage`, observe in `actStage`, stop and delivery in `decideStage`; `turnState` keeps the reminders of the turn.
- Modify `internal/agent/lifecycle.go`: `ReasonToolLoop CycleReason = "tool-loop"`.
- Modify `internal/agent/queue.go`: add `originTool`; both `addToolContext` functions set it.
- Modify `internal/agent/agent.go`: the guard field, `New`, `execute`, `swapContext`.

No other file. None of these files has Human changes (`git status --short internal/agent` was empty on 2026-12-27).

## Steps

0. **Baseline.** Before any edit, run `go vet ./...`, `go test ./...` and `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint run ./...` and save the output and the list of failures in `plans/reports/engineer-261227-agent-tool-loop-guard-baseline.md`. Check: the file exists and lists each failing test and lint issue.
1. **Tests Before.** `go test -race ./internal/agent` passes. Check: exit 0. These tests protect the queue, wake, abort and continuation rules that steps 3 to 6 touch.
2. **Tests After, red.** Write the tests below. Check: they compile and fail for the missing behavior, not for a typo.
3. **Origin.** Add `originTool` after `originTask` and set it in both `addToolContext` functions. `abort` keeps only `originTask`, `removeNotice` removes only `originTask`, `humanLen` counts only `originHuman`: their behavior does not change. Check: `go test -race ./internal/agent` has no new failure.
4. **Guard.** Write `repeat.go` to the contract. `observe(calls, results)` takes one batch in call order (match results to calls by `ToolCallID`) and returns the reminder texts of the step; `reset()` clears; a method gives `n`.
5. **Wiring.** Agent field, `New`, `execute` (read under `a.mu` with `a.tasks`), `swapContext` (fresh guard), `driver`, `newLoop`. In `actStage`, after `runToolBatch` returns with no error, observe the batch and keep the reminders in `l.ts`. Observe also when the step will fail or End later, so that the count of DeepSeek is kept for a run that a notice wakes.
6. **Decide.** In `decideStage`, after the `failed() || End` return and before `takeSteering`: when the run is not cancelled (`l.ctx.Err() == nil`; a cancelled run keeps its present path and ends `aborted`), `ts.moreTools` is set and `n >= 10`, `l.cycle.settle(ReasonToolLoop)` and return `flowIdle`. Do not return `flowEndRun`: it skips `takeCycle`, so queued input would start nothing. Else append the reminder inputs to `l.pending`, then the claim of `takeSteering`. A CompleteStep `Continue` does not change the stop.
7. **Green.** All tests pass. Check: `go test -race -count=1 ./internal/agent`, `go test -race -count=20 -run 'TestToolLoopStop' ./internal/agent`, `go vet ./internal/agent`, and golangci-lint on `./internal/agent/...` with no new issue against step 0.

## Tests After

Each test runs the Agent (or `agent.Run` where no Agent is needed) with the faux provider and real tools. The DeepSeek spec line is given where the test ports one.

- `TestRepeatToolReminderThresholds` (spec `:64`): 9 identical calls, then text. Reminders only after calls 3, 5 and 8: gentle text at 3; detailed at 5 and 8 with `- tool: probe`, `consecutive_calls: 5` and `{"q":"same"}`. Request k+1 holds the reminders of steps up to k (compare `p.Requests()`, as the DeepSeek nested test compares requests).
- `TestRepeatToolReminderDifferentCallResetsChain` (spec `:126`): probe, probe, other, probe, probe, probe: one reminder.
- `TestRepeatToolReminderCanonicalArguments` (spec `:200`): property order at two levels does not matter; `1` and `1.0` are the same key; `-0` and `0` are the same key.
- `TestRepeatToolReminderLoneSurrogatesCompareEqual`: three calls with `{"q":"\ud800"}`, `{"q":"\ud801"}`, `{"q":"\ud802"}` give the gentle text.
- `TestRepeatToolReminderArgumentTextForm`: the detailed reminder of five calls with the raw arguments `{"9":2,"b":3,"10":1}` shows `{"10":1,"9":2,"b":3}` (DeepSeek shows `{"9":2,"10":1,"b":3}`); five calls with `{"q":"a<U+2028>b"}` show `{"q":"a\u2028b"}` (DeepSeek keeps the one character).
- `TestRepeatToolReminderOutOfRangeNumberUsesRawText`: three calls with arguments `{"q":1e999}` give the gentle text (the raw text chains); the calls `{"q":1e999}`, `{"q":null}`, `{"q":1e999}` give no reminder (DeepSeek would key all three as `{"q":null}`).
- `TestRepeatToolReminderPreviewCap` (spec `:104`): canonical arguments of 600 UTF-16 units: the text holds the first 500 and `… (+100 more chars)`, not the full text; arguments with characters outside the Basic Multilingual Plane are counted in UTF-16 units; two calls that share the first 500 units and differ after them do not chain.
- `TestRepeatToolReminderPreviewCutKeepsSurrogatePair`: a character outside the Basic Multilingual Plane across unit 500 is cut before the pair, the text is valid UTF-8, and N counts the pair.
- `TestRepeatToolReminderPerAgent` (spec `:216`, `:258`): two Agents with 2 and 3 calls: reminders 0 and 1. A new Agent after Dispose of the first starts at count 1.
- `TestRepeatToolReminderUserInputResets` (spec `:239`): prompt, 2 calls, text, new prompt, 1 call: no reminder. A human steering message claimed between steps 2 and 3 resets. A human input that `AdmitStep` rejects resets too.
- `TestRepeatToolReminderOtherInputDoesNotReset`: a wake notice of a task, an AfterTool context and `Continue` do not reset the chain.
- `TestRepeatToolReminderCountsDeniedCalls` (spec `:284`): a `BeforeTool` handler denies every call; 3 calls then text: the gentle text is in request 4.
- `TestRepeatToolReminderCountsInvalidAndUnknownCalls`: 3 calls of an unknown tool give the gentle text; 3 calls with arguments that fail validation give it too.
- `TestRepeatToolReminderCountsFailedHandlerCalls`: a `BeforeTool` handler that panics on every call; 3 calls give the gentle text.
- `TestRepeatToolReminderKeepsResultsAndToolContext` (spec `:318`, `:351`): an `AfterTool` handler replaces the result and adds context. The results are those of the handler, the context is committed, and the reminder of that step comes before the context of that step.
- `TestRepeatToolReminderDelivery`: a reminder reaches the next request when human steering is claimed at the same boundary, and when the batch asks to terminate (the terminating batch then gets one more request).
- `TestRepeatToolReminderQuotesUntrustedText`: arguments that hold `</system-reminder>` stay quoted (`&lt;`), and the message is one system reminder.
- `TestToolLoopStopsAfterTenSteps`: the same call and result each time: `p.Calls()` is 10, cycle reasons are `["tool-loop"]`, no eleventh request, a `StopTurn` handler runs zero times, and the history after the stop ends with the tool result of step 10 (no reminder of the stop step is committed). A second subtest makes the stop step one where the DeepSeek chain is due (steps `[A, B]` nine times, then `[B, B, B]`): the reminder of that step is not committed either.
- `TestToolLoopAlternatingCallsStopAfterElevenSteps`: A, B, A, B with stable results stops after 11 requests and gets the no-new-result Ask reminder after steps 4, 6 and 9 only. The same parallel batch with the calls in another order each step stops after 10 and gets the Ask reminder at 3, 5 and 8.
- `TestToolLoopChangingResultsNeverStops`: the same call with a new result each time for 60 steps, then text: no `tool-loop`, exactly the three DeepSeek reminders (3, 5, 8) and no Ask reminder.
- `TestToolLoopRepeatedBatchReminds`: the same batch of two different calls with new results each step for 60 steps: no DeepSeek reminder, the same-calls Ask reminder after steps 3, 5 and 8 only, no stop.
- `TestToolLoopOneReminderPerStep`: a step where the DeepSeek chain and `c` reach a threshold together gets the DeepSeek reminder and no Ask reminder: a single repeated call (steps 3, 5, 8), and the steps `[A, B]`, `[A, B]`, `[B, B, B]` with stable results (in step 3 the chain count of B reaches 3 and `n` is 3).
- `TestToolLoopAskReminderTieAndRestart`: the batch `[A, B]` with stable results for 3 steps (no DeepSeek reminder, `s == n == 3`) gets the no-new-result Ask text; then the batch `[C, D]` with new results in its first step and stable results after it (both counters start again at 1) gets the Ask reminder again at its third step.
- `TestToolLoopAskReminderWords`: the two Ask texts hold the count and the quoted preview, a preview of more than 500 units is cut, and `</system-reminder>` in arguments stays quoted.
- `TestToolLoopEditTestCycleNeverStops`: 40 steps that alternate an edit and a test whose output follows the edit: no reminder of either kind, no stop.
- `TestToolLoopTerminatingBatchDoesNotStop`: at `n >= 10` a batch whose results all ask to terminate ends the cycle `completed`.
- `TestToolLoopStopKeepsQueuedInput`: steering and a follow-up queued during step 10 both run after the stop, in new cycles; the first steering message resets the count. A message sent after the run ended starts the next run.
- `TestToolLoopStopKeepsNotice`: a wake notice queued during step 10 is claimed in a new cycle and committed; it does not reset, so a model that repeats once more stops after one step (reasons `["tool-loop", "tool-loop"]`). A context notice stays queued for the next admission.
- `TestToolLoopResetAndContinue`: after a stop, `Reset` then the same loop stops after 10 steps again; after a stop, `Continue` with the same call stops after 1 step, and a new result lets it go on.
- `TestToolLoopStopInterleavings`: each subtest forces one order with a handler or a listener of the real Agent, not with sleeps:
  - `Abort` from the `CompleteStep` handler of step 10: the cycle ends `aborted`, not `tool-loop`; queued human input is dropped and task notices move to the context queue, as `Abort` does today (`internal/agent/queue.go:161-176`).
  - `Notify` (wake) from the `CompleteStep` handler of step 10: the stop happens, `run()` claims the notice in a new cycle, and the notice is committed once.
  - `Steer` from a listener of the `tool-loop` `cycle_end` when nothing else is queued (the run is closing): the message starts the next run (wake latch, `agent.go` `end`) and is committed once.
  - `FollowUp` from the `AfterTool` handler of step 10: it runs in its own cycle after the stop.
  - `Reset` right after `WaitForIdle` of a stopped run: no error, and the next prompt starts at count 0 (the guard is not shared with the old run).
  - Each subtest runs under `-race`, and `-count=20` passes.

## Refactor

The loop stages keep their order and their one-stage-one-job rule; only `actStage` and `decideStage` gain lines. `addToolContext` keeps its behavior except the origin value.

## Regression gate

`go test -race -count=1 ./internal/agent` and `go vet ./internal/agent` exit 0; golangci-lint shows no new issue in `internal/agent` against the baseline.

## Risks

- A stop of useful work (a poll with the same output 10 times). Accepted by the Human ("1. Ok"); the client says why, and a prompt goes on.
- A model that ignores the reminders while its results change runs until the user stops it. Accepted (Human: "chỉ nhắc").
- Memory: the set grows by one 32-byte key for each new pair until the next human input.
- Ask has no compaction. When it gets one, decide if compaction clears the set (DeepSeek keeps its chain across compaction, archived note "Deferred").
- Signal that the design is wrong: a test of step 1 fails after step 6, or a queued input is not committed after a stop. Response: stop and report to the Lead; do not patch the test.

## Rollback

Revert the changes of the files of this phase (no stored state, migration or setting). Do not revert other files.
