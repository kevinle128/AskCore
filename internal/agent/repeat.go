package agent

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"AskCore/pkg/protocol"
)

const (
	// The DeepSeek chain gives a reminder at these three counts and at no later
	// one (packages/bundle/base/cordis.patch.yml, thresholds [3, 5, 8], commit
	// 5badb15). The first count gets the gentle text. The Ask reminder uses the
	// same three counts.
	repeatGentleAt = 3
	repeatSecondAt = 5
	repeatLastAt   = 8
	// repeatPreviewUnits is the argument preview cap of the same DeepSeek
	// bundle, in UTF-16 code units.
	repeatPreviewUnits = 500
	// repeatStopSteps is the number of steps in a row with no new tool result
	// that stops a cycle. DeepSeek only reminds; Ask also stops.
	repeatStopSteps = 10
)

// The two DeepSeek reminder texts are copied as they are from
// packages/guard/repeat-tool-reminder/src/index.ts of DeepSeek Harness, commit
// 5badb15. MIT License, Copyright (c) 2026 DeepSeek.
const (
	gentleReminder = "You are repeating the exact same tool call with identical arguments. " +
		"Carefully analyze the previous result before calling again: if the task is " +
		"not complete, try a different approach or different arguments instead of " +
		"repeating the call."
	detailedReminderHead = "Repeated tool call detected:\n- tool: "
	detailedReminderTail = "\nThe repeated calls are not making progress. Do not call this tool with " +
		"these exact arguments again. Inspect the latest result and choose a " +
		"different action, different arguments, or finish the task if enough " +
		"evidence has been gathered."
)

// The Ask reminder texts. The DeepSeek chain sees only one call that repeats
// back to back. These texts cover a set of calls that repeats and calls that
// only give results the model has already seen.
const (
	stepsReminderHead      = "Repeated tool steps detected:\n- "
	noNewResultReminder    = "\nThe recent tool calls only repeat calls and results that you already saw. Do not repeat them. Inspect the results that you have and choose a different action, or finish the task if enough evidence has been gathered. After 10 steps without a new result, the run stops."
	sameCallsReminder      = "\nYou are repeating the same set of tool calls. Carefully analyze the latest results before calling again: if the task is not complete, try a different approach or different arguments instead of repeating the calls."
	noNewResultCounterName = "steps_without_new_result: "
	sameCallsCounterName   = "same_calls_in_a_row: "
)

// repeatGuard finds tool calls that repeat in one conversation. The zero value
// is ready to use. Only the goroutine of the active run uses it.
type repeatGuard struct {
	// chainKey and chainCount are the DeepSeek chain: the key of the last call
	// and the number of calls in a row that had it.
	chainKey   string
	chainCount int
	// seen holds a digest of each call and result pair since the last reset.
	seen map[[sha256.Size]byte]bool
	// stale counts the steps in a row that gave no new pair. It is 1 at a step
	// with a new pair.
	stale int
	// batch is the sorted call keys of the last step, and sameBatch counts the
	// steps in a row that had those keys, with any results.
	batch     string
	sameBatch int
}

// reset forgets all calls. A loop that was built without newLoop has no guard.
func (g *repeatGuard) reset() {
	if g != nil {
		*g = repeatGuard{}
	}
}

// noNewResultSteps is 1 after a step with a new result, and one more for each
// step after it with no new result.
func (g *repeatGuard) noNewResultSteps() int {
	if g == nil {
		return 0
	}
	return g.stale
}

// observe records one tool batch, in call order, and returns the reminders of
// the step: those of the DeepSeek chain first, else at most one Ask reminder.
func (g *repeatGuard) observe(calls []protocol.ToolCall, results []protocol.ToolResultMessage) []string {
	var reminders, keys []string
	fresh := false
	for _, c := range calls {
		// The results are in call order. A call with no result does not count.
		if len(results) == 0 || results[0].ToolCallID != c.ID {
			continue
		}
		result := results[0]
		results = results[1:]

		canonical := canonicalArguments(c.Arguments)
		key := compactJSON([2]string{c.Name, canonical})
		keys = append(keys, key)
		if key == g.chainKey {
			g.chainCount++
		} else {
			g.chainKey, g.chainCount = key, 1
		}
		if text := chainReminder(c.Name, g.chainCount, canonical); text != "" {
			reminders = append(reminders, text)
		}
		if pair := pairDigest(key, result); !g.seen[pair] {
			if g.seen == nil {
				g.seen = map[[sha256.Size]byte]bool{}
			}
			g.seen[pair] = true
			fresh = true
		}
	}
	if len(keys) == 0 {
		return nil
	}
	if fresh {
		g.stale = 1
	} else {
		g.stale++
	}
	slices.Sort(keys)
	if batch := "[" + strings.Join(keys, ",") + "]"; batch == g.batch {
		g.sameBatch++
	} else {
		g.batch, g.sameBatch = batch, 1
	}
	if len(reminders) == 0 {
		if text := g.stepsReminder(); text != "" {
			reminders = append(reminders, text)
		}
	}
	return reminders
}

// stepsReminder is the Ask reminder of the last step, or "" when its counters
// are at no threshold.
func (g *repeatGuard) stepsReminder() string {
	count := max(g.sameBatch, g.stale)
	if !isThreshold(count) {
		return ""
	}
	name, tail := sameCallsCounterName, sameCallsReminder
	if g.stale == count {
		name, tail = noNewResultCounterName, noNewResultReminder
	}
	var r protocol.ReminderText
	r.Frame(stepsReminderHead + name + strconv.Itoa(count) + "\n- last_calls: ")
	r.Quote(previewText(g.batch))
	r.Frame(tail)
	return r.String()
}

// chainReminder is the DeepSeek reminder for a call that is the count-th in a
// row, or "" when count is no threshold.
func chainReminder(tool string, count int, canonical string) string {
	if !isThreshold(count) {
		return ""
	}
	var r protocol.ReminderText
	if count == repeatGentleAt {
		r.Frame(gentleReminder)
		return r.String()
	}
	r.Frame(detailedReminderHead)
	r.Quote(tool)
	r.Frame("\n- consecutive_calls: " + strconv.Itoa(count) + "\n- arguments: ")
	r.Quote(previewText(canonical))
	r.Frame(detailedReminderTail)
	return r.String()
}

func isThreshold(count int) bool {
	return count == repeatGentleAt || count == repeatSecondAt || count == repeatLastAt
}

// canonicalArguments is the form of the arguments that the call key compares:
// the JSON value with sorted object keys and float64 numbers, as JSON.parse
// reads it, with -0 written as 0. Arguments that do not decode stay as raw
// text. A logged call always has a JSON object, so only a number outside the
// float64 range, such as 1e999, gets here. JavaScript reads it as Infinity and
// writes null; Ask keeps the text, so that it does not equal a real null.
func canonicalArguments(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	return compactJSON(dropNegativeZero(v))
}

// dropNegativeZero replaces -0 with 0 in a decoded JSON value, in place.
// JSON.stringify writes -0 as 0, but Go keeps the sign, so calls that differ
// only in it would get two keys.
func dropNegativeZero(v any) any {
	switch t := v.(type) {
	case float64:
		if t == 0 {
			return float64(0)
		}
	case []any:
		for i := range t {
			t[i] = dropNegativeZero(t[i])
		}
	case map[string]any:
		for k := range t {
			t[k] = dropNegativeZero(t[k])
		}
	}
	return v
}

// compactJSON encodes v on one line without HTML escapes. v holds only strings,
// decoded JSON values and content blocks, which all encode.
func compactJSON(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic("agent: encode tool call for the repeat guard: " + err.Error())
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// pairDigest identifies a call and its result as the model gets them: the
// content and the error flag. The call ID is left out: it is new for each call,
// so with it no pair would repeat.
func pairDigest(key string, r protocol.ToolResultMessage) [sha256.Size]byte {
	return sha256.Sum256([]byte(compactJSON(struct {
		Key     string
		Content []protocol.UserBlock
		IsError bool
	}{key, r.Content, r.IsError})))
}

// previewText cuts s after repeatPreviewUnits UTF-16 code units and says how
// many units it left out. It never cuts a surrogate pair: a Go string cannot
// hold half of one.
func previewText(s string) string {
	units, keptUnits, cut := 0, 0, -1
	for i, r := range s {
		n := utf16.RuneLen(r)
		if cut < 0 && units+n > repeatPreviewUnits {
			cut, keptUnits = i, units
		}
		units += n
	}
	if cut < 0 {
		return s
	}
	return s[:cut] + "… (+" + strconv.Itoa(units-keptUnits) + " more chars)"
}
