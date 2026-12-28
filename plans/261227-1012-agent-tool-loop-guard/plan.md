---
title: "agent-tool-loop-guard"
description: "Port the DeepSeek repeat-tool reminder into the Ask loop, stop a run after 10 steps with no new tool result, and show the reason of the stop in every client."
status: pending
priority: P1
effort: "1d"
branch: develop
tags: [feature, backend, agent, safety]
blockedBy: []
blocks: []
created: 2026-12-27
---

# agent-tool-loop-guard

Planning mode: `hard` (auto-detected). Reason: the change is in the core agent loop, it must match DeepSeek test by test under D25, and it reaches four clients. The Lead did the research and the scouting in this session. The cross-provider PlanReviewer replaces the red-team step. The Human decided P1 to P7 on 2026-12-27 ("Human decisions" below); the Ask reminder words and the one-reminder rule are settled in this plan. No step waits on a decision.

This plan replaces the draft `plans/261226-1044-agent-tool-loop-guard/` (not independently reviewed). Changes from the draft are listed at the end.

## Goal (from the Supervisor assignment)

Ask must not let an agent repeat a step without end. Human words: "phòng agent bị loop ở 1 bước nào đó vô hạn"; "Tôi bảo bạn tham khảo deekseek Harness mà!".

## Acceptance criteria (from the Supervisor assignment)

1. The DeepSeek repeat-tool reminder behavior is in Ask, with a source for each deliberate difference. D25 (`plans/260930-2254-pi-feature-inventory-go-roadmap/roadmap.md:77`): each divergence has a reason, a row in `plans/261006-0933-lifecycle-event-pipeline-redesign/conformance-matrix.md` and its own test.
2. A run with no new result stops after 10 steps, and each client shows why. Human, 2026-12-27, to "may Ask stop after 10 steps with no new result, although DeepSeek only reminds": "1. Ok".
3. The same call with changing results gets reminders and never stops. Human, 2026-12-27: "chỉ nhắc và theo dõi hành vi".
4. No queued human message or background notice is lost at a stop.
5. Tests prove each point through the real loop. `go vet ./...`, `go test ./...` and golangci-lint show no new failure.

Non-goals (Supervisor and Human): monitoring or logging of the behavior ("bỏ leader.log đi ... phần này làm sau"), and a total step limit.

## Design summary

- **DeepSeek layer (follow).** One chain per Agent: the key is the tool name plus the canonical arguments. Each call of a step, in call order, adds 1 to the count when its key equals the last key, else sets the count to 1. At count 3 the gentle text, at 5 and 8 the detailed text (DeepSeek at `5badb15`: `packages/guard/repeat-tool-reminder/src/index.ts:70-86,196-214`, base bundle `packages/bundle/base/cordis.patch.yml:455-459`). No reminder after count 8 (Human, 2026-12-27, on the removal of the draft reminder at 20: "ok theo đề xuất"). A user-origin input in the claim of a step clears the state (`index.ts:236-239`). The reminder enters the next step after the tool results; it never changes a result or blocks a call.
- **Ask stop (diverge-deliberate, Human "1. Ok").** A step is one model answer that has tool calls, with the results of those calls. A (call key, result) pair is new when the guard has not seen it since the last reset. The result is its payload as the model gets it: its content and its error flag (P7). The no-progress count `n` is 1 at a step with a new pair, and the previous `n` plus 1 at a step with no new pair. When `n` reaches 10 and the batch did not ask to terminate, the cycle ends with reason `tool-loop`. A single repeated call stops after its 10th step (10 model requests); A, B, A, B stops after step 11. The count is derived at each step, not latched: after a stop, one more step with no new pair stops again, and one new pair sets `n` to 1.
- **Changing results.** A changed result is a new pair, so `n` stays 1 and the run never stops. The DeepSeek layer still reminds at 3, 5 and 8.
- **Ask reminder (diverge-deliberate, P2 and P3).** The same-batch count `s` is the number of steps in a row with the same set of call keys, in any order, with any results. At `max(s, n)` = 3, 5 and 8 Ask sends its own reminder, unless the DeepSeek chain gave a reminder in the same step. A single repeated call gets only the DeepSeek reminders, because all three counts reach 3, 5 and 8 in the same steps. A repeated batch with changing results gets the Ask reminder and never stops. A, B, A, B with stable results gets it at `n` = 3, 5 and 8 (steps 4, 6 and 9) and stops after step 11.
- **No loss at the stop.** The stop returns `flowIdle`, so `run()` claims the queued steering and one follow-up for a new cycle, or ends the run (`internal/agent/loop_run.go:315-366`). Context items stay queued (`internal/agent/queue.go:416-437`).
- **Clients.** TUI (in process and through the leader) shows a notice; `ask -p` writes one stderr line and exits 1; `--mode json` carries `cycle_end{reason:"tool-loop"}`; ACP maps the reason to `max_turn_requests` and puts `tool-loop` in `_meta`; `ask connect` prints `reason=tool-loop`.

## Phases

| # | Phase | Status |
|---|-------|--------|
| 1 | [Guard, reminder and stop in the loop](./phase-01-guard-and-stop.md) | Pending |
| 2 | [Clients, conformance rows and docs](./phase-02-clients-and-docs.md) | Pending |

Owner of both phases: one Peer Engineer (phase 2 is the continuation of the same outcome). Phase 2 needs phase 1.

## Review gate selection (recorded before the candidate round)

- Material questions: (a) can the stop lose or reorder queued input, or race with Reset, Abort and notices; (b) does every DeepSeek test title at `5badb15` have a correct disposition, and does each Ask test check its row; (c) does each client show the stop.
- Mandate: one independent cross-provider Reviewer on the integrated candidate after phase 2, lenses in this order: lifecycle and input loss, D25 conformance (it reads each new matrix test and reports which rows its assertion checks), client behavior. The Reviewer is not the Engineer.
- Candidate: the per-file sha256 list and `git diff -- <files>` of the files that the phases name, plus the new files. No commit exists.
- Bound: two correction rounds. A third same-class finding reopens the design.
- After phase 1 the Lead checks the phase 1 tests and the diff; that is not acceptance.

## Working-tree rules (Binding)

- The tree holds uncommitted Human work. Never change, stash, revert or stage a file that the phases do not name. No file in either phase is a Human-modified file (checked with `git status --short` on 2026-12-27).
- Do not run `ASK_UPDATE_DOCS=1`: `docs/reference/providers.md` is Human work, and this change adds no tool or provider.
- No commit, push or PR. No phase number or finding code in code, tests or docs text.

## Baseline before the change

Known failures (Supervisor): `internal/acp` `TestModelsUsableOnly`, `cmd/tui` `TestPrintMonitorOverloadKillsProcess` (about 62 s). The Engineer records a full baseline before the first edit (phase 1, step 0). Lint has no recorded baseline yet.

## Human decisions (2026-12-27)

The Human answered "ok theo đề xuất" to the Supervisor recommendations (relayed by the Supervisor on 2026-12-27). Each row is now a decision, not a proposal.

| # | Decision |
|---|---|
| P1 | A: `ask -p` exits 1 after a `tool-loop` stop, as `--max-turns` (`cmd/tui/headless.go:654-663`). |
| P2 | B: remind at 3, 5 and 8 when the same batch of calls repeats and the results change (the omp batch key, `tool-call-loop-guard.ts:117-127`). |
| P3 | B: remind at 3, 5 and 8 in a loop with no new result that the DeepSeek chain does not see (A, B, A, B), before the stop. |
| P4 | B: `session/prompt` answers carry `_meta["ask.dev/stop"] = {"reason": "<cycle reason>"}` (ACP `_meta`, `third_party/acp-go-sdk/types_gen.go:3877-3885`); `_ask/session/continue` answers carry `reason`. |
| P5 | B: `ask connect` prints `result session=... stop=max_turn_requests reason=tool-loop`. |
| P6 | A: TUI notice "The agent repeated the same tool calls without progress.", next step "Send a prompt to go on."; `ask -p` stderr line "Error: The agent repeated the same tool calls without progress.". |
| P7 | A: a result is its payload as the model gets it, `content` and `is_error` (`internal/providers/anthropic/document.go:351-367`); the call ID, details, usage and time do not count. |
| - | No reminder after count 8 ("ok theo đề xuất", on the removal of the reminder at 20). |
| F1 | A (Human, 2026-12-27: "A"): `ask -p`, ACP and `ask connect` report the reason of the last cycle of the run, also when an earlier cycle of that run stopped for `tool-loop` (the existing contract, `internal/acp/host.go:66-67`). No code change. Known limit, told to the Human: when queued input or a background notice starts a later cycle in the same run and the model answers only that input, `ask -p` exits 0. A run whose last cycle stops for `tool-loop` exits 1 (P1). |

Settled in this plan with the PlanReviewer (the Human did not set them; Supervisor relay of 2026-12-27): the words of the Ask reminder text (phase 1 contract), and one reminder at most for each step: when the DeepSeek chain gives a reminder in a step, the Ask reminder of that step is not sent.

## Unapproved proposals

None.

## Changes from the draft

- The reminder at 20 is removed (Human: "ok theo đề xuất", 2026-12-27). The Ask reminders for a repeated batch and before the stop came back as Human decisions P2 and P3.
- A rejected human input and `Continue` follow DeepSeek: the claim of a user-origin input clears the state before admission; `Continue` has no input and clears nothing.
- The reminder is delivered also when human input is claimed in the same step and when the batch asks to terminate, as DeepSeek (`inbox.ts:103-108`, `agent.ts:359-363`).
- Every DeepSeek test title at `5badb15` gets a disposition; a failed control handler is a named divergence.
- Exit code of print mode, ACP and connect reasons, words and the meaning of a new result are Human decisions P1 to P7. Docs sync never regenerates `docs/reference/`. No commit text.

## Revision log

- Revision 2 (PlanReviewer `41f877aa-2e69-4bbf-b14c-c5fb6c62cd32`, round 1, CHANGES_REQUESTED): DeepSeek line numbers now at `5badb15` (reset `:236-239`, count `:196-214`); the argument cut counts UTF-16 units as DeepSeek, and a cut inside a surrogate pair is the new divergence RT3b; the matrix template names all 8 cells; deterministic interleaving tests for Abort, Notify, Steer, FollowUp and Reset at the stop; a cancelled run never ends `tool-loop`; the meaning of a new result (P7), the stop words (P6) and the ACP and connect reason (P4, P5, now tied to criterion 2) go to the Human; the Human ruling on the reminder at 20 is cited.

- Revision 3 (PlanReviewer round 2, FINDINGS): P7 now separates the result payload from the call identity, with sources; the steps that wait on P7 are named in phase 1 and in the proposal table.

- Revision 11 (independent review finding F1, Human ruling "A"): records the decision in the table above. It confirms phase 2 step 4a as written, so no phase file changes.
- Revision 10 (Engineer phase 2 handback, REOPEN_REQUEST): `internal/acp/agent_test.go` joins the phase 2 files, because P4 adds `_meta` to every `session/prompt` answer and four exact assertions must name it; the matrix check describes how the script behaves before the ticks and how to run its temporary copy (PlanReviewer round 11).
- Revision 9 (PlanReviewer round 9, FINDINGS): the `-0` sentence is correct; the text-form test names raw input and both outputs; `TestToolLoopStopsAfterTenSteps` counts StopTurn and checks that no reminder of the stop step is committed.
- Revision 8 (Engineer phase 1 handback): `-0` and `0` are one key, as DeepSeek; lone surrogates (RT2c) and the text form of the canonical arguments (RT2d) are named divergences with their tests; RT9 states that the stop step sends no reminder and runs no StopTurn; the docs step names the `repeat.go` owner row.
- Revision 7 (Engineer report during phase 1, after agreement): invalid argument JSON cannot reach the loop (`internal/providers/assembler.go:558-570`, `pkg/protocol/content.go:151`); the raw-text path of the call key is reached only by a number outside the `float64` range, which DeepSeek writes as `null`. New divergence RT2b with its own test `TestRepeatToolReminderOutOfRangeNumberUsesRawText` (PlanReviewer round 7); the invalid-JSON case leaves the canonical-arguments test.
- Revision 6 (PlanReviewer round 5, FINDINGS, low): `TestToolLoopAskReminderTieAndRestart` proves the tie rule and the restart of the thresholds; RT11 names it.
- Revision 5 (PlanReviewer round 4, FINDINGS, low): the planning-mode line no longer says that questions are open; the thresholds of the Ask reminder apply to each run of a counter since its last reset.
- Revision 4 (Human decisions P1 to P7): the proposals are now decisions; the Ask reminder (P2, P3) with its words and the one-reminder-per-step rule; P4 and P5 steps are required; no step waits.

<!-- slug: agent-tool-loop-guard -->
