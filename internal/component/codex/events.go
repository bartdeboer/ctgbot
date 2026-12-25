package codex

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"github.com/bartdeboer/ctgbot/internal/component/agentcommon"
	"github.com/bartdeboer/ctgbot/internal/coremodel"
)

type eventWriter struct {
	usage          coremodel.MessageUsage
	dst            io.Writer
	logf           func(string, ...any)
	onAgentMessage func(string)

	pending bytes.Buffer

	threadID          string
	agentMessage      string
	errorMessage      string
	inputTokens       int
	cachedInputTokens int
	outputTokens      int
}

type codexEvent struct {
	Type     string     `json:"type"`
	ThreadID string     `json:"thread_id"`
	Message  string     `json:"message"`
	Error    codexError `json:"error"`
	Item     codexItem  `json:"item"`
	Usage    codexUsage `json:"usage"`
}

type codexError struct {
	Message string `json:"message"`
}

type codexItem struct {
	Type  string `json:"type"`
	Phase string `json:"phase"`
	Text  string `json:"text"`
}

type codexUsage struct {
	InputTokens       int `json:"input_tokens"`
	CachedInputTokens int `json:"cached_input_tokens"`
	OutputTokens      int `json:"output_tokens"`
}

func newEventWriter(dst io.Writer, logf func(string, ...any), onAgentMessage ...func(string)) *eventWriter {
	w := &eventWriter{dst: dst, logf: logf}
	if len(onAgentMessage) > 0 {
		w.onAgentMessage = onAgentMessage[0]
	}
	return w
}

func (w *eventWriter) Write(p []byte) (int, error) {
	if w == nil {
		return len(p), nil
	}
	if w.dst != nil {
		if _, err := w.dst.Write(p); err != nil {
			return 0, err
		}
	}
	w.pending.Write(p)
	w.drainCompleteLines()
	return len(p), nil
}

func (w *eventWriter) Flush() {
	if w == nil {
		return
	}
	line := strings.TrimSpace(w.pending.String())
	w.pending.Reset()
	if line != "" {
		w.handleLine(line)
	}
}

func (w *eventWriter) ThreadID() string {
	if w == nil {
		return ""
	}
	return w.threadID
}

func (w *eventWriter) AgentMessage() string {
	if w == nil {
		return ""
	}
	return w.agentMessage
}

func (w *eventWriter) ErrorMessage() string {
	if w == nil {
		return ""
	}
	return w.errorMessage
}

func (w *eventWriter) InputTokens() int {
	if w == nil {
		return 0
	}
	return w.inputTokens
}

func (w *eventWriter) CachedInputTokens() int {
	if w == nil {
		return 0
	}
	return w.cachedInputTokens
}

func (w *eventWriter) OutputTokens() int {
	if w == nil {
		return 0
	}
	return w.outputTokens
}

func (w *eventWriter) drainCompleteLines() {
	for {
		data := w.pending.Bytes()
		idx := bytes.IndexByte(data, '\n')
		if idx < 0 {
			return
		}
		line := strings.TrimSpace(string(data[:idx]))
		w.pending.Next(idx + 1)
		if line != "" {
			w.handleLine(line)
		}
	}
}

func (w *eventWriter) handleLine(line string) {
	w.log("codex json %s", line)

	ev, err := parseEvent(line)
	if err != nil {
		w.log("codex json invalid line=%q", line)
		return
	}

	switch ev.Type {
	case "error":
		w.rememberError(ev.Message)
	case "turn.failed":
		w.rememberError(ev.Error.Message)
	case "thread.started":
		w.threadID = strings.TrimSpace(ev.ThreadID)
		if w.threadID != "" {
			w.log("codex json thread started provider_thread_id=%s", w.threadID)
		}
	case "item.completed":
		// Resumed sessions can emit the final answer twice. RunTurn reads it from --output-last-message.
		if ev.Item.Type == "agent_message" && ev.Item.Phase != "final_answer" {
			w.agentMessage = strings.TrimSpace(ev.Item.Text)
			w.log("codex json agent message chars=%d", len(w.agentMessage))
			if isCodexProtocolMessage(w.agentMessage) {
				w.log("codex json suppressed protocol agent message")
				return
			}
			if w.agentMessage != "" && w.onAgentMessage != nil {
				w.onAgentMessage(w.agentMessage)
			}
		}
	case "turn.completed":
		var report struct {
			Usage struct {
				Input  *int64 `json:"input_tokens"`
				Cached *int64 `json:"cached_input_tokens"`
				Output *int64 `json:"output_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(line), &report) == nil {
			w.usage = coremodel.MessageUsage{Scope: "reported turn", InputTokens: agentcommon.SumUsage(report.Usage.Input), CachedInputTokens: agentcommon.SumUsage(report.Usage.Cached), OutputTokens: agentcommon.SumUsage(report.Usage.Output)}
		}

		w.inputTokens = ev.Usage.InputTokens
		w.cachedInputTokens = ev.Usage.CachedInputTokens
		w.outputTokens = ev.Usage.OutputTokens
		w.log("codex json turn completed input_tokens=%d cached_input_tokens=%d output_tokens=%d", w.inputTokens, w.cachedInputTokens, w.outputTokens)
	}
}

func (w *eventWriter) rememberError(message string) {
	message = strings.TrimSpace(message)
	if message != "" {
		w.errorMessage = message
	}
}

func (w *eventWriter) log(format string, args ...any) {
	if w != nil && w.logf != nil {
		w.logf(format, args...)
	}
}

func isCodexProtocolMessage(text string) bool {
	if strings.Contains(text, "<tool_call>") || strings.Contains(text, "<tool_result>") {
		return true
	}
	return isCodexToolArgumentMessage(text)
}

func isCodexToolArgumentMessage(text string) bool {
	payload, ok := leadingJSONObject(strings.TrimSpace(text))
	if !ok {
		return false
	}
	for _, key := range []string{
		"cmd",        // exec_command
		"plan",       // update_plan
		"session_id", // write_stdin / shell session follow-up
	} {
		if _, ok := payload[key]; ok {
			return true
		}
	}
	return false
}

func leadingJSONObject(text string) (map[string]json.RawMessage, bool) {
	if !strings.HasPrefix(text, "{") {
		return nil, false
	}
	depth := 0
	inString := false
	escaped := false
	for i, r := range text {
		if inString {
			if escaped {
				escaped = false
				continue
			}
			switch r {
			case '\\':
				escaped = true
			case '"':
				inString = false
			}
			continue
		}
		switch r {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				var payload map[string]json.RawMessage
				if err := json.Unmarshal([]byte(text[:i+1]), &payload); err != nil {
					return nil, false
				}
				return payload, true
			}
			if depth < 0 {
				return nil, false
			}
		}
	}
	return nil, false
}

func parseEvent(line string) (codexEvent, error) {
	var ev codexEvent
	err := json.Unmarshal([]byte(strings.TrimSpace(line)), &ev)
	return ev, err
}

func extractThreadID(jsonl string) string {
	scanner := bufio.NewScanner(strings.NewReader(jsonl))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		ev, err := parseEvent(line)
		if err != nil {
			continue
		}
		if ev.Type == "thread.started" && strings.TrimSpace(ev.ThreadID) != "" {
			return strings.TrimSpace(ev.ThreadID)
		}
	}
	return ""
}

const errorDetailMax = 4000

func trimErrorDetail(detail string) string {
	detail = strings.TrimSpace(detail)
	if len(detail) <= errorDetailMax {
		return detail
	}
	return strings.TrimSpace(detail[:errorDetailMax]) + "..."
}
