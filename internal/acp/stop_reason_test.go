package acp

import (
	"encoding/json"
	"slices"
	"testing"

	sdk "github.com/coder/acp-go-sdk"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"AskCore/internal/agent"
	"AskCore/internal/providers/faux"
	"AskCore/internal/tools"
	"AskCore/pkg/protocol"
)

// The table lists every cycle reason of the agent loop.
func TestStopReasonMapsCycleReasons(t *testing.T) {
	for reason, want := range map[agent.CycleReason]sdk.StopReason{
		agent.ReasonCompleted:         sdk.StopReasonEndTurn,
		agent.ReasonBlocked:           sdk.StopReasonRefusal,
		agent.ReasonMaxTokens:         sdk.StopReasonMaxTokens,
		agent.ReasonAborted:           sdk.StopReasonCancelled,
		agent.ReasonError:             sdk.StopReasonEndTurn,
		agent.ReasonContinuationLimit: sdk.StopReasonMaxTurnRequests,
		agent.ReasonToolLoop:          sdk.StopReasonMaxTurnRequests,
	} {
		assert.Equal(t, want, stopReason(string(reason)), reason)
	}
}

// ACP has no stop reason for a repeated tool call, so the answer also names
// the cycle reason.
func TestPromptAnswerCarriesStopReason(t *testing.T) {
	registry := &tools.Registry{}
	require.NoError(t, registry.Register(tools.Echo{}, tools.SourceInfo{Kind: "builtin", Name: "echo"}))
	// Ten calls stop the prompt. The eleventh is the one request of the
	// continued run, which stops again.
	steps := func() []faux.Step {
		call := faux.Reply(faux.ToolCall("echo", map[string]any{"text": "same"}))
		return append(slices.Repeat([]faux.Step{call}, 11), faux.Say("done"))
	}
	p := newAdapterPeer(t, testConfig(steps, func(c *agent.Config) { c.Tools = registry }), nil)
	sid := p.start()
	prompt := func(text string) (string, string) {
		var res struct {
			StopReason string                     `json:"stopReason"`
			Meta       map[string]json.RawMessage `json:"_meta"`
		}
		p.ok("session/prompt", promptParams(sid, text), &res)
		return res.StopReason, string(res.Meta["ask.dev/stop"])
	}

	stop, meta := prompt("go")
	assert.Equal(t, "max_turn_requests", stop)
	assert.JSONEq(t, `{"reason":"tool-loop"}`, meta)

	var continued map[string]any
	p.ok(protocol.ACPContinue, map[string]any{"sessionId": sid}, &continued)
	assert.Equal(t, map[string]any{"stopReason": "max_turn_requests", "reason": "tool-loop"}, continued)

	stop, meta = prompt("go on")
	assert.Equal(t, "end_turn", stop)
	assert.JSONEq(t, `{"reason":"completed"}`, meta)
}
