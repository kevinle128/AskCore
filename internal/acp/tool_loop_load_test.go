package acp_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"AskCore/internal/acp"
	"AskCore/internal/agent"
	"AskCore/internal/app"
	"AskCore/internal/providers/faux"
	"AskCore/internal/sessions"
	"AskCore/internal/tools"
	"AskCore/pkg/protocol"
)

// Catches a replay that sends the reminders of a tool-loop stop as user text,
// or that loses a call or a result of the stopped cycle. The log is a session
// file, as ask acp writes it.
func TestLoadReplaysToolLoopSessionWithoutReminders(t *testing.T) {
	log, err := app.NewSessionLog(t.TempDir())
	require.NoError(t, err)
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	steps := func() []faux.Step {
		return slices.Repeat([]faux.Step{faux.Reply(faux.ToolCall("echo", map[string]any{"text": "same"}))}, 10)
	}
	factory := func(ctx context.Context, req acp.SessionRequest) (*agent.Agent, error) {
		opts := app.SessionLogOptions{CreateNow: true}
		if req.Resume {
			resumed, err := log.Resume(ctx, req.Cwd, req.ID)
			if err != nil {
				return nil, err
			}
			opts.Resume = resumed.Writer
		}
		return nativeFactory(steps, factoryOption{tools: []tools.Tool{tools.Echo{}}, log: log.NewContext(opts, req.ID, req.Cwd)})(ctx, req)
	}
	p := newStdioPeer(t, adapterConfig(factory), peerOptions{})
	require.Nil(t, p.call("initialize", map[string]any{"protocolVersion": 1}).Error)
	created := p.call("session/new", map[string]any{"cwd": cwd, "mcpServers": []any{}})
	require.Nil(t, created.Error)
	var session struct {
		SessionID string `json:"sessionId"`
	}
	require.NoError(t, json.Unmarshal(created.Result, &session))
	sid := session.SessionID
	prompted := p.call("session/prompt", promptParams(sid, "go"))
	require.Nil(t, prompted.Error)
	require.Contains(t, string(prompted.Result), `"stopReason":"max_turn_requests"`)
	require.Nil(t, p.call("session/close", map[string]any{"sessionId": sid}).Error)

	// The file holds reminders and the stop, so the replay has something to drop.
	stored, err := log.Resume(context.Background(), cwd, sid)
	require.NoError(t, err)
	reminders, reason := 0, ""
	for _, e := range stored.Writer.Entries() {
		switch v := e.(type) {
		case sessions.MessageEntry:
			if u, ok := v.Message.(protocol.UserMessage); ok && protocol.IsSystemReminder(u) {
				reminders++
			}
		case sessions.CycleClosed:
			reason = v.Reason
		}
	}
	require.NoError(t, stored.Writer.Close())
	require.Positive(t, reminders)
	require.Equal(t, "tool-loop", reason)

	p.mu.Lock()
	before := len(p.frames)
	p.mu.Unlock()
	require.Nil(t, p.call("session/load", map[string]any{"sessionId": sid, "cwd": cwd, "mcpServers": []any{}}).Error)

	p.mu.Lock()
	replayed := slices.Clone(p.frames[before:])
	p.mu.Unlock()
	var users, calls, results []string
	for _, f := range replayed {
		if f.Method != "session/update" {
			continue
		}
		var u struct {
			Update struct {
				SessionUpdate string          `json:"sessionUpdate"`
				Status        string          `json:"status"`
				Content       json.RawMessage `json:"content"`
			} `json:"update"`
		}
		require.NoError(t, json.Unmarshal(f.Params, &u))
		switch u.Update.SessionUpdate {
		case "user_message_chunk":
			var content struct {
				Text string `json:"text"`
			}
			require.NoError(t, json.Unmarshal(u.Update.Content, &content))
			users = append(users, content.Text)
		case "tool_call":
			calls = append(calls, u.Update.Status)
		case "tool_call_update":
			results = append(results, u.Update.Status)
		}
	}
	require.Equal(t, []string{"go"}, users, "no reminder is replayed as user text")
	completed := slices.Repeat([]string{"completed"}, 10)
	require.Equal(t, completed, calls)
	require.Equal(t, completed, results)
}
