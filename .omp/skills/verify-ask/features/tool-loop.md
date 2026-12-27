# Repeated tool calls

When a model calls the same tools again and again, Ask reminds it after the third, fifth and eighth repeat. After 10 steps with no new tool result Ask stops the run and each client shows why. Calls with changing results get the reminders only.

## Sub-features

- `loop-same` one call with the same result: reminders, then a stop after 10 steps.
- `loop-alternate` A, B, A, B with the same results: a stop after 11 steps, because the first two steps are new.
- `loop-changing` one call, or one batch of calls, with changing results: reminders and no stop.
- `loop-queued` a follow-up message that waits at the stop still runs.
- `loop-reason` the reason in print mode, `--mode json`, ACP, `ask connect` and the TUI.

## How to get to it (user POV)

- Give any prompt to a model that gets stuck, in `ask`, `ask -p`, `ask connect`, or an editor over `ask acp`.
- The faux provider cannot repeat a call without end. The recipe uses a fake local model from the user `models.json`.

## Driving it with askv.py

Preconditions: a fresh `new-run`, `doctor` printed `OK`. The TUI check needs `tmux`; without it the result has `"skipped"` and the TUI is not verified.

- **All of it.** Run `python3 $S loop $RUN` (about 20 s). It prints one entry for each check with `"ok"`, then `OK`, and exits `0`. A wrong value prints `want` next to `got`, then `FAIL <names>`, and exits `1`.
- **What it reads.** `helpers/loop_model.py` logs each request that the model gets. `steps` is the number of requests of the loop. `reminder_before_request` `[4, 6, 9]` means that the reminders came after steps 3, 5 and 8.
- **Print.** `loop-same` and `loop-alternate` exit `1` with `Error: The agent repeated the same tool calls without progress.` on stderr. `loop-changing` runs to the 40-step cap of the fake model and exits `0`.
- **JSON.** Exit `0`, one `cycle_end` with reason `tool-loop`.
- **ACP.** `stopReason` `max_turn_requests` with `_meta["ask.dev/stop"].reason` `tool-loop`. With a queued message the run goes on, so the answer is `end_turn` and `completed`.
- **Connect.** `result session=... stop=max_turn_requests reason=tool-loop`.
- **TUI.** The notice `Error (tool-loop): The agent repeated the same tool calls without progress.` with `Send a prompt to go on.`
- **The check can fail.** Build the parent of the feature, `e677349`, to another folder as `ask`, and run with `ASKV_BIN` set to it: every check fails.
- **Proof.** `loop.json`, `loop-*-requests.json` (the reminder texts are in them), `loop-connect.txt` and `loop-tui.txt` in the evidence folder.

## Gotchas

- `defaultModel` needs the full form `provider/id@api`. With a wrong value Ask picks another model and says so only in a warning. The recipe offers one model instead.
- A background notice that arrives exactly at the stop is not driven here. The Go test `TestPrintToolLoopThenNoticeRunExitsZero` covers a notice after the stop, and `TestToolLoopStopKeepsNotice` covers one at the stop.
- This does not show that a real model follows the reminders.
