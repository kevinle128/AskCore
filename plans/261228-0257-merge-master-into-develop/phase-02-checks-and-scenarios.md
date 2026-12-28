---
phase: 2
title: "Full checks, scenarios, model sync and collision report"
status: pending
priority: P1
effort: "3h"
dependencies: [1]
---

# Phase 2: Full checks, scenarios, model sync and collision report

## Goal

The merge commit passes the full checks, the loop scenario, the tool-outcome model and one real run that stops and continues; the collision with the Human's uncommitted work is described.

## Steps

1. **Full checks**, at most three commands at once: (a) `go vet ./...`; (b) `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint run ./...`; (c) `go test ./...` as one command, unsplit, with its full output kept. Each failure is run again with the same command on both parent worktrees of phase 1 step 1. A failure that is on neither parent is a merge defect: fix it in the merge commit (`git commit --amend`) and report it.
2. **Race**: `go test -race ./internal/agent ./cmd/tui ./internal/leader ./internal/acp ./pkg/protocol`, plus each other package that phase 1 changed by hand (list them from `git diff --name-only` of the merge against both parents). Run the same race command on both parent worktrees and save the output; for a package that phase 1 step 1 did not cover, run its race test on the parents now.
3. **Conformance**: `plans/261006-0933-lifecycle-event-pipeline-redesign/check-conformance-matrix.sh --dry-run`, `... 12` and `... all`, on the merge and on both parent worktrees (the master parent has no phase 12 rows, so `12` is expected to report no rows there). On the merge each must exit 0. A failure of `all` on the merge is accepted only when the same failure is in the saved output of a parent; report it.
4. **Loop scenario** (verify-ask skill): build `ask` from the merge commit as the skill says. With `S=.omp/skills/verify-ask/helpers/askv.py`: `RUN=$(python3 $S new-run | python3 -c 'import json,sys; print(json.load(sys.stdin)["run"])')`, then `python3 $S doctor "$RUN"`, `python3 $S loop "$RUN"`, `python3 $S cleanup "$RUN"` (`askv.py:5-9`; `SKILL.md:40,88`). Needs tmux. Keep the evidence path.
5. **Real run and continue** (offline; Supervisor clarification). Let `S=.omp/skills/verify-ask/helpers/askv.py`, `BIN` the `ask` that step 4 built (the path that `new-run` prints as `bin`).
   1. `python3 $S new-run` → take `run`, `home`, `work`; `D=/tmp/askv-<run>`.
   2. Start the fake model as `askv.py loop` does (`.omp/skills/verify-ask/helpers/askv.py:144-146`): `python3 -I .omp/skills/verify-ask/helpers/loop_model.py 0 $D/requests.jsonl` in the background; its first stdout line is the port. Record its PID.
   3. Write `$home/models.json` with mode `0600`: `{"providers":{"local":{"baseUrl":"http://127.0.0.1:<port>/v1","api":"openai-completions","apiKey":"x","models":[{"id":"same"}]}}}` (the form of `askv.py:149-153`).
   4. Environment as `askv.py` builds it (`child_env`, `askv.py:34-40`, and `:156`): no `ASK_*` and no credential variables from the parent, then `ASK_HOME=$home`, `HOME=$D`, `ASK_DISABLE_MODEL_REFRESH=1`; working folder `$work`.
   5. `$BIN -p --model local/same "work on it"`: exit 1, stderr has `Error: The agent repeated the same tool calls without progress.`, and the model log has 10 requests. One session file exists under `$home/sessions/`.
   6. `$BIN -p -c "say done"`: exit 0, stdout has the plain answer; the same session file grew (no second session file); it holds the `CycleClosed` with reason `tool-loop` and, after it, the new cycle that ends `completed`. The continued run used the model of the log (`local/same`) without `--model`.
   7. Kill the PID of step 2 (only that PID), then `python3 $S cleanup <run>`. Keep the commands, outputs and the session file in the evidence folder.
6. **Tool-outcome model** (verify-tool-outcomes skill): follow "When the code changed" for the covered files that the merge changed (`internal/agent/tool_repair.go`, `internal/agent/agent.go` `execute`). Mirror each hunk in `model/ToolBatch.tla` or say why it is outside the model (for example, the skipped repair on a lost writer and `closeOpenScopes` at open). A model change, and any change of `verify.py` mutants, goes into the merge commit (`git commit --amend`). Run `verify.py` and `verify.py mutants` on the merge commit. Only when both pass: set the sync commit in `.omp/skills/verify-tool-outcomes/SKILL.md` to the merge commit hash and make one second commit, local, on `merge/master-into-develop` only, with nothing in it but that line, and the trailer `Co-Authored-By: Claude Opus 5.6 <noreply@anthropic.com>`. Then `verify.py` must say `IN SYNC`.
7. **Collision report** (read only, no file of the main checkout changes): for `cmd/tui/connect_test.go`, `internal/app/leader_routing_test.go` and `internal/jobs/table.go`, compare the hunks of `git -C /Users/dale/Desktop/workspace/opensources/AskCore diff -- <file>` (the Human's uncommitted change against `develop`) with the hunks of `git diff 734773c origin/master -- <file>`. For each file say whether the hunks overlap, and what a later move of `develop` to the merge would make of them. Do not resolve anything, do not copy those files anywhere.
8. Remove the parent worktrees of phase 1 step 1 (`git worktree remove`), the scratch homes of `askv.py`, and any process that this phase started.

## Regression gate

Identity of a failure, for steps 1 to 3: a test failure is its package and test name; a build or compile failure is its package and the first compiler diagnostic (file and message, without the line number); a `go vet` finding is its package and diagnostic text; a lint finding is its linter, file and message; a conformance failure is the command and the row or error line it prints.

1. A failure that is not a test failure (build, vet, lint, conformance) passes the gate only when the same identity is in the saved output of the same command, with the same text, on a parent. Else it is a merge defect: fix it in the merge commit and report it.
2. Every test failure of steps 1 to 3 on the merge, whether or not a saved parent output shows it, is classified by the first rule that applies, in this order:
   1. **No parent holds the test.** Check with `git grep -n 'func <Test>(' <sha> -- <pkg>` on `52a2688` and `87e1584`. Such a test (for example the tests that phase 1 added) must pass: any failure is a merge defect. Report `parents: N/A, p-value: N/A (no parent holds the test)`.
   2. **Cause in code that neither side changed.** At least one parent holds the test, the cause is shown with a trace to file:line, and both `git diff --stat 734773c 52a2688 -- <file>` and `git diff --stat 734773c 87e1584 -- <file>` are empty for every file on that trace. Then it is pre-existing without repeated runs. Report the cause, the trace and `p-value: N/A (cause in unchanged code, runs skipped)`. `TestACPE2ERequestCancel` is in this class (phase 1 handback: `cmd/tui/headless_faux.go:67-69`, where `p.Set` and `p.Stream` are two locked steps on one shared faux provider).
   3. **Repeated runs.** Run `go test [-race when the failing command had it] ./<pkg> -run '^<Test>$' -count=1` 60 times on the merge and 60 times on each parent that holds the test, interleaved one run at a time (merge, develop, master, merge, ...), with no other test suite running. A parent that does not hold the test is `N/A`. Let `m` be the merge failure count and `p` the highest failure count among the parents that hold the test. It is a merge regression when `p = 0` and `m > 0`, or when a one-sided Fisher exact test with the alternative "the merge failure rate is greater than the parent failure rate" (`m/60` against `p/60`) gives `p-value < 0.05`. Else it is pre-existing, which means "no regression detected at 60 runs", not "proven equal". Report `m`, each parent count and the p-value.
   - Known before this phase (phase 1 handback): `TestPrintMonitorFractionalTimeoutDoesNotSelectDefault`, `TestInteractiveSessionGone`, `TestInteractiveContinueShowsOldConversation`.
   - No flake is fixed in the merge; each one goes to the Lead as separate work.
3. Steps 4, 5 and 6 have no parent baseline and must pass on the merge: a failure there is BLOCKED and goes to the Lead with its transcript.

## Risks

- `askv.py loop` predates master's session logs; a print run now saves a session under the run's home. If a step of `loop` fails because of a session file (for example `session_in_use` between print and connect), that is a merge finding: report it with the transcript before any change of the helper.
- The model check needs `java`; a missing `java` is BLOCKED, not skipped.

## Rollback

Drop the sync commit with `git reset --hard <merge commit>`; amend or reset the merge commit as in phase 1.
