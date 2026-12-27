package main

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"AskCore/internal/leader"
	"AskCore/pkg/protocol"
)

// ask connect names the cycle reason when the answer of a prompt has it.
func TestConnectPrintsStopReason(t *testing.T) {
	for name, tc := range map[string]struct {
		result map[string]any
		want   string
	}{
		"with a reason": {
			result: map[string]any{
				"stopReason": "max_turn_requests",
				"_meta":      map[string]any{"ask.dev/stop": map[string]any{"reason": "tool-loop"}},
			},
			want: "result session=s1 stop=max_turn_requests reason=tool-loop\n",
		},
		"without a reason": {
			result: map[string]any{"stopReason": "end_turn"},
			want:   "result session=s1 stop=end_turn\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			requestR, requestW := io.Pipe()
			answerR, answerW := io.Pipe()
			var out bytes.Buffer
			c := newLineClient(&leader.Client{Registered: &leader.Registered{
				Writer: leader.NewFrameWriter(requestW, protocol.LeaderMaxFrame),
				Reader: leader.NewFrameReader(answerR, protocol.LeaderMaxFrame),
			}}, &out)
			c.view = "s1"
			go c.readLoop()

			c.prompt("go")
			f, err := leader.NewFrameReader(requestR, protocol.LeaderMaxFrame).Next()
			require.NoError(t, err)
			var req incoming
			require.NoError(t, json.Unmarshal(f.Payload, &req))
			require.Equal(t, "session/prompt", req.Method)
			require.NoError(t, leader.NewFrameWriter(answerW, protocol.LeaderMaxFrame).Write(protocol.LeaderFrame{
				Type:    protocol.LeaderFrameACP,
				Payload: rpcBody(map[string]any{"id": req.ID, "result": tc.result}),
			}))
			c.inflight.Wait()

			assert.Equal(t, tc.want, out.String())
			require.NoError(t, answerW.Close())
			<-c.done
		})
	}
}
