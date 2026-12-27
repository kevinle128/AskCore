package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
