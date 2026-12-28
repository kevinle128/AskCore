package protocol

import "encoding/json"

// Discriminator values of agent events.
const (
	TypeAgentStart          = "agent_start"
	TypeAgentEnd            = "agent_end"
	TypeAutoRetryStart      = "auto_retry_start"
	TypeAutoRetryEnd        = "auto_retry_end"
	TypeAgentSettled        = "agent_settled"
	TypeAgentDisposed       = "agent_disposed"
	TypeQueueUpdate         = "queue_update"
	TypeModelUpdate         = "model_update"
	TypeTurnStart           = "turn_start"
	TypeTurnEnd             = "turn_end"
	TypeCycleStart          = "cycle_start"
	TypeCycleEnd            = "cycle_end"
	TypeAttemptStart        = "attempt_start"
	TypeAttemptEnd          = "attempt_end"
	TypeMessageStart        = "message_start"
	TypeMessageUpdate       = "message_update"
	TypeMessageEnd          = "message_end"
	TypeToolExecutionStart  = "tool_execution_start"
	TypeToolExecutionUpdate = "tool_execution_update"
	TypeToolExecutionEnd    = "tool_execution_end"
	TypeTaskStart           = "task_start"
	TypeTaskUpdate          = "task_update"
	TypeTaskEnd             = "task_end"
)

// Envelope is the sequencing data around every agent event. On the wire it is
// flat: seq, ts, sessionId and runId sit at the same level as the event
// fields and the "type" key.
type Envelope struct {
	Seq       uint64
	TS        int64
	SessionID string
	RunID     string
}

// Env returns the envelope so that an emitter can fill it.
func (e *Envelope) Env() *Envelope { return e }

// Event is one agent event with its envelope. The event structs use pointer
// receivers for Env, so pass and receive them as pointers (for example
// *MessageEnd).
type Event interface {
	EventType() string
	Env() *Envelope
}

// AgentStart opens a run.
type AgentStart struct{ Envelope }

// AgentEnd closes a run and lists the messages that the run added.
type AgentEnd struct {
	Envelope
	Messages  []Message
	WillRetry bool
}

// AutoRetryStart reports the retry selected after a failed attempt.
type AutoRetryStart struct {
	Envelope
	Attempt      int
	MaxAttempts  int
	DelayMs      int64
	ErrorMessage string
}

// AutoRetryEnd reports the result of the retry series.
type AutoRetryEnd struct {
	Envelope
	Success    bool
	Attempt    int
	FinalError string
}

// AgentSettled is the last event of a prompt. It follows agent_end, and a
// reader of the stream waits for it before it sends the next prompt. Usage holds
// the session totals and the context estimate at that moment. It is nil when the
// session has no model attempt.
type AgentSettled struct {
	Envelope
	Usage *UsageTotals
}

// AgentDisposed is the last event of an Agent that was disposed. It follows
// agent_settled of the run that disposal ended. The JSON stream of the CLI does
// not carry it: that stream ends with agent_settled.
type AgentDisposed struct{ Envelope }

// QueueUpdate reports the pending input of an Agent after every change: an
// insert, a claim, a removal or a clear. Steering and FollowUp hold the text of
// the queued messages in queue order. An empty queue is an empty list.
type QueueUpdate struct {
	Envelope
	Steering []string
	FollowUp []string
}

// ModelUpdate reports the model of an Agent after every change, including a
// clear. Provider, ID and API name the model; all three are empty when the
// Agent has no model.
type ModelUpdate struct {
	Envelope
	Provider string
	ID       string
	API      string
}

// TurnStart opens one model response and its tool calls. CycleID names the
// input cycle that the turn belongs to; it is empty when the emitter has none.
type TurnStart struct {
	Envelope
	CycleID string
}

// CycleStart opens one input cycle: the work that one run does for its input,
// from the first turn to the last. A run holds one cycle for each batch of
// input that it takes.
type CycleStart struct {
	Envelope
	CycleID string
}

// CycleEnd closes an input cycle. Reason is one of completed, blocked,
// max-tokens, aborted, error, continuation-limit or tool-loop. Cause is set for
// reason aborted and is one of user, deadline, output, disposed, canceled or
// interrupted (a resumed session closes a cycle that a crash left open). It is
// also set to context_overflow for reason error when the context overflowed.
// Code is set only for reason error: it is the code of the failure that ended
// the cycle (RATE_LIMIT, AUTH, SERVER and so on, or UNKNOWN for an error that
// holds no provider fact).
type CycleEnd struct {
	Envelope
	CycleID string
	Reason  string
	Cause   string
	Code    string
}

// AttemptStart opens one model request. It follows the creation of the
// response stream and comes before the first event that is read from it.
// Number counts the attempts of the session from 1, across cycles and runs.
type AttemptStart struct {
	Envelope
	AttemptID string
	CycleID   string
	Number    int
}

// AttemptEnd closes a model request. Outcome is completed, failed or aborted.
type AttemptEnd struct {
	Envelope
	AttemptID string
	Outcome   string
}

// TurnEnd closes a turn.
type TurnEnd struct {
	Envelope
	CycleID     string
	Message     Message
	ToolResults []ToolResultMessage
}

// MessageStart opens a message. For an assistant message it holds the seed.
type MessageStart struct {
	Envelope
	Message Message
}

// MessageUpdate carries one block event of the assistant message that is
// streaming, and the latest usage. It never holds start, done or error.
type MessageUpdate struct {
	Envelope
	AssistantMessageEvent BlockEvent
	Usage                 Usage
}

// MessageEnd closes a message and holds the final authoritative value.
type MessageEnd struct {
	Envelope
	Message Message
}

// ToolExecutionStart reports that a tool began to run.
type ToolExecutionStart struct {
	Envelope
	ToolCallID string
	ToolName   string
	Args       json.RawMessage
}

// ToolExecutionUpdate carries a partial tool result.
type ToolExecutionUpdate struct {
	Envelope
	ToolCallID    string
	ToolName      string
	Args          json.RawMessage
	PartialResult ToolExecutionResult
}

// ToolExecutionEnd reports the final tool result.
type ToolExecutionEnd struct {
	Envelope
	ToolCallID string
	ToolName   string
	Result     ToolExecutionResult
	IsError    bool
}

// TaskStart reports that a background task began. StartedAt is Unix
// milliseconds.
type TaskStart struct {
	Envelope
	TaskID    string
	Kind      string
	Title     string
	StartedAt int64
}

// TaskUpdate reports the size of the output of a running task. It never holds
// output text, so the event stays small.
type TaskUpdate struct {
	Envelope
	TaskID      string
	OutputBytes int64
	OutputLines int64
}

// TaskEnd reports the terminal state of a task. ExitCode is nil when the task
// has no exit code, and OutputFile is empty when the task has no output file.
// The event does not say how the notice of the task was delivered.
type TaskEnd struct {
	Envelope
	TaskID     string
	Status     string
	ExitCode   *int
	OutputFile string
	DurationMS int64
}

// RawEvent holds an event of a type that this package does not know, for
// example a session-level event. Data is the complete JSON object, envelope
// included. On encode, the Envelope and Type fields replace the envelope keys
// in Data, so an emitter can set seq and runId; the other keys are kept.
type RawEvent struct {
	Envelope
	Type string
	Data json.RawMessage
}

// EventType returns the discriminator.
func (*AgentStart) EventType() string          { return TypeAgentStart }
func (*AutoRetryStart) EventType() string      { return TypeAutoRetryStart }
func (*AutoRetryEnd) EventType() string        { return TypeAutoRetryEnd }
func (*AgentEnd) EventType() string            { return TypeAgentEnd }
func (*AgentSettled) EventType() string        { return TypeAgentSettled }
func (*AgentDisposed) EventType() string       { return TypeAgentDisposed }
func (*QueueUpdate) EventType() string         { return TypeQueueUpdate }
func (*ModelUpdate) EventType() string         { return TypeModelUpdate }
func (*TurnStart) EventType() string           { return TypeTurnStart }
func (*TurnEnd) EventType() string             { return TypeTurnEnd }
func (*CycleStart) EventType() string          { return TypeCycleStart }
func (*CycleEnd) EventType() string            { return TypeCycleEnd }
func (*AttemptStart) EventType() string        { return TypeAttemptStart }
func (*AttemptEnd) EventType() string          { return TypeAttemptEnd }
func (*MessageStart) EventType() string        { return TypeMessageStart }
func (*MessageUpdate) EventType() string       { return TypeMessageUpdate }
func (*MessageEnd) EventType() string          { return TypeMessageEnd }
func (*ToolExecutionStart) EventType() string  { return TypeToolExecutionStart }
func (*ToolExecutionUpdate) EventType() string { return TypeToolExecutionUpdate }
func (*ToolExecutionEnd) EventType() string    { return TypeToolExecutionEnd }
func (*TaskStart) EventType() string           { return TypeTaskStart }
func (*TaskUpdate) EventType() string          { return TypeTaskUpdate }
func (*TaskEnd) EventType() string             { return TypeTaskEnd }
func (e *RawEvent) EventType() string          { return e.Type }

// envelopeWire holds the flat envelope keys. The wire structs embed it so the
// keys stay at the top level of the object.
type envelopeWire struct {
	Seq       uint64 `json:"seq"`
	TS        int64  `json:"ts"`
	SessionID string `json:"sessionId"`
	RunID     string `json:"runId"`
	Type      string `json:"type"`
}

func newEnvelopeWire(e *Envelope, typ string) envelopeWire {
	return envelopeWire{Seq: e.Seq, TS: e.TS, SessionID: e.SessionID, RunID: e.RunID, Type: typ}
}

func (w envelopeWire) envelope() Envelope {
	return Envelope{Seq: w.Seq, TS: w.TS, SessionID: w.SessionID, RunID: w.RunID}
}

// anyMessage adapts the Message interface to encoding/json.
type anyMessage struct{ m Message }

func (a anyMessage) MarshalJSON() ([]byte, error) { return MarshalMessage(a.m) }

func (a *anyMessage) UnmarshalJSON(b []byte) error {
	m, err := UnmarshalMessage(b)
	if err != nil {
		return err
	}
	a.m = m
	return nil
}
