package main

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"AskCore/internal/agent"
	"AskCore/internal/pipeline"
	"AskCore/internal/providers"
	"AskCore/internal/providers/faux"
	"AskCore/internal/sessions"
	"AskCore/internal/tools"
	"AskCore/pkg/protocol"
)

const toolLoopLine = "Error: The agent repeated the same tool calls without progress.\n"

// echoCalls is n replies that make the same call, which gets the same result.
func echoCalls(t *testing.T, n int) []modelStep {
	t.Helper()
	return slices.Repeat([]modelStep{call(t, "echo", map[string]any{"text": "same"})}, n)
}

func TestPrintToolLoopStopWritesReason(t *testing.T) {
	t.Parallel()
	m := scriptModel(t, append(echoCalls(t, 12), say("done"))...)

	r := runPrint(t, m, printSpec{})

	assert.Equal(t, 1, r.code)
	assert.Empty(t, r.stdout)
	assert.Equal(t, 1, strings.Count(r.stderr, toolLoopLine), r.stderr)
	assert.Equal(t, 10, m.requestCount())
}

// JSON mode carries the reason in the event stream and keeps its exit rules.
func TestPrintJSONToolLoopStop(t *testing.T) {
	t.Parallel()
	m := scriptModel(t, append(echoCalls(t, 12), say("done"))...)

	r := runPrint(t, m, printSpec{json: true})

	require.Equal(t, 0, r.code, r.stderr)
	var reasons []string
	for _, line := range strings.Split(strings.TrimSpace(r.stdout), "\n") {
		var ev struct {
			Type   string `json:"type"`
			Reason string `json:"reason"`
		}
		require.NoError(t, json.Unmarshal([]byte(line), &ev))
		if ev.Type == "cycle_end" {
			reasons = append(reasons, ev.Reason)
		}
	}
	assert.Equal(t, []string{"tool-loop"}, reasons)
	assert.NotContains(t, r.stderr, toolLoopLine)
	assert.Equal(t, 10, m.requestCount())
}

// The last printed run gives the exit code. The job ends after the first run
// stopped, so its notice starts a run of its own.
func TestPrintToolLoopThenNoticeRunExitsZero(t *testing.T) {
	t.Parallel()
	start := call(t, "bash", map[string]any{"command": "sleep 2; echo late", "run_in_background": true})
	// The job call and the first echo give new results, so the eleventh
	// request is the last one before the stop.
	m := scriptModel(t, slices.Concat([]modelStep{start}, echoCalls(t, 10), []modelStep{say("saw the result")})...)

	r := runPrint(t, m, printSpec{})

	assert.Equal(t, "saw the result\n", r.requireOK(t))
	assert.Equal(t, 1, strings.Count(r.stderr, toolLoopLine), r.stderr)
	require.Equal(t, 12, m.requestCount())
	assert.Contains(t, m.userText(11), "Background job bash-1")
}

// An overflow ends its run, so its cycle is the last one. Print mode writes the
// overflow line only, also when an earlier cycle of the run stopped on a
// repeated tool call.
func TestPrintToolLoopThenOverflowWritesOnlyOverflow(t *testing.T) {
	t.Parallel()
	provider, err := faux.New()
	require.NoError(t, err)
	steps := slices.Repeat([]faux.Step{faux.Reply(faux.ToolCall("echo", map[string]any{"text": "same"}))}, 10)
	provider.Set(append(steps, faux.Say("too much").Err(providers.NewFailure(providers.CodeContextWindow, 400, 0, "prompt is too long", nil)))...)
	registry := providers.NewRegistry()
	registry.RegisterProvider(provider)
	model, ok := provider.Model("faux-1")
	require.True(t, ok)
	toolRegistry := &tools.Registry{}
	require.NoError(t, toolRegistry.Register(tools.Echo{}, tools.SourceInfo{Kind: tools.SourceBuiltin}))
	var ag *agent.Agent
	var batches atomic.Int32
	hooks := pipeline.NewRegistry()
	hooks.OnAfterTool(func(context.Context, pipeline.ToolResultInfo, pipeline.Next[pipeline.ToolResultInfo, *pipeline.AfterToolCallResult]) (*pipeline.AfterToolCallResult, error) {
		// The follow-up waits for the tenth step, the one that stops the cycle,
		// and then starts a second cycle in the same run.
		if batches.Add(1) == 10 {
			_, err := ag.FollowUp(protocol.UserMessage{Content: []protocol.UserBlock{protocol.Text{Text: "more"}}})
			assert.NoError(t, err)
		}
		return nil, nil
	})
	ag, err = agent.New(agent.Config{Registry: registry, Tools: toolRegistry,
		NewContext: func() (sessions.Writer, error) { return &sessions.MemoryLog{}, nil },
		LoopConfig: agent.LoopConfig{Model: model, Pipeline: hooks}})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ag.Dispose()) })
	var reasons []string
	t.Cleanup(ag.Subscribe(func(ev protocol.Event) error {
		if end, ok := ev.(*protocol.CycleEnd); ok {
			reasons = append(reasons, end.Reason)
		}
		return nil
	}))
	var stdout, stderr bytes.Buffer

	code := runHeadless(ag, []string{"go"}, modePrint, &stdout, &stderr, nil)

	assert.Equal(t, []string{"tool-loop", "error"}, reasons)
	assert.Equal(t, 11, provider.Calls())
	assert.Equal(t, 1, code)
	assert.True(t, strings.HasPrefix(stderr.String(), "Context window exceeded:"), stderr.String())
	assert.NotContains(t, stderr.String(), toolLoopLine)
}
