---
phase: 2
title: "Clients, conformance rows and docs"
status: pending
priority: P1
effort: "3h"
dependencies: [1]
---

# Phase 2: Clients, conformance rows and docs

## Goal

Each client shows why a run stopped with reason `tool-loop`, the conformance matrix records every DeepSeek test of the guard, and the docs describe the new behavior.

## Clients and what each one shows

| Client | What it shows | Change | Test |
|---|---|---|---|
| TUI in process | Notice block `tool-loop`: "The agent repeated the same tool calls without progress.", next step "Send a prompt to go on." (P6) | `internal/tui/translate.go` `onCycleEnd` | row in `TestTranslateCycleEndReasons` |
| TUI through the leader | The same notice: the leader forwards raw events and `internal/tuiclient/events.go:150` decodes them into the same translator | none | a `tool-loop` case in `pkg/protocol/lifecycle_events_test.go` (the reason survives encode and decode) |
| `ask -p` | One stderr line `Error: The agent repeated the same tool calls without progress.` (P6) and exit code 1 (P1) | `cmd/tui/headless_wait.go`, `cmd/tui/headless.go` | new `cmd/tui/print_tool_loop_test.go` |
| `ask -p --mode json` | The `cycle_end` line with `"reason":"tool-loop"`; exit code rule unchanged | none | same new test file |
| ACP client (`ask acp`, leader) | `stopReason: max_turn_requests`, as `continuation-limit`, and `_meta["ask.dev/stop"] = {"reason": "tool-loop"}` on `session/prompt`; `reason: "tool-loop"` on `_ask/session/continue` (P4). A client that follows `_ask/session/event` also gets the `cycle_end` reason | `internal/acp/agent.go` `stopReason` and `Prompt`; `internal/acp/ask_methods.go` `continueRun`; `pkg/protocol/acp.go` `ACPContinueResult` | new `internal/acp/stop_reason_test.go`; a case in `pkg/protocol/acp_test.go` |
| `ask connect` | `result session=... stop=max_turn_requests reason=tool-loop` (P5; today `cmd/tui/connect.go:558-562` prints only `stop=`) | `cmd/tui/connect.go` | new `cmd/tui/connect_stop_reason_test.go` (not `connect_test.go`, which holds Human work) |

## Files

- Modify `pkg/protocol/events.go` (doc of `CycleEnd.Reason`) and `pkg/protocol/lifecycle_events_test.go` (one case).
- Modify `internal/tui/translate.go` and `internal/tui/translate_test.go`.
- Modify `internal/acp/agent.go` and `internal/acp/ask_methods.go`; create `internal/acp/stop_reason_test.go` (package of `agent.go`).
- Modify `internal/acp/agent_test.go`: four existing assertions compare the exact `session/prompt` answer (`:144`, `:203`, `:248`, `:472`); with P4 that answer carries `_meta["ask.dev/stop"]`, so each expected JSON adds it with the reason of its run (`completed` or `aborted`). The assertions stay exact.
- Modify `pkg/protocol/acp.go` and `pkg/protocol/acp_test.go`.
- Modify `cmd/tui/connect.go`; create `cmd/tui/connect_stop_reason_test.go`.
- Modify `cmd/tui/headless_wait.go` and `cmd/tui/headless.go`; create `cmd/tui/print_tool_loop_test.go`.
- Modify `plans/261006-0933-lifecycle-event-pipeline-redesign/conformance-matrix.md`.
- Modify `internal/agent/README.md`, `internal/acp/README.md`, `docs/cli.md`, `CHANGELOG.md`, `AGENTS.md` (only the lines that the docs step finds).

No other file. Do not touch `cmd/tui/connect_test.go`, `cmd/tui/tui_client_e2e_test.go` or any other Human-modified file. Do not run `ASK_UPDATE_DOCS=1`.

## Steps

1. **Tests Before.** `go test ./internal/tui ./internal/acp ./pkg/protocol ./cmd/tui -run 'TestTranslateCycleEndReasons|TestLifecycleEvents|TestPrint'` has the same result as the baseline of phase 1. Check: compare with the baseline file.
2. **Tests After, red.** Write the tests of the table and of step 4. Check: they fail for the missing behavior.
3. **TUI and ACP.**
   a. Add the `tool-loop` case to `onCycleEnd` with the P6 words, and to `stopReason`. Update the reason list in the doc of `protocol.CycleEnd`. Check: the TUI, ACP and protocol tests pass.
   b. `Prompt` sets `_meta["ask.dev/stop"] = {"reason": res.Reason}` on its answer when the run had a cycle; `continueRun` sets `reason` in `ACPContinueResult` (`json:"reason,omitempty"`). Check: the ACP test reads the reason for `tool-loop` and `completed`; the protocol JSON test shows the field.
   c. `ask connect` prints ` reason=<reason>` after `stop=` when the answer has it. Check: the new connect test sees `stop=max_turn_requests reason=tool-loop`.
4. **Print mode.**
   a. The subscriber of `runHeadlessWait` passes each `cycle_end` to the reply printer, which keeps the reason of the last `cycle_end` of each run. When it prints the reply of a run whose last reason is `tool-loop`, it also writes the stderr line of the table. A run before the last prompt prints nothing, as today. Check: the test sees the line once and 10 model requests.
   b. The exit code of that run is 1 (P1). The rule "the last printed run gives the code" stays: a later run that a notice starts and that succeeds gives 0. JSON mode keeps its exit rules. Check: the tests of step 2 pass.
5. **Conformance matrix.** In `conformance-matrix.md`:
   - Add `TOOL-LOOP` to the exception list of the status values (line 22) and to the exception names (line 26): "TOOL-LOOP = the cycle ends after 10 steps with no new tool result (user, 2026-12-27, answer "1. Ok"); a changed result is progress (user, 2026-12-27: "chỉ nhắc và theo dõi hành vi"); Ask also reminds at 3, 5 and 8 for a repeated batch and before the stop, at most one reminder for each step (user, 2026-12-27, P2 and P3: "ok theo đề xuất")".
   - Add a section `## J. Repeat-tool reminder` after section I, with the rows below. Sources are paths at `5badb15`; spec = `packages/guard/repeat-tool-reminder/tests/repeat-tool-reminder.spec.ts`, src = `packages/guard/repeat-tool-reminder/src/index.ts`. Phase value: `12`. Add one line under the section header: "Phase 12 is `plans/261227-1012-agent-tool-loop-guard/`."
   - Add `- Phase 12: [ ] RT1 [ ] RT2 [ ] RT2b [ ] RT2c [ ] RT2d [ ] RT3 [ ] RT3b [ ] RT4 [ ] RT5 [ ] RT5b [ ] RT6 [ ] RT9 [ ] RT10 [ ] RT11` to "Assertion review", unticked. A box is ticked only after the independent Reviewer has read that Go test and confirmed its assertion; the Engineer ticks it on the Lead's instruction that cites the Reviewer report.
   - Check: `plans/261006-0933-lifecycle-event-pipeline-redesign/check-conformance-matrix.sh --dry-run` exits 0. `check-conformance-matrix.sh 12` exits 1 at its parse step while a Phase 12 box is unticked and then runs no test, so before the ticks the named tests are run on a copy outside the repository: make a temporary directory, copy both `check-conformance-matrix.sh` and `conformance-matrix.md` into it (the script finds the matrix next to itself, `check-conformance-matrix.sh:19-21`), tick the Phase 12 boxes in the copied matrix, set `root=` in the copied script to the absolute repository path, run `bash <tmp>/check-conformance-matrix.sh 12`, record its output, then delete the temporary directory; after the independent Reviewer confirms each assertion and the Lead orders the ticks, `check-conformance-matrix.sh 12` runs on the repository and passes.

   The table below gives six of the eight cells of each row; the Engineer adds "Ask assertion" and "Phase" (`12`, `-` for N/A) as the last two cells. The matrix header is `| # | DeepSeek behavior | DeepSeek test path:line | Ask status | Reason | Ask Go test | Ask assertion | Phase |`.

   | # | DeepSeek behavior | DeepSeek test path:line | Ask status | Reason | Ask Go test |
   |---|---|---|---|---|---|
   | RT1 | Gentle text at 3, detailed text at 5 and 8, nothing between; the reminder enters the next step after the results | spec:64; src:70-86, :196-214; `packages/bundle/base/cordis.patch.yml:455-459` | follow | The Ask form of a context message is one system-reminder user message (`pkg/protocol/tool.go:108-112`) | TestRepeatToolReminderThresholds; TestRepeatToolReminderDelivery; TestRepeatToolReminderQuotesUntrustedText |
   | RT2 | A different call resets the chain; argument property order does not matter, deeply | spec:126, :200 | follow | Numbers decode as `float64`, as `JSON.parse` | TestRepeatToolReminderDifferentCallResetsChain; TestRepeatToolReminderCanonicalArguments |
   | RT2b | A number outside the double range (`1e999`) parses as `Infinity` and canonicalizes as `null` | src:96-112 | diverge-deliberate | Ask rule: Go cannot decode such a number into `float64`, so the guard keys the call on its raw argument text; `{"q":1e999}` and `{"q":null}` are different keys. Invalid JSON cannot reach the loop (`pkg/protocol/content.go:151`) | TestRepeatToolReminderOutOfRangeNumberUsesRawText |
   | RT2c | Strings that differ only in lone surrogates are different keys | src:96-112 | diverge-deliberate | Ask rule: Go decodes a lone surrogate escape to U+FFFD, so such strings are one key; such JSON is not valid Unicode text | TestRepeatToolReminderLoneSurrogatesCompareEqual |
   | RT2d | The canonical text puts integer-like keys first in numeric order (`{"9":2,"10":1,"b":3}`), sorts other keys by UTF-16 units and keeps U+2028 and U+2029 | src:96-112 | diverge-deliberate | Ask rule: Go `encoding/json` sorts keys by UTF-8 bytes (`{"10":1,"9":2,"b":3}`) and escapes U+2028 and U+2029. Only the argument text of the detailed reminder and its cut point change; which calls compare equal does not | TestRepeatToolReminderArgumentTextForm |
   | RT3 | The detailed text cuts arguments at 500 UTF-16 units and names the rest; the full text is compared | spec:104; src:125-128 | follow | - | TestRepeatToolReminderPreviewCap |
   | RT3b | A cut inside a surrogate pair leaves a lone surrogate (JavaScript `slice`) | src:125-128 | diverge-deliberate | Ask rule: a Go string is UTF-8 and cannot hold a lone surrogate, so the cut moves before the pair | TestRepeatToolReminderPreviewCutKeepsSurrogatePair |
   | RT4 | One chain per agent; a new user prompt resets it; a disposed agent's chain is gone | spec:216, :239, :258; src:233-239 | follow | `Continue` has no input and resets nothing; a rejected human input resets, because DeepSeek resets on the claim (`packages/core/agent-loop/src/agent.ts:267-283`) | TestRepeatToolReminderPerAgent; TestRepeatToolReminderUserInputResets; TestRepeatToolReminderOtherInputDoesNotReset |
   | RT5 | Denied calls count and the reminder reaches the next request | spec:284 | follow | An unknown tool and invalid arguments count too: DeepSeek gives tool and unknown-tool failures post-execute (`packages/core/tools/src/index.ts:1577-1586`, `:1593-1594`; a tool validates its own arguments in its body) | TestRepeatToolReminderCountsDeniedCalls; TestRepeatToolReminderCountsInvalidAndUnknownCalls |
   | RT5b | A call whose policy pipeline throws skips post-execute and does not count | `packages/core/tools/src/index.ts:1537`, `:1593-1594` | diverge-deliberate | D20: Ask turns the failure into an error result, and every call with a result counts | TestRepeatToolReminderCountsFailedHandlerCalls |
   | RT6 | The reminder never changes a result and keeps the downstream context | spec:318, :351 | diverge-deliberate | Ask rule: the guard reads the whole batch in the loop, because AfterTool context of a batch with no started body waits for a later turn (`internal/agent/loop_stage.go:281-285`) and invalid arguments skip AfterTool. The reminders of a step come before all AfterTool context of the step; DeepSeek interleaves per call. The order is the same for one call | TestRepeatToolReminderKeepsResultsAndToolContext |
   | RT7 | `thresholds[0]` gentle rule, include and exclude patterns, wildcard escape, config checks | spec:85, :145, :165, :186, :383, :388, :393, :398, :403 | N/A | Ask has no guard settings; its constants are the base bundle values (`cordis.patch.yml:455-459`) and the defaults (src:52-57) | - |
   | RT8 | A direct execute with no agent neither counts nor fails | spec:300 | N/A | Ask runs tools only inside a loop run, and a loop with no Agent has its own guard | - |
   | RT9 | (no counterpart) DeepSeek never stops a repeat; the archived note rejects a block (`.agents/notes/archived/feature/2026-07-08-repeat-tool-guard.md`, "Alternatives considered") | src:220-231 | diverge-deliberate | TOOL-LOOP. The stop step starts no next turn, so its reminders are not sent; StopTurn does not run at the stop, as for any step with more tool work (`internal/agent/loop_stage.go:286-291` at `e677349`) | TestToolLoopStopsAfterTenSteps; TestToolLoopAlternatingCallsStopAfterElevenSteps; TestToolLoopTerminatingBatchDoesNotStop; TestToolLoopStopKeepsQueuedInput; TestToolLoopStopKeepsNotice; TestToolLoopResetAndContinue; TestToolLoopStopInterleavings |
   | RT10 | A repeated call with changing results gets only the reminders (none after count 8) and runs on | src:196-231 | follow | - | TestToolLoopChangingResultsNeverStops; TestToolLoopEditTestCycleNeverStops |
   | RT11 | (no counterpart) The chain sees only the same call in a row: a repeated batch of different calls, or A, B, A, B, gets no reminder | src:196-214 | diverge-deliberate | TOOL-LOOP: Ask reminds at 3, 5 and 8 of the larger of the same-batch count and the no-new-result count, with its own text, and only when the chain gave no reminder in that step | TestToolLoopRepeatedBatchReminds; TestToolLoopAlternatingCallsStopAfterElevenSteps; TestToolLoopOneReminderPerStep; TestToolLoopAskReminderTieAndRestart; TestToolLoopAskReminderWords |

   The matrix rows have 8 cells: `#`, behavior, DeepSeek test path:line, status, reason, Ask Go test, Ask assertion, Phase (`12`, or `-` for N/A). The Ask assertion cell is one sentence that the named tests check, taken from the test list of phase 1. N/A rows have `-` in test, assertion and Phase.
6. **Docs.** Run the `ask-docs-sync` skill, but skip its reference-doc regeneration step. Expected owners: `internal/agent/README.md` (one paragraph under "Lifecycle decisions": the chain, the reset, the stop, no loss; and a row for `repeat.go` in "Source owners"), `internal/acp/README.md` (the `_meta["ask.dev/stop"]` field and the `reason` of `_ask/session/continue`), `docs/cli.md` (the TUI notice, the print-mode line and exit code, the `ask connect` `reason=`), `CHANGELOG.md` (one line under `[Unreleased]`), `AGENTS.md` (one sentence near the tools paragraph only if the skill finds the owning line). Write in ASD-STE100. Check: links resolve; every claim matches the code.
7. **Full check.** `go vet ./...`, `go test ./...`, and golangci-lint. Compare each failure with the baseline of phase 1. Check: no new failure; `TestReferenceDocs` has the baseline result.

## Tests After

- `TestTranslateCycleEndReasons`: a row `"tool-loop": "✗ Error (tool-loop): "`.
- `TestLifecycleEventsRoundTripThroughCodec`: a `CycleEnd` with reason `tool-loop`.
- `TestStopReasonMapsCycleReasons` (new): every reason of `internal/agent/lifecycle.go` maps to its ACP stop reason; `tool-loop` and `continuation-limit` give `max_turn_requests`.
- `TestPrintToolLoopStopWritesReason` (new, `runPrint` with `scriptedAnthropic`): 12 identical calls of a real tool with the same output: 10 model requests, the stderr line once, nothing on stdout, exit code 1.
- `TestPromptAnswerCarriesStopReason` (new, in `internal/acp/stop_reason_test.go`): a run that stops with `tool-loop` answers `session/prompt` with `max_turn_requests` and `_meta["ask.dev/stop"].reason` `tool-loop`, and a completed run with `end_turn` and reason `completed`; `_ask/session/continue` carries `reason`.
- `TestConnectPrintsStopReason` (new): `ask connect` prints `stop=max_turn_requests reason=tool-loop` for that answer, and no `reason=` when the answer has none.
- `TestPrintJSONToolLoopStop` (new): the same script with `--mode json`: one `cycle_end` line with `"reason":"tool-loop"`, exit code 0.
- `TestPrintToolLoopThenNoticeRunExitsZero` (new): a run that stops with `tool-loop`, then a run that a background notice starts and that ends with text: exit code 0.

## Regression gate

`go vet ./...`, `go test ./...`, golangci-lint: no new failure against the baseline. `check-conformance-matrix.sh --dry-run` exits 0.

## Risks

- `docs/reference/providers.md` holds Human work. A drift test result that differs from the baseline is reported, not fixed in this phase.
- The `_meta` key `ask.dev/stop` is a new wire field (P4). A client that does not know it ignores it (ACP `_meta` rule, `third_party/acp-go-sdk/types_gen.go:3878-3880`).

## Rollback

Revert the changes of the files of this phase. A client that does not know the reason ends the turn as before.
