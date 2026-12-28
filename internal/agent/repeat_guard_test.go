package agent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"AskCore/internal/agent"
	"AskCore/internal/pipeline"
	"AskCore/internal/providers"
	"AskCore/internal/providers/faux"
	"AskCore/internal/sessions"
	"AskCore/internal/tasks"
	"AskCore/internal/tools"
	"AskCore/pkg/protocol"
)

// The reminder texts, written out here so that a change of the words fails.
const (
	wantGentle = "<system-reminder>\nYou are repeating the exact same tool call with identical arguments. " +
		"Carefully analyze the previous result before calling again: if the task is " +
		"not complete, try a different approach or different arguments instead of " +
		"repeating the call.\n</system-reminder>"
	wantNoNewResultTail = "The recent tool calls only repeat calls and results that you already saw. Do not repeat them. Inspect the results that you have and choose a different action, or finish the task if enough evidence has been gathered. After 10 steps without a new result, the run stops."
	wantSameCallsTail   = "You are repeating the same set of tool calls. Carefully analyze the latest results before calling again: if the task is not complete, try a different approach or different arguments instead of repeating the calls."
)

func wantDetailed(tool string, count int, arguments string) string {
	return "<system-reminder>\nRepeated tool call detected:\n- tool: " + tool +
		"\n- consecutive_calls: " + strconv.Itoa(count) +
		"\n- arguments: " + arguments +
		"\nThe repeated calls are not making progress. Do not call this tool with " +
		"these exact arguments again. Inspect the latest result and choose a " +
		"different action, different arguments, or finish the task if enough " +
		"evidence has been gathered.\n</system-reminder>"
}

// probe is a tool that answers each call with what result gives for the count of
// calls so far, from 1.
func probe(name string, result func(n int, raw json.RawMessage) string) *funcTool {
	var calls atomic.Int32
	return &funcTool{name: name, run: func(_ context.Context, _ tools.Context, raw json.RawMessage) (protocol.ToolExecutionResult, error) {
		return textResult(result(int(calls.Add(1)), raw)), nil
	}}
}

// same is a probe that always gives the same result.
func same(name string) *funcTool {
	return probe(name, func(int, json.RawMessage) string { return name + " ok" })
}

// changing is a probe that gives a new result each time.
func changing(name string) *funcTool {
	return probe(name, func(n int, _ json.RawMessage) string { return name + " " + strconv.Itoa(n) })
}

func one(name string, args map[string]any) faux.Step {
	if args == nil {
		args = map[string]any{}
	}
	return faux.Reply(faux.ToolCall(name, args))
}

func rawStep(name, raw string) faux.Step { return faux.Reply(faux.ToolCallRaw(name, "", raw)) }

func times(n int, step faux.Step) []faux.Step {
	return slices.Repeat([]faux.Step{step}, n)
}

func script(parts ...[]faux.Step) []faux.Step { return slices.Concat(parts...) }

func say(text string) []faux.Step { return []faux.Step{faux.Say(text)} }

type loopRig struct {
	p   *faux.Provider
	m   providers.Model
	a   *agent.Agent
	mu  sync.Mutex
	why []string
}

func newLoopRig(t *testing.T, edit func(*agent.Config), ts ...tools.Tool) *loopRig {
	t.Helper()
	p, m := newFaux(t)
	r := &loopRig{p: p, m: m}
	r.a = newAgent(t, p, m, func(c *agent.Config) {
		if len(ts) > 0 {
			c.Tools = registry(t, ts...)
		}
		if edit != nil {
			edit(c)
		}
	})
	t.Cleanup(func() { require.NoError(t, r.a.Dispose()) })
	r.a.Subscribe(func(ev protocol.Event) error {
		if end, ok := ev.(*protocol.CycleEnd); ok {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.why = append(r.why, end.Reason)
		}
		return nil
	})
	return r
}

// reasons is the reason of each cycle that ended.
func (r *loopRig) reasons() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.why)
}

func (r *loopRig) prompt(t *testing.T, text string) {
	t.Helper()
	require.NoError(t, r.a.Prompt(context.Background(), user(text)))
	require.NoError(t, r.a.WaitForIdle(context.Background()))
}

func (r *loopRig) run(t *testing.T, steps ...faux.Step) {
	t.Helper()
	r.p.Set(steps...)
	r.prompt(t, "go")
}

// reminderTexts are the system reminders in msgs, in order.
func reminderTexts(msgs []protocol.Message) []string {
	var out []string
	for _, m := range msgs {
		if u, ok := m.(protocol.UserMessage); ok && protocol.IsSystemReminder(u) {
			out = append(out, resultText(u.Content))
		}
	}
	return out
}

// arrivals maps a step number to the reminders that the request after that step
// holds and the request before it did not. Request k+1 is the first one that can
// hold the reminders of step k, so index k of reqs gives step k.
func arrivals(reqs []faux.Record) map[int][]string {
	out := map[int][]string{}
	seen := 0
	for step, req := range reqs {
		all := reminderTexts(req.Transcript.Messages)
		if len(all) > seen {
			out[step] = all[seen:]
		}
		seen = len(all)
	}
	return out
}

// deepSeekOnly keeps the reminders of the DeepSeek chain.
func deepSeekOnly(texts []string) []string {
	var out []string
	for _, s := range texts {
		if s == wantGentle || strings.Contains(s, "Repeated tool call detected:") {
			out = append(out, s)
		}
	}
	return out
}

// lastReminders are the reminders that the last request holds.
func (r *loopRig) lastReminders() []string {
	reqs := r.p.Requests()
	return reminderTexts(reqs[len(reqs)-1].Transcript.Messages)
}

func stepsOf(a map[int][]string) []int {
	var out []int
	for k := range a {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestRepeatToolReminderThresholds(t *testing.T) {
	r := newLoopRig(t, nil, same("probe"))
	r.run(t, script(times(9, one("probe", map[string]any{"q": "same"})), say("done"))...)

	require.Equal(t, 10, r.p.Calls())
	assert.Equal(t, map[int][]string{
		3: {wantGentle},
		5: {wantDetailed("probe", 5, `{"q":"same"}`)},
		8: {wantDetailed("probe", 8, `{"q":"same"}`)},
	}, arrivals(r.p.Requests()))
	assert.Equal(t, []string{"completed"}, r.reasons())
}

func TestRepeatToolReminderDifferentCallResetsChain(t *testing.T) {
	r := newLoopRig(t, nil, changing("probe"), changing("other"))
	probeCall, otherCall := one("probe", nil), one("other", nil)
	r.run(t, probeCall, probeCall, otherCall, probeCall, probeCall, probeCall, faux.Say("done"))

	assert.Equal(t, map[int][]string{6: {wantGentle}}, arrivals(r.p.Requests()))
}

// runRaw runs one step for each raw argument text of a tool whose result always
// changes, so that only the DeepSeek chain gives reminders.
func runRaw(t *testing.T, raws ...string) *loopRig {
	t.Helper()
	steps := make([]faux.Step, len(raws))
	for i, raw := range raws {
		steps[i] = rawStep("probe", raw)
	}
	r := newLoopRig(t, nil, changing("probe"))
	r.run(t, script(steps, say("done"))...)
	require.Equal(t, len(raws)+1, r.p.Calls())
	require.Equal(t, raws, argumentTexts(r.a.State().Messages), "the loop must get the texts")
	return r
}

func TestRepeatToolReminderCanonicalArguments(t *testing.T) {
	t.Run("property order and number form", func(t *testing.T) {
		r := runRaw(t,
			`{"a":1,"n":{"x":[1,2],"y":null}}`,
			`{"n":{"y":null,"x":[1,2]},"a":1}`,
			`{"a":1.0,"n":{"x":[1,2],"y":null}}`)

		assert.Equal(t, map[int][]string{3: {wantGentle}}, arrivals(r.p.Requests()))
	})

	t.Run("negative zero is zero", func(t *testing.T) {
		r := runRaw(t,
			`{"q":-0,"a":[-0.0],"n":[{"z":-0}]}`,
			`{"q":0,"a":[0],"n":[{"z":0}]}`,
			`{"q":-0.0,"a":[-0],"n":[{"z":-0.0}]}`)

		assert.Equal(t, map[int][]string{3: {wantGentle}}, arrivals(r.p.Requests()))
	})
}

// A lone surrogate decodes to the replacement character, so calls that differ
// only in lone surrogates have one key.
func TestRepeatToolReminderLoneSurrogatesCompareEqual(t *testing.T) {
	r := runRaw(t, `{"q":"\ud800"}`, `{"q":"\ud801"}`, `{"q":"\ud802"}`)

	assert.Equal(t, map[int][]string{3: {wantGentle}}, arrivals(r.p.Requests()))
}

// The reminder shows the canonical text: keys in byte order, and U+2028 as an
// escape.
func TestRepeatToolReminderArgumentTextForm(t *testing.T) {
	for _, tc := range []struct{ name, raw, want string }{
		{"numeric keys", `{"9":2,"b":3,"10":1}`, `{"10":1,"9":2,"b":3}`},
		{"line separator", "{\"q\":\"a\u2028b\"}", `{"q":"a\u2028b"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := runRaw(t, slices.Repeat([]string{tc.raw}, 5)...)

			assert.Equal(t, []string{wantDetailed("probe", 5, tc.want)}, arrivals(r.p.Requests())[5])
		})
	}
}

// A number outside the float64 range does not decode, so the call key keeps the
// argument text. It must not equal the same key with null.
func TestRepeatToolReminderOutOfRangeNumberUsesRawText(t *testing.T) {
	big, null := `{"q":1e999}`, `{"q":null}`

	t.Run("equal texts chain", func(t *testing.T) {
		r := runRaw(t, big, big, big)
		assert.Equal(t, map[int][]string{3: {wantGentle}}, arrivals(r.p.Requests()))
	})

	t.Run("null breaks the chain", func(t *testing.T) {
		r := runRaw(t, big, null, big)
		assert.Empty(t, r.lastReminders())
	})
}

// argumentTexts are the argument texts of the tool calls in msgs.
func argumentTexts(msgs []protocol.Message) []string {
	var out []string
	for _, m := range msgs {
		a, ok := m.(protocol.AssistantMessage)
		if !ok {
			continue
		}
		for _, b := range a.Content {
			if c, ok := b.(protocol.ToolCall); ok {
				out = append(out, string(c.Arguments))
			}
		}
	}
	return out
}

func TestRepeatToolReminderPreviewCap(t *testing.T) {
	detailedAt5 := func(t *testing.T, args string) string {
		t.Helper()
		r := newLoopRig(t, nil, same("probe"))
		r.run(t, script(times(5, rawStep("probe", args)), say("done"))...)
		got := arrivals(r.p.Requests())[5]
		require.Len(t, got, 1)
		return got[0]
	}

	t.Run("600 units", func(t *testing.T) {
		args := `{"q":"` + strings.Repeat("x", 592) + `"}`
		require.Len(t, args, 600)
		got := detailedAt5(t, args)
		assert.Equal(t, wantDetailed("probe", 5, args[:500]+"… (+100 more chars)"), got)
		assert.NotContains(t, got, args)
	})

	t.Run("characters outside the BMP count two units", func(t *testing.T) {
		args := `{"q":"` + strings.Repeat("😀", 300) + `"}`
		got := detailedAt5(t, args)
		assert.Equal(t, wantDetailed("probe", 5, `{"q":"`+strings.Repeat("😀", 247)+"… (+108 more chars)"), got)
	})

	t.Run("calls that differ after the cap do not chain", func(t *testing.T) {
		head := strings.Repeat("x", 500)
		a, b := one("probe", map[string]any{"q": head + "a"}), one("probe", map[string]any{"q": head + "b"})
		r := newLoopRig(t, nil, changing("probe"))
		r.run(t, a, b, a, b, a, b, faux.Say("done"))

		assert.Empty(t, deepSeekOnly(r.lastReminders()))
	})
}

func TestRepeatToolReminderPreviewCutKeepsSurrogatePair(t *testing.T) {
	// The prefix is 6 units, so the emoji takes units 499 and 500.
	args := `{"q":"` + strings.Repeat("x", 493) + "😀tail" + `"}`
	r := newLoopRig(t, nil, same("probe"))
	r.run(t, script(times(5, rawStep("probe", args)), say("done"))...)

	got := arrivals(r.p.Requests())[5]
	require.Len(t, got, 1)
	assert.True(t, utf8.ValidString(got[0]))
	assert.Equal(t, wantDetailed("probe", 5, args[:499]+"… (+8 more chars)"), got[0])
}

func TestRepeatToolReminderPerAgent(t *testing.T) {
	call := one("probe", map[string]any{"q": 1})
	first := newLoopRig(t, nil, same("probe"))
	second := newLoopRig(t, nil, same("probe"))
	first.run(t, script(times(2, call), say("done"))...)
	second.run(t, script(times(3, call), say("done"))...)

	assert.Empty(t, first.lastReminders())
	assert.Equal(t, []string{wantGentle}, second.lastReminders())

	require.NoError(t, first.a.Dispose())
	fresh := newLoopRig(t, nil, same("probe"))
	fresh.run(t, script(times(1, call), say("done"))...)
	assert.Empty(t, fresh.lastReminders())
}

func TestRepeatToolReminderUserInputResets(t *testing.T) {
	call := one("probe", map[string]any{"q": 1})

	t.Run("new prompt", func(t *testing.T) {
		r := newLoopRig(t, nil, same("probe"))
		r.p.Set(call, call, faux.Say("turn one"), call, faux.Say("turn two"))
		r.prompt(t, "go")
		r.prompt(t, "again")

		require.Equal(t, 5, r.p.Calls())
		assert.Empty(t, r.lastReminders())
	})

	t.Run("steering between steps", func(t *testing.T) {
		var a *agent.Agent
		tool := probe("probe", func(n int, _ json.RawMessage) string {
			if n == 2 {
				_, err := a.Steer(user("look again"))
				assert.NoError(t, err)
			}
			return "ok"
		})
		r := newLoopRig(t, nil, tool)
		a = r.a
		r.run(t, script(times(4, call), say("done"))...)

		require.Equal(t, 5, r.p.Calls())
		assert.Contains(t, userTexts(r.a.State().Messages), "look again")
		assert.Empty(t, r.lastReminders())
	})

	t.Run("input that admission rejects", func(t *testing.T) {
		handlers := pipeline.NewRegistry()
		handlers.OnAdmitStep(func(ctx context.Context, in pipeline.AdmitInput, next pipeline.Next[pipeline.AdmitInput, pipeline.AdmitDecision]) (pipeline.AdmitDecision, error) {
			if slices.Contains(userTexts(in.Messages), "refuse me") {
				return pipeline.AdmitDecision{Reject: true}, nil
			}
			return next(ctx, in)
		})
		r := newLoopRig(t, func(c *agent.Config) { c.Pipeline = handlers }, same("probe"))
		r.run(t, call, call, faux.Say("done"))
		r.prompt(t, "refuse me")
		r.p.Set(call, faux.Say("done"))
		_, err := agent.NoticesForTest(r.a).Notify(tasks.NoticeWake, note("task done"))
		require.NoError(t, err)
		require.NoError(t, r.a.WaitForIdle(context.Background()))

		require.Equal(t, []string{"completed", "blocked", "completed"}, r.reasons())
		assert.Empty(t, r.lastReminders())
	})
}

func note(text string) protocol.Message {
	return protocol.CustomMessage{CustomType: "note", Content: []protocol.UserBlock{protocol.Text{Text: text}}, Timestamp: 1}
}

// addContext is an AfterTool handler that adds text after each call.
func addContext(text string) *pipeline.Registry {
	h := pipeline.NewRegistry()
	h.OnAfterTool(func(context.Context, pipeline.ToolResultInfo, nextAfter) (*pipeline.AfterToolCallResult, error) {
		return &pipeline.AfterToolCallResult{AddedContext: []protocol.UserMessage{user(text).(protocol.UserMessage)}}, nil
	})
	return h
}

// terminateOn is an AfterTool handler that asks to terminate on the n-th call.
func terminateOn(n int32) *pipeline.Registry {
	var calls atomic.Int32
	h := pipeline.NewRegistry()
	h.OnAfterTool(func(context.Context, pipeline.ToolResultInfo, nextAfter) (*pipeline.AfterToolCallResult, error) {
		if calls.Add(1) == n {
			return &pipeline.AfterToolCallResult{Terminate: ptr(true)}, nil
		}
		return nil, nil
	})
	return h
}

func TestRepeatToolReminderOtherInputDoesNotReset(t *testing.T) {
	call := one("probe", map[string]any{"q": 1})

	t.Run("context after a tool", func(t *testing.T) {
		r := newLoopRig(t, func(c *agent.Config) { c.Pipeline = addContext("added") }, same("probe"))
		r.run(t, script(times(3, call), say("done"))...)

		assert.Equal(t, []string{wantGentle}, r.lastReminders())
	})

	t.Run("context after a tool without an agent", func(t *testing.T) {
		p, m := newFaux(t)
		p.Set(script(times(3, call), say("done"))...)
		msgs, err := agent.Run(context.Background(), []protocol.Message{user("go")},
			pipeline.AgentContext{Tools: registry(t, same("probe"))}, config(p, m, addContext("added")), (&recorder{}).emit)

		require.NoError(t, err)
		require.Equal(t, 3, count(userTexts(msgs), "added"))
		assert.Equal(t, []string{wantGentle}, reminderTexts(msgs))
	})

	t.Run("wake notice of a task", func(t *testing.T) {
		r := newLoopRig(t, nil, same("probe"))
		r.run(t, call, call, faux.Say("done"))
		r.p.Set(call, faux.Say("done"))
		_, err := agent.NoticesForTest(r.a).Notify(tasks.NoticeWake, note("task done"))
		require.NoError(t, err)
		require.NoError(t, r.a.WaitForIdle(context.Background()))

		assert.Equal(t, []string{wantGentle}, r.lastReminders())
	})

	t.Run("continue", func(t *testing.T) {
		r := newLoopRig(t, func(c *agent.Config) { c.Pipeline = terminateOn(2) }, same("probe"))
		r.run(t, call, call)
		require.Equal(t, 2, r.p.Calls())
		r.p.Set(call, faux.Say("done"))
		require.NoError(t, r.a.Continue(context.Background()))

		assert.Equal(t, []string{wantGentle}, r.lastReminders())
	})
}

func TestRepeatToolReminderCountsDeniedCalls(t *testing.T) {
	handlers := pipeline.NewRegistry()
	handlers.OnBeforeTool(func(context.Context, pipeline.ToolCallInfo, nextBefore) (*pipeline.BeforeToolCallResult, error) {
		return &pipeline.BeforeToolCallResult{Block: true, Reason: "sealed"}, nil
	})
	r := newLoopRig(t, func(c *agent.Config) { c.Pipeline = handlers }, same("probe"))
	r.run(t, script(times(3, one("probe", nil)), say("done"))...)

	assert.Equal(t, map[int][]string{3: {wantGentle}}, arrivals(r.p.Requests()))
}

func TestRepeatToolReminderCountsInvalidAndUnknownCalls(t *testing.T) {
	for name, call := range map[string]faux.Step{
		"unknown tool":      one("nope", nil),
		"invalid arguments": one("echo", nil),
	} {
		t.Run(name, func(t *testing.T) {
			r := newLoopRig(t, nil)
			r.run(t, script(times(3, call), say("done"))...)

			assert.Equal(t, map[int][]string{3: {wantGentle}}, arrivals(r.p.Requests()))
		})
	}
}

func TestRepeatToolReminderCountsFailedHandlerCalls(t *testing.T) {
	handlers := pipeline.NewRegistry()
	handlers.OnBeforeTool(func(context.Context, pipeline.ToolCallInfo, nextBefore) (*pipeline.BeforeToolCallResult, error) {
		panic("handler failed")
	})
	r := newLoopRig(t, func(c *agent.Config) { c.Pipeline = handlers }, same("probe"))
	r.run(t, script(times(3, one("probe", nil)), say("done"))...)

	assert.Equal(t, map[int][]string{3: {wantGentle}}, arrivals(r.p.Requests()))
}

func TestRepeatToolReminderKeepsResultsAndToolContext(t *testing.T) {
	handlers := pipeline.NewRegistry()
	handlers.OnAfterTool(func(context.Context, pipeline.ToolResultInfo, nextAfter) (*pipeline.AfterToolCallResult, error) {
		return &pipeline.AfterToolCallResult{
			Content:      []protocol.UserBlock{protocol.Text{Text: "replaced"}},
			AddedContext: []protocol.UserMessage{user("added").(protocol.UserMessage)},
		}, nil
	})
	r := newLoopRig(t, func(c *agent.Config) { c.Pipeline = handlers }, same("probe"))
	r.run(t, script(times(3, one("probe", nil)), say("done"))...)

	msgs := r.p.Requests()[3].Transcript.Messages
	results := toolResults(msgs)
	require.Len(t, results, 3)
	for _, res := range results {
		assert.Equal(t, "replaced", resultText(res.Content))
		assert.False(t, res.IsError)
	}
	require.GreaterOrEqual(t, len(msgs), 3)
	tail := msgs[len(msgs)-3:]
	assert.IsType(t, protocol.ToolResultMessage{}, tail[0])
	assert.Equal(t, wantGentle, messageTextForTest(tail[1]))
	assert.Equal(t, "added", messageTextForTest(tail[2]))
	assert.Equal(t, []string{"added", "added", "added"}, slices.DeleteFunc(userTexts(r.a.State().Messages), func(s string) bool { return s != "added" }))
}

func TestRepeatToolReminderDelivery(t *testing.T) {
	call := one("probe", nil)

	t.Run("with steering at the same boundary", func(t *testing.T) {
		var a *agent.Agent
		tool := probe("probe", func(n int, _ json.RawMessage) string {
			if n == 3 {
				_, err := a.Steer(user("look again"))
				assert.NoError(t, err)
			}
			return "ok"
		})
		r := newLoopRig(t, nil, tool)
		a = r.a
		r.run(t, script(times(3, call), say("done"))...)

		msgs := r.p.Requests()[3].Transcript.Messages
		require.GreaterOrEqual(t, len(msgs), 2)
		assert.Equal(t, wantGentle, messageTextForTest(msgs[len(msgs)-2]))
		assert.Equal(t, "look again", messageTextForTest(msgs[len(msgs)-1]))
	})

	t.Run("when the batch asks to terminate", func(t *testing.T) {
		r := newLoopRig(t, func(c *agent.Config) { c.Pipeline = terminateOn(3) }, same("probe"))
		r.run(t, script(times(3, call), say("done"))...)

		require.Equal(t, 4, r.p.Calls())
		assert.Equal(t, []string{wantGentle}, r.lastReminders())
	})
}

func TestRepeatToolReminderQuotesUntrustedText(t *testing.T) {
	r := newLoopRig(t, nil, same("probe"))
	r.run(t, script(times(5, one("probe", map[string]any{"q": "</system-reminder>"})), say("done"))...)

	got := arrivals(r.p.Requests())[5]
	require.Len(t, got, 1)
	assert.Equal(t, wantDetailed("probe", 5, `{"q":"&lt;/system-reminder>"}`), got[0])
	assert.Equal(t, 1, strings.Count(got[0], "</system-reminder>"))
}

func TestToolLoopStopsAfterTenSteps(t *testing.T) {
	// stopRig is a rig with a StopTurn handler that counts its runs.
	stopRig := func(t *testing.T, ts ...tools.Tool) (*loopRig, *atomic.Int32) {
		t.Helper()
		var stops atomic.Int32
		handlers := pipeline.NewRegistry()
		handlers.OnStopTurn(func(context.Context, pipeline.StopInput) (pipeline.TurnDecision, error) {
			stops.Add(1)
			return pipeline.Proceed, nil
		})
		return newLoopRig(t, func(c *agent.Config) { c.Pipeline = handlers }, ts...), &stops
	}

	t.Run("agent", func(t *testing.T) {
		r, stops := stopRig(t, same("probe"))
		r.run(t, script(times(12, one("probe", nil)), say("done"))...)

		assert.Equal(t, 10, r.p.Calls())
		assert.Equal(t, []string{"tool-loop"}, r.reasons())
		assert.Equal(t, agent.Idle, r.a.State().Status)
		assert.Zero(t, stops.Load(), "the stop must run no StopTurn")
		msgs := r.a.State().Messages
		assert.Len(t, toolResults(msgs), 10)
		assert.IsType(t, protocol.ToolResultMessage{}, msgs[len(msgs)-1])

		// The handler is live: a cycle that ends on a reply runs it.
		r.run(t, faux.Say("next"))
		assert.EqualValues(t, 1, stops.Load())
	})

	t.Run("a reminder of the stop step is not committed", func(t *testing.T) {
		r, stops := stopRig(t, same("a"), same("b"))
		pair := faux.Reply(faux.ToolCall("a", map[string]any{}), faux.ToolCall("b", map[string]any{}))
		// The last call of step 9 is b, so three more calls of b make its chain
		// due for the gentle reminder at step 10.
		b := faux.ToolCall("b", map[string]any{})
		r.run(t, script(times(9, pair), []faux.Step{faux.Reply(b, b, b)}, say("done"))...)

		assert.Equal(t, 10, r.p.Calls())
		assert.Equal(t, []string{"tool-loop"}, r.reasons())
		assert.Zero(t, stops.Load())
		msgs := r.a.State().Messages
		assert.NotContains(t, reminderTexts(msgs), wantGentle)
		assert.IsType(t, protocol.ToolResultMessage{}, msgs[len(msgs)-1])
	})

	t.Run("loop without an agent", func(t *testing.T) {
		p, m := newFaux(t)
		p.Set(script(times(12, one("probe", nil)), say("done"))...)
		rec := &recorder{}
		_, err := agent.Run(context.Background(), []protocol.Message{user("go")},
			pipeline.AgentContext{Tools: registry(t, same("probe"))}, config(p, m, nil), rec.emit)

		require.NoError(t, err)
		assert.Equal(t, 10, p.Calls())
		var reasons []string
		for _, ev := range rec.events {
			if end, ok := ev.(*protocol.CycleEnd); ok {
				reasons = append(reasons, end.Reason)
			}
		}
		assert.Equal(t, []string{"tool-loop"}, reasons)
	})
}

// assertNoNewResultAt checks that the Ask reminder for no new result arrives
// after the given steps and that no other reminder arrives.
func assertNoNewResultAt(t *testing.T, got map[int][]string, steps ...int) {
	t.Helper()
	require.Equal(t, steps, stepsOf(got))
	for i, count := range []int{3, 5, 8} {
		texts := got[steps[i]]
		require.Len(t, texts, 1)
		assert.Contains(t, texts[0], fmt.Sprintf("Repeated tool steps detected:\n- steps_without_new_result: %d\n", count))
		assert.Contains(t, texts[0], wantNoNewResultTail)
	}
}

func TestToolLoopAlternatingCallsStopAfterElevenSteps(t *testing.T) {
	a, b := faux.ToolCall("a", map[string]any{}), faux.ToolCall("b", map[string]any{})

	t.Run("one call for each step", func(t *testing.T) {
		r := newLoopRig(t, nil, same("a"), same("b"))
		r.run(t, script(slices.Repeat([]faux.Step{faux.Reply(a), faux.Reply(b)}, 7), say("done"))...)

		assert.Equal(t, 11, r.p.Calls())
		assert.Equal(t, []string{"tool-loop"}, r.reasons())
		assertNoNewResultAt(t, arrivals(r.p.Requests()), 4, 6, 9)
	})

	t.Run("one batch in another order each step", func(t *testing.T) {
		r := newLoopRig(t, nil, same("a"), same("b"))
		r.run(t, script(slices.Repeat([]faux.Step{faux.Reply(a, b), faux.Reply(b, a)}, 7), say("done"))...)

		assert.Equal(t, 10, r.p.Calls())
		assert.Equal(t, []string{"tool-loop"}, r.reasons())
		assertNoNewResultAt(t, arrivals(r.p.Requests()), 3, 5, 8)
	})
}

func TestToolLoopChangingResultsNeverStops(t *testing.T) {
	r := newLoopRig(t, nil, changing("probe"))
	r.run(t, script(times(60, one("probe", nil)), say("done"))...)

	assert.Equal(t, 61, r.p.Calls())
	assert.Equal(t, []string{"completed"}, r.reasons())
	assert.Equal(t, []string{wantGentle, wantDetailed("probe", 5, "{}"), wantDetailed("probe", 8, "{}")}, r.lastReminders())
}

func TestToolLoopRepeatedBatchReminds(t *testing.T) {
	r := newLoopRig(t, nil, changing("a"), changing("b"))
	batch := faux.Reply(faux.ToolCall("a", map[string]any{}), faux.ToolCall("b", map[string]any{}))
	r.run(t, script(times(60, batch), say("done"))...)

	assert.Equal(t, 61, r.p.Calls())
	assert.Equal(t, []string{"completed"}, r.reasons())
	got := arrivals(r.p.Requests())
	require.Equal(t, []int{3, 5, 8}, stepsOf(got))
	for _, count := range []int{3, 5, 8} {
		require.Len(t, got[count], 1)
		assert.Contains(t, got[count][0], fmt.Sprintf("Repeated tool steps detected:\n- same_calls_in_a_row: %d\n", count))
		assert.Contains(t, got[count][0], wantSameCallsTail)
	}
}

func TestToolLoopOneReminderPerStep(t *testing.T) {
	t.Run("single repeated call", func(t *testing.T) {
		r := newLoopRig(t, nil, same("probe"))
		r.run(t, script(times(9, one("probe", nil)), say("done"))...)

		assert.Equal(t, map[int][]string{
			3: {wantGentle},
			5: {wantDetailed("probe", 5, "{}")},
			8: {wantDetailed("probe", 8, "{}")},
		}, arrivals(r.p.Requests()))
	})

	t.Run("chain and no new result in one step", func(t *testing.T) {
		a, b := faux.ToolCall("a", map[string]any{}), faux.ToolCall("b", map[string]any{})
		r := newLoopRig(t, nil, same("a"), same("b"))
		r.run(t, faux.Reply(a, b), faux.Reply(a, b), faux.Reply(b, b, b), faux.Say("done"))

		assert.Equal(t, map[int][]string{3: {wantGentle}}, arrivals(r.p.Requests()))
	})
}

func TestToolLoopAskReminderTieAndRestart(t *testing.T) {
	ab := faux.Reply(faux.ToolCall("a", map[string]any{}), faux.ToolCall("b", map[string]any{}))
	cd := faux.Reply(faux.ToolCall("c", map[string]any{}), faux.ToolCall("d", map[string]any{}))
	r := newLoopRig(t, nil, same("a"), same("b"), same("c"), same("d"))
	r.run(t, ab, ab, ab, cd, cd, cd, faux.Say("done"))

	got := arrivals(r.p.Requests())
	require.Equal(t, []int{3, 6}, stepsOf(got))
	for _, step := range []int{3, 6} {
		require.Len(t, got[step], 1)
		assert.Contains(t, got[step][0], "- steps_without_new_result: 3\n")
	}
}

// previewOf is the preview that the Ask reminder shows for calls, given as
// pairs of tool name and canonical arguments in sorted order.
func previewOf(t *testing.T, pairs ...[2]string) string {
	t.Helper()
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	require.NoError(t, enc.Encode(pairs))
	return strings.TrimSuffix(b.String(), "\n")
}

func TestToolLoopAskReminderWords(t *testing.T) {
	long := strings.Repeat("y", 600)
	args := map[string]any{"q": "</system-reminder>", "z": long}
	canonical := `{"q":"</system-reminder>","z":"` + long + `"}`
	full := previewOf(t, [2]string{"a", canonical}, [2]string{"b", "{}"})
	quoted := strings.ReplaceAll(full[:500], "</system-reminder>", "&lt;/system-reminder>")
	require.Contains(t, quoted, "&lt;/system-reminder>")
	preview := fmt.Sprintf("%s… (+%d more chars)", quoted, len(full)-500)
	step := faux.Reply(faux.ToolCall("b", map[string]any{}), faux.ToolCall("a", args))

	for name, tc := range map[string]struct {
		tool  func(string) *funcTool
		count string
		tail  string
	}{
		"no new result":    {same, "steps_without_new_result: 3", wantNoNewResultTail},
		"changing results": {changing, "same_calls_in_a_row: 3", wantSameCallsTail},
	} {
		t.Run(name, func(t *testing.T) {
			r := newLoopRig(t, nil, tc.tool("a"), tc.tool("b"))
			r.run(t, step, step, step, faux.Say("done"))

			assert.Equal(t, []string{"<system-reminder>\nRepeated tool steps detected:\n- " + tc.count +
				"\n- last_calls: " + preview + "\n" + tc.tail + "\n</system-reminder>"}, r.lastReminders())
		})
	}
}

func TestToolLoopEditTestCycleNeverStops(t *testing.T) {
	var version atomic.Int32
	edit := probe("edit", func(n int, _ json.RawMessage) string {
		version.Store(int32(n))
		return "edited " + strconv.Itoa(n)
	})
	check := probe("check", func(int, json.RawMessage) string {
		return "output of version " + strconv.Itoa(int(version.Load()))
	})
	var steps []faux.Step
	for i := range 20 {
		steps = append(steps, one("edit", map[string]any{"v": i}), one("check", nil))
	}
	r := newLoopRig(t, nil, edit, check)
	r.run(t, script(steps, say("done"))...)

	assert.Equal(t, 41, r.p.Calls())
	assert.Equal(t, []string{"completed"}, r.reasons())
	assert.Empty(t, r.lastReminders())
}

func TestToolLoopTerminatingBatchDoesNotStop(t *testing.T) {
	r := newLoopRig(t, func(c *agent.Config) { c.Pipeline = terminateOn(10) }, same("probe"))
	r.run(t, script(times(12, one("probe", nil)), say("done"))...)

	assert.Equal(t, 10, r.p.Calls())
	assert.Equal(t, []string{"completed"}, r.reasons())
}

// at is a probe with one result that runs fn at its n-th call.
func at(n int, fn func()) *funcTool {
	return probe("probe", func(call int, _ json.RawMessage) string {
		if call == n {
			fn()
		}
		return "ok"
	})
}

func count(list []string, s string) int {
	n := 0
	for _, v := range list {
		if v == s {
			n++
		}
	}
	return n
}

func TestToolLoopStopKeepsQueuedInput(t *testing.T) {
	call := one("probe", nil)
	var a *agent.Agent
	tool := at(10, func() {
		_, err := a.Steer(user("steered"))
		assert.NoError(t, err)
		for _, text := range []string{"followed one", "followed two"} {
			_, err = a.FollowUp(user(text))
			assert.NoError(t, err)
		}
	})
	r := newLoopRig(t, nil, tool)
	a = r.a
	r.run(t, script(times(10, call), []faux.Step{call}, say("after steering"), say("after follow up"))...)

	require.Equal(t, []string{"tool-loop", "completed", "completed"}, r.reasons())
	assert.Equal(t, 13, r.p.Calls())
	texts := userTexts(r.a.State().Messages)
	for _, want := range []string{"steered", "followed one", "followed two"} {
		assert.Equal(t, 1, count(texts, want), want)
	}

	r.p.Set(faux.Say("late answer"))
	_, err := r.a.Steer(user("late"))
	require.NoError(t, err)
	require.NoError(t, r.a.WaitForIdle(context.Background()))
	assert.Equal(t, 1, count(userTexts(r.a.State().Messages), "late"))
	assert.Equal(t, 14, r.p.Calls())
}

func customTexts(msgs []protocol.Message) []string {
	var out []string
	for _, m := range msgs {
		if c, ok := m.(protocol.CustomMessage); ok {
			out = append(out, resultText(c.Content))
		}
	}
	return out
}

func TestToolLoopStopKeepsNotice(t *testing.T) {
	call := one("probe", nil)

	t.Run("wake notice", func(t *testing.T) {
		var a *agent.Agent
		tool := at(10, func() {
			_, err := agent.NoticesForTest(a).Notify(tasks.NoticeWake, note("task done"))
			assert.NoError(t, err)
		})
		r := newLoopRig(t, nil, tool)
		a = r.a
		r.run(t, script(times(11, call), say("done"))...)

		assert.Equal(t, []string{"tool-loop", "tool-loop"}, r.reasons())
		assert.Equal(t, 11, r.p.Calls())
		assert.Equal(t, []string{"task done"}, customTexts(r.a.State().Messages))
	})

	t.Run("context notice", func(t *testing.T) {
		var a *agent.Agent
		tool := at(10, func() {
			_, err := agent.NoticesForTest(a).Notify(tasks.NoticeContext, note("quiet task"))
			assert.NoError(t, err)
		})
		r := newLoopRig(t, nil, tool)
		a = r.a
		r.run(t, times(10, call)...)

		require.Equal(t, []string{"tool-loop"}, r.reasons())
		require.Equal(t, 10, r.p.Calls())
		assert.Empty(t, customTexts(r.a.State().Messages))
		r.p.Set(faux.Say("done"))
		r.prompt(t, "next")
		assert.Equal(t, []string{"quiet task"}, customTexts(r.a.State().Messages))
	})
}

func TestToolLoopResetAndContinue(t *testing.T) {
	call := one("probe", nil)

	t.Run("reset", func(t *testing.T) {
		r := newLoopRig(t, nil, same("probe"))
		r.run(t, times(10, call)...)
		retryBusy(t, r.a, r.a.Reset)
		r.run(t, times(10, call)...)

		assert.Equal(t, []string{"tool-loop", "tool-loop"}, r.reasons())
		assert.Equal(t, 20, r.p.Calls())
	})

	t.Run("continue", func(t *testing.T) {
		var changed atomic.Bool
		tool := probe("probe", func(int, json.RawMessage) string {
			if changed.Load() {
				return "new"
			}
			return "ok"
		})
		r := newLoopRig(t, nil, tool)
		r.run(t, times(10, call)...)

		r.p.Set(call, faux.Say("not reached"))
		require.NoError(t, r.a.Continue(context.Background()))
		require.Equal(t, []string{"tool-loop", "tool-loop"}, r.reasons())
		require.Equal(t, 11, r.p.Calls())

		changed.Store(true)
		r.p.Set(call, faux.Say("done"))
		require.NoError(t, r.a.Continue(context.Background()))
		assert.Equal(t, []string{"tool-loop", "tool-loop", "completed"}, r.reasons())
		assert.Equal(t, 13, r.p.Calls())
	})
}

func TestToolLoopStopInterleavings(t *testing.T) {
	call := one("probe", nil)
	ten := times(10, call)

	// onStep10 is a CompleteStep handler that runs fn after the tenth step.
	onStep10 := func(fn func()) *pipeline.Registry {
		var steps atomic.Int32
		h := pipeline.NewRegistry()
		h.OnCompleteStep(func(context.Context, pipeline.Turn) (pipeline.TurnDecision, error) {
			if steps.Add(1) == 10 {
				fn()
			}
			return pipeline.Proceed, nil
		})
		return h
	}

	t.Run("abort", func(t *testing.T) {
		var a *agent.Agent
		handlers := onStep10(func() {
			_, err := a.Steer(user("steered"))
			assert.NoError(t, err)
			_, err = a.FollowUp(user("followed"))
			assert.NoError(t, err)
			_, err = agent.NoticesForTest(a).Notify(tasks.NoticeWake, note("task done"))
			assert.NoError(t, err)
			a.Abort()
		})
		r := newLoopRig(t, func(c *agent.Config) { c.Pipeline = handlers }, same("probe"))
		a = r.a
		r.run(t, ten...)

		require.Equal(t, []string{"aborted"}, r.reasons())
		require.Equal(t, 10, r.p.Calls())
		st := r.a.State()
		assert.Empty(t, st.Steering)
		assert.Empty(t, st.FollowUp)
		assert.Empty(t, customTexts(st.Messages))

		r.p.Set(faux.Say("done"))
		r.prompt(t, "next")
		msgs := r.a.State().Messages
		assert.Equal(t, []string{"task done"}, customTexts(msgs))
		assert.NotContains(t, userTexts(msgs), "steered")
		assert.NotContains(t, userTexts(msgs), "followed")
	})

	t.Run("notify", func(t *testing.T) {
		var a *agent.Agent
		handlers := onStep10(func() {
			_, err := agent.NoticesForTest(a).Notify(tasks.NoticeWake, note("task done"))
			assert.NoError(t, err)
		})
		r := newLoopRig(t, func(c *agent.Config) { c.Pipeline = handlers }, same("probe"))
		a = r.a
		r.run(t, script(ten, say("done"))...)

		assert.Equal(t, []string{"tool-loop", "completed"}, r.reasons())
		assert.Equal(t, 11, r.p.Calls())
		assert.Equal(t, []string{"task done"}, customTexts(r.a.State().Messages))
	})

	t.Run("steer while the run closes", func(t *testing.T) {
		r := newLoopRig(t, nil, same("probe"))
		var once sync.Once
		var runs atomic.Int32
		r.a.Subscribe(func(ev protocol.Event) error {
			switch e := ev.(type) {
			case *protocol.AgentStart:
				runs.Add(1)
			case *protocol.CycleEnd:
				if e.Reason == "tool-loop" {
					once.Do(func() {
						_, err := r.a.Steer(user("steered"))
						assert.NoError(t, err)
					})
				}
			}
			return nil
		})
		r.run(t, script(ten, say("done"))...)

		assert.Equal(t, []string{"tool-loop", "completed"}, r.reasons())
		assert.EqualValues(t, 2, runs.Load())
		assert.Equal(t, 1, count(userTexts(r.a.State().Messages), "steered"))
	})

	t.Run("follow up from the last tool", func(t *testing.T) {
		var a *agent.Agent
		var calls atomic.Int32
		handlers := pipeline.NewRegistry()
		handlers.OnAfterTool(func(context.Context, pipeline.ToolResultInfo, nextAfter) (*pipeline.AfterToolCallResult, error) {
			if calls.Add(1) == 10 {
				_, err := a.FollowUp(user("followed"))
				assert.NoError(t, err)
			}
			return nil, nil
		})
		r := newLoopRig(t, func(c *agent.Config) { c.Pipeline = handlers }, same("probe"))
		a = r.a
		r.run(t, script(ten, say("done"))...)

		assert.Equal(t, []string{"tool-loop", "completed"}, r.reasons())
		assert.Equal(t, 1, count(userTexts(r.a.State().Messages), "followed"))
	})

	t.Run("reset after the stop", func(t *testing.T) {
		log := func() (sessions.Writer, error) { return &sessions.MemoryLog{}, nil }
		r := newLoopRig(t, func(c *agent.Config) { c.NewContext = log }, same("probe"))
		r.run(t, ten...)
		require.NoError(t, r.a.WaitForIdle(context.Background()))
		retryBusy(t, r.a, r.a.Reset)

		// A notice resets nothing, so only a new guard lets this call pass.
		r.p.Set(call, faux.Say("done"))
		_, err := agent.NoticesForTest(r.a).Notify(tasks.NoticeWake, note("task done"))
		require.NoError(t, err)
		require.NoError(t, r.a.WaitForIdle(context.Background()))

		assert.Equal(t, []string{"tool-loop", "completed"}, r.reasons())
		assert.Equal(t, 12, r.p.Calls())
		assert.Empty(t, r.lastReminders())
	})
}
