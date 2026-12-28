---
title: "merge-master-into-develop"
description: "Merge origin/master into develop on a separate branch and keep the full behavior of both sides: the tool-loop guard of develop and the session logs, resume, context overflow and usage of master."
status: pending
priority: P1
effort: "6h"
branch: merge/master-into-develop
tags: [merge, agent, sessions, tool-loop]
blockedBy: []
blocks: []
created: 2026-12-28
---

# merge-master-into-develop

Planning mode: `fast` (Lean). Reason: the work is one merge with known parents; the Lead scouted every conflict and every semantic question before this plan. `--tdd`: each phase names its tests before the change and its regression gate. The cross-provider PlanReviewer and the independent cross-provider code Reviewer still apply (Supervisor assignment, 2026-12-28).

## Goal (Supervisor assignment)

Human, verbatim (2026-12-28): "Đọc PR request to dev from master. Và fix các file bị conflict." Goal: a merge of `origin/master` (`87e1584`) into `develop` (`52a2688`) that keeps the full behavior of both sides. Merge base `734773c`.

## Acceptance criteria (Supervisor assignment)

1. No conflict marker in the tree.
2. Every behavior and every test of both sides is kept. Each test that the merge changes has a reason in the handback.
3. `go vet ./...`, golangci-lint and `go test ./...` show no failure that is not also on a parent (a failure is checked on both parents).
4. `go test -race` passes on `internal/agent` and on each package that is changed by hand.
5. `check-conformance-matrix.sh` passes.
6. `python3 .omp/skills/verify-ask/helpers/askv.py loop` passes on the merged build (new-run, doctor, loop, cleanup; needs tmux).
7. `verify-tool-outcomes`: its skill is followed; its sync commit moves only after the model is confirmed.
8. One run of the built `ask` stops for `tool-loop`, then continues with `-c`.

## Where things are

- Worktree: `/Users/dale/.paseo/worktrees/09kf6w9r/merge-master-into-develop` (Paseo workspace `wks_305fc55b702982d7`), branch `merge/master-into-develop` from `develop` `52a2688`.
- State at plan time: `git merge --no-ff --no-commit origin/master` is in progress in the worktree. Nine files have conflicts; all other files merged. `git merge --abort` returns to `52a2688`.
- The main checkout `/Users/dale/Desktop/workspace/opensources/AskCore` holds uncommitted Human work. Nothing of this plan reads into or writes from it, except the read-only collision report of phase 2.

## Phases

| # | Phase | Status |
|---|-------|--------|
| 1 | [Resolve the merge and prove both sides](./phase-01-resolve-and-prove.md) | Completed |
| 2 | [Full checks, scenarios, model sync and collision report](./phase-02-checks-and-scenarios.md) | Pending |

Owner of both phases: one Peer Engineer in the worktree (phase 2 continues the same outcome). Phase 2 needs phase 1.

## Decisions and their sources

| Item | Decision | Source |
|---|---|---|
| Print mode with both stop kinds | One failure line, from the last cycle of the run. An overflow always ends its run (`internal/agent/loop_stage.go:287`, merged tree), so an overflow cycle is always the last cycle: keep master's per-run overflow record as it is, keep develop's last-cycle tool-loop rule, and a run that has both writes only the overflow line | Human F1 "A" (2026-12-27, `plans/261227-1012-agent-tool-loop-guard/plan.md`, Human decisions); master `cmd/tui/headless_wait.go` and `headless_print.go` at `87e1584` |
| Guard on Reset | The guard is replaced in the same critical section that installs the new log; when the open fails, neither the log nor the guard changes | develop `internal/agent/agent.go` (guard lives with the conversation); master `swapContext` (open outside `a.mu`, swap under `a.mu`) |
| Guard on resume | A resumed session starts with an empty guard, as DeepSeek: the guard is in memory only and `New` makes an empty one (`internal/agent/agent.go:199`, merged tree) | D25, Ask follows DeepSeek by default (`plans/260930-2254-pi-feature-inventory-go-roadmap/roadmap.md:77`); DeepSeek `.agents/notes/archived/feature/2026-07-08-repeat-tool-guard.md` at `5badb15`, "Consequences": "Chain state is in-memory only: a session resumed from persistence starts with a fresh chain ... accepted". Supervisor recommends the same. A Human ruling to the contrary would reopen it |
| Merge commit | One merge commit with the trailer `Co-Authored-By: Claude Opus 5.6 <noreply@anthropic.com>`. Any change of the TLA+ model goes into the merge commit. The sync-commit line of `verify-tool-outcomes` cannot name the commit that holds it, so it moves in one second commit, local, on `merge/master-into-develop` only, with nothing in it but that line and the same trailer | Supervisor assignment, verbatim: "make the merge commit there, with trailer \"Co-Authored-By: Claude Opus 5.6 <noreply@anthropic.com>\""; Supervisor clarification (2026-12-28): "Second commit: yes ... with nothing in it but the sync line of verify-tool-outcomes. Use the same trailer."; `.omp/skills/verify-tool-outcomes/SKILL.md` "When the code changed" step 5 |
| Real run (criterion 8) | The built `ask` with the fake model `.omp/skills/verify-ask/helpers/loop_model.py`, offline; no real provider | Supervisor clarification (2026-12-28): "'One real run' means the real ask binary with the fake model loop_model.py, offline. No real provider." |

## Review gate selection (recorded before the candidate round)

- Material questions: (a) does the merge drop any behavior or test of either side, or change one without reason; (b) the five semantic questions of the assignment (print mode, Reset, resume origin, `cycle_end` through codec, replay, usage, ACP and TUI, ACP `_meta`); (c) do the scenario and model checks prove what they claim.
- Mandate: one independent cross-provider Reviewer on the merge commit and the sync commit, after phase 2. Lenses in order: dropped or changed behavior per conflict, the five questions, proof.
- Candidate: the merge commit hash and the sync commit hash on `merge/master-into-develop`.
- Bound: two correction rounds. Corrections amend the merge commit before the sync commit is made again.

## Revision log

- Revision 9 (PlanReviewer round 8, FINDINGS): the test-failure rules of the phase 2 gate are one ordered list (no parent holds the test, then cause in unchanged code, then repeated runs), so exactly one rule decides; each rule says what to report for the p-value.
- Revision 8 (PlanReviewer round 7, FINDINGS): the Fisher test names its direction (merge rate greater than parent rate); a test that no parent holds must pass.
- Revision 7 (PlanReviewer round 6, FINDINGS): every test failure gets the flake check; a fixed rule (60 interleaved runs, one-sided Fisher exact p < 0.05, or a cause in code that neither side changed); comparison with each parent that holds the test, `N/A` otherwise; identities for build, vet, lint and conformance failures; `RUN` arguments of `askv.py`; phase 1 marked completed. Rejected with evidence: the `CHANGELOG.md` finding rests on `~/.codex/AGENTS.md:4`, the Human's guideline for Codex sessions, not a rule of this repository; and the merge commit's `CHANGELOG.md` holds only lines that exist verbatim in a parent and drops none (Lead check on `b19c8b28` against `52a2688` and `87e1584`), so no line was written by hand.
- Revision 6 (phase 1 handback, after agreement): phase 2 gate gets a flake check, interleaved repeated runs of a failing test on the merge and both parents, because phase 1 found tests that fail by timing on master and on the merge; no flake is fixed in the merge.
- Revision 5 (PlanReviewer round 4, FINDINGS; third finding of the same class): every command that a gate compares now runs with the same text on the merge and on both parents (phase 1 step 4 reuses the two commands of step 1), and a failure is matched by package and test name.
- Revision 4 (PlanReviewer round 3, FINDINGS): the race command runs on both parents too (phase 1 step 1, phase 2 step 2), so a race failure is accepted only when the same failure is in a saved parent race output.
- Revision 3 (PlanReviewer round 2, FINDINGS): the regression gate of phase 2 allows a parent failure only for steps 1 to 3, which have a parent baseline; steps 4 to 6 must pass.
- Revision 2 (PlanReviewer `e7bf7d80` round 1, FINDINGS): exact real-run commands; explicit race package list; the resume guard decision now cites D25 and the DeepSeek note; one test per layer for a `tool-loop` stop (JSONL save and reopen, usage, ACP load replay; TUI replay carries no cycle end for any reason); an exact red mutation for the Reset test; the full `go test ./...` and the repository lint command; conformance runs on both parents; Supervisor clarifications on the second commit and the real run. Rejected with evidence: the trailer has a verbatim source in the Supervisor assignment; `CHANGELOG.md` has no rule against a hand edit, and `.claude/skills/ask-docs-sync/SKILL.md` step 4 says "Merge with an existing `[Unreleased]` line".

## Unapproved proposals

None.

<!-- slug: merge-master-into-develop -->
