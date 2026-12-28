package agent_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"AskCore/internal/agent"
	"AskCore/internal/app"
	"AskCore/internal/providers/faux"
	"AskCore/internal/sessions"
	"AskCore/internal/store"
	"AskCore/pkg/protocol"
)

// stoppedSession is a session file, as ask -p writes it, of a run that stopped
// on a repeated tool call.
type stoppedSession struct {
	log     *app.SessionLog
	cwd, id string
	usage   *protocol.UsageTotals
}

func stopOnFile(t *testing.T) stoppedSession {
	t.Helper()
	log, err := app.NewSessionLog(t.TempDir())
	require.NoError(t, err)
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	s := stoppedSession{log: log, cwd: cwd, id: sessions.NewID()}
	r := newLoopRig(t, func(c *agent.Config) {
		c.NewContext = log.NewContext(app.SessionLogOptions{}, s.id, s.cwd)
	}, same("probe"))
	r.a.Subscribe(func(ev protocol.Event) error {
		if settled, ok := ev.(*protocol.AgentSettled); ok {
			s.usage = settled.Usage
		}
		return nil
	})
	step := one("probe", nil).WithUsage(protocol.Usage{Input: 100, Output: 5})

	r.run(t, times(10, step)...)

	require.Equal(t, []string{"tool-loop"}, r.reasons())
	require.NoError(t, r.a.Dispose())
	return s
}

// open reads the file and takes its write lock, as a continued session does.
func (s stoppedSession) open(t *testing.T) store.SessionWriter {
	t.Helper()
	resumed, err := s.log.Resume(context.Background(), s.cwd, s.id)
	require.NoError(t, err)
	return resumed.Writer
}

// Catches a codec change that loses the tool-loop reason, a cycle that the stop
// leaves open (a resume would then close it as interrupted), and a usage total
// that skips a step.
func TestToolLoopStopSavesAndResumes(t *testing.T) {
	s := stopOnFile(t)

	require.NotNil(t, s.usage)
	assert.True(t, s.usage.Complete)
	assert.Equal(t, int64(1000), s.usage.Total.Input)
	assert.Equal(t, int64(50), s.usage.Total.Output)
	log := s.open(t)
	stored := log.Entries()
	var closed []sessions.CycleClosed
	for _, e := range stored {
		if c, ok := e.(sessions.CycleClosed); ok {
			closed = append(closed, c)
		}
	}
	require.Len(t, closed, 1)
	assert.Equal(t, "tool-loop", closed[0].Reason)
	assert.Empty(t, closed[0].Cause)

	newLoopRig(t, withLog(log), same("probe"))

	assert.Equal(t, stored, log.Entries(), "a resume adds nothing to a closed log")
}

// Catches a record of repeated calls that survives a new Agent, for example one
// that is rebuilt from the log. Continue keeps the record in one process, where
// this step stops the cycle again (TestToolLoopResetAndContinue).
func TestResumedSessionStartsWithEmptyRepeatGuard(t *testing.T) {
	s := stopOnFile(t)
	r := newLoopRig(t, withLog(s.open(t)), same("probe"))
	before := reminderTexts(r.a.State().Messages)
	require.NotEmpty(t, before)

	r.p.Set(one("probe", nil), faux.Say("done"))
	require.NoError(t, r.a.Continue(context.Background()))
	require.NoError(t, r.a.WaitForIdle(context.Background()))

	assert.Equal(t, []string{"completed"}, r.reasons())
	assert.Equal(t, 2, r.p.Calls())
	assert.Equal(t, before, r.lastReminders(), "the step gives no new reminder")
}
