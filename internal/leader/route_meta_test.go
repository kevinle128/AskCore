package leader

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"AskCore/pkg/protocol"
)

// The router removes only its route key from a result, so the stop reason of a
// session/prompt answer reaches the client.
func TestStripRouteMetaKeepsStopReason(t *testing.T) {
	m, err := parseMessage(json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":{"stopReason":"max_turn_requests","_meta":{"` +
		protocol.ACPRouteMetaKey + `":{"clientId":"c1"},"` + protocol.ACPStopMetaKey + `":{"reason":"tool-loop"}}}}`))
	require.NoError(t, err)

	out := stripRouteMeta(m)

	assert.JSONEq(t, `{"jsonrpc":"2.0","id":1,"result":{"stopReason":"max_turn_requests","_meta":{"`+
		protocol.ACPStopMetaKey+`":{"reason":"tool-loop"}}}}`, string(out))
}
