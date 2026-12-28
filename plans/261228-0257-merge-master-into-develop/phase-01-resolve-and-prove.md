---
phase: 1
title: "Resolve the merge and prove both sides"
status: completed
priority: P1
effort: "3h"
dependencies: []
---

# Phase 1: Resolve the merge and prove both sides

## Goal

The nine conflicts are resolved so that both sides keep all their behavior, the semantic questions have a code answer and a test where behavior is at stake, and the merge commit exists.

## Rules

- Work only in the worktree `/Users/dale/.paseo/worktrees/09kf6w9r/merge-master-into-develop`. Never read files of the main checkout into it, never copy uncommitted files, never touch other worktrees or branches. No push, no PR, no change of the `develop` ref.
- Do not run `ASK_UPDATE_DOCS=1` unless `TestReferenceDocs` fails on the merged tree and fails on neither parent; then report before you run it.
- No phase number, finding code or plan label in code, tests, docs or commit text.
- Drop `SLP_*` and `PASEO_HOME` from the environment of every test run.

## Conflicts and how each one resolves (all are "keep both")

| File | develop adds | master adds | Resolution |
|---|---|---|---|
| `internal/agent/agent.go` (`swapContext`) | `a.repeats = &repeatGuard{}` with the new log | `a.source, a.logged = fresh, sel` | Both lines, in that critical section, after the `idleLocked` recheck. |
| `internal/agent/loop_run.go` (`newLoop`) | the guard from the driver, or a new one | `onAttemptOpen: d.onAttemptOpen` | One `loop` literal with both `repeats` and `onAttemptOpen`. |
| `pkg/protocol/events.go` (`CycleEnd` doc) | reason `tool-loop` | causes `interrupted` and `context_overflow` | One comment that lists all reasons, including `tool-loop`, and all causes. |
| `cmd/tui/headless.go` | `printer.cycleEnded(runID, reason)` | `printer.cycleEnded(ev)` | Use master's signature `cycleEnded(ev *protocol.CycleEnd)`. |
| `cmd/tui/headless_wait.go` | `cycleRun`, `cycleReason`; the tool-loop line and exit 1 | `overflowRuns`; `printReply(part, overflow, ...)` | `cycleEnded` keeps master's overflow record and also records the run and reason of the last cycle. `settled` calls `printReply(part, overflow, ...)`; when the last cycle of the run is `tool-loop` it also writes the tool-loop line and gives 1. |
| `AGENTS.md` | print mode exits 1 on a tool-loop stop | overflow paragraph; exits 1 on overflow | Master's paragraph, then one exit-code line that names both. |
| `CHANGELOG.md` | the tool-loop line | six session lines | All seven lines under `[Unreleased]`. |
| `docs/cli.md` | the TUI tool-loop notice | footer usage and overflow notice | Both paragraphs. Also add the tool-loop stop to the print-mode exit-code line (`docs/cli.md:64` after merge), which git merged without a conflict from master's text. |
| `internal/agent/README.md` | owner row of `repeat.go` | owner rows of `tool_repair.go`, `selection_log.go`, `log_id.go`, `lifecycle.go` | All rows; master's longer text for the shared rows plus develop's `repeat.go` row. |

## Semantic questions: answer and proof

1. **Print mode, both stop kinds.** An overflow ends its run (`internal/agent/loop_stage.go:287`), so an overflow cycle is always the last cycle of its run; a tool-loop cycle can come before it when queued input or a notice starts a second cycle. Rule: the last cycle decides; a run whose last cycle overflowed writes only the overflow line and gives 1; a run whose last cycle stopped for `tool-loop` writes the tool-loop line and gives 1; a run whose earlier cycle stopped for `tool-loop` and whose last cycle completed gives 0 (Human F1). Test: `TestPrintToolLoopThenOverflowWritesOnlyOverflow` in `cmd/tui` (new): one run, a tool-loop cycle, then a queued input whose cycle overflows; stderr holds the overflow line and not the tool-loop line; exit 1. Keep `TestPrintToolLoopStopWritesReason` and master's overflow print tests unchanged.
2. **Reset.** Resolution above. Test: `TestResetOpenFailureKeepsRepeatGuard` in `internal/agent` (new), next to master's `reset_open_test.go`: a loop near the stop count, then a `Reset` whose new log fails to open; the next run of the same loop stops after the remaining steps, so the guard was not replaced. The success path (a new guard with the new log) stays covered by develop's `TestToolLoopResetAndContinue`.
3. **Resume and origin.** Decision: a resumed session starts with an empty guard (plan.md, "Decisions and their sources"). No master code adds input to the queues: master adds no call of `Prompt`, `Steer`, `FollowUp`, `Continue` or `Notify` and no `input{}` outside tests (Lead scout: `git diff 734773c origin/master` grep). An appended `AGENTS.md` goes into the log as a seed entry by `seedLog` (`internal/agent/seed.go`), not through a queue, so it cannot reset the guard. A resumed Agent is built by `New`, which makes an empty guard. Test: `TestResumedSessionStartsWithEmptyRepeatGuard` in `internal/agent` (new): a run that stops for `tool-loop` on a file-backed log, a new Agent on that log, one more identical step does not stop and gives no reminder.
4. **`cycle_end` with `tool-loop`.** The sessions codec stores the reason as text with no list of allowed values (Lead scout: no `continuation-limit` outside `internal/agent`, `internal/acp`, `internal/tui`, `pkg/protocol` in master). One test for each layer:
   - JSONL save and reopen, and usage: `TestToolLoopStopSavesAndResumes` in `internal/agent` (new), with master's JSONL writer on a temporary `ASK_HOME`-style folder (the same writer that `ask -p` uses; see master's `internal/agent/seed_resume_test.go` or `resume_repair_test.go` for the existing file-backed setup). A loop stops for `tool-loop`; the log file holds `CycleClosed` with reason `tool-loop`; a new Agent on the reopened log adds no `interrupted` cycle end (`closeOpenScopes` finds nothing open); the `usage` of the `agent_settled` of the stopped run counts every attempt of the 10 steps.
   - ACP load replay: `TestLoadReplaysToolLoopSessionWithoutReminders` in `internal/acp` (new, next to master's `load_test.go`): `session/load` of a log that stopped for `tool-loop` replays the tool calls with their results, and no reminder text appears as a user message (`historyUpdates` drops system reminders, `internal/acp/load.go:151-156`, merged tree).
   - ACP prompt answer: `TestPromptAnswerCarriesStopReason` (develop) stays unchanged and passes.
   - TUI: the live notice stays covered by `TestTranslateCycleEndReasons` (develop, the `tool-loop` row). A loaded session replays no cycle end for any reason (`internal/acp/load.go:151-156`: entries that are not messages are not sent), so a replayed `tool-loop` stop shows no notice, as for `max-tokens` and `continuation-limit`; no TUI change.
5. **ACP `_meta`.** Master adds no `_meta` on a `session/prompt` answer; it adds `_meta` keys on `session/new`, `session/load` and replay frames, and the error kind `context_overflow`. The leader removes only the route key from a result (`internal/leader/rpc.go:182-201`). Test: `TestStripRouteMetaKeepsStopReason` in `internal/leader` (new): a result with `_meta` holding the route key and `ask.dev/stop` keeps `ask.dev/stop` and loses the route key.

## Steps

0. Check the state: `git status` shows the merge in progress with the nine conflicts; record `git rev-parse HEAD MERGE_HEAD`.
1. **Tests Before.** On each parent, in separate scratch worktrees made by `git worktree add --detach /tmp/merge-parent-<side> <sha>` (remove them at the end of phase 2): `go test ./internal/agent ./cmd/tui ./internal/acp ./internal/leader ./pkg/protocol ./internal/tui ./internal/sessions`, and the race command `go test -race ./internal/agent ./cmd/tui ./internal/leader ./internal/acp ./pkg/protocol`. Save the output of each command per parent. These are the baselines for criterion 3.
2. Resolve the nine files as in the table. Check: `git diff --check`; `rg -n '^(<<<<<<<|=======|>>>>>>>)'` over the tree finds nothing; `go build ./...`.
3. **Tests After, red then green.** Write the six new tests (1, 2, 3, the two of 4, 5). Tests 1, 2 and 5 must fail when their rule is broken; break it, run, record the red run, restore: put `a.repeats = &repeatGuard{}` at the start of `swapContext`, before `a.openSource()` and its error return (test 2 fails); drop the last-cycle condition of the tool-loop line (test 1 fails); make `stripRouteMeta` drop the whole `_meta` (test 5 fails). Tests 3, 4 and the ACP load test pin behavior that the merged code already has; each one names in a comment the regression it catches (a guard that survives a new Agent; a reason or a scope that the codec or `closeOpenScopes` changes).
4. Run on the merge the same two commands as step 1, unchanged: `go test ./internal/agent ./cmd/tui ./internal/acp ./internal/leader ./pkg/protocol ./internal/tui ./internal/sessions` and `go test -race ./internal/agent ./cmd/tui ./internal/leader ./internal/acp ./pkg/protocol`.
5. Commit the merge: `git commit` with a message that says what the merge brings from each side and the trailer `Co-Authored-By: Claude Opus 5.6 <noreply@anthropic.com>`. Do not push.

## Regression gate

Step 4 commands pass, or fail only with a failure (same package and same test name) that is in the saved output of the same command on a parent (step 1). This phase is complete (merge commit `b19c8b28`); its result is recorded in the phase 1 handback. Phase 2 runs the full suites again under the flake rule of its gate, which covers every test that this gate accepted. Every command that a regression gate compares runs with the same text on the merge and on both parents.

## Risks

- A master test that builds a `loop` or `driver` by hand may need the guard; such a test already passes because `reset` and `noNewResultSteps` accept a nil guard. A test that needs `observe` is a sign of a missed path: report it.
- A master golden file in `internal/tui` may show a cycle-end row; a changed golden needs a reason.

## Rollback

`git merge --abort` before the commit; `git reset --hard 52a2688` on the branch after it (the branch is local only).
