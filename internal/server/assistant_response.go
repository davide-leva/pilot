package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"time"
	"unicode"
)

// Send cumulative snapshots so reconnects never duplicate or skip text.
func (t *chatTask) events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	defer rc.SetWriteDeadline(time.Time{})
	tick := time.NewTicker(60 * time.Millisecond)
	defer tick.Stop()
	var prev taskStatus
	var last time.Time
	for {
		s := t.snapshot()
		if !reflect.DeepEqual(s, prev) || time.Since(last) > 10*time.Second {
			data, err := json.Marshal(s)
			if err != nil {
				return
			}
			rc.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err = fmt.Fprintf(w, "data: %s\n\n", data); err != nil || rc.Flush() != nil || s.Done {
				return
			}
			prev, last = s, time.Now()
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

// Hold back the unfinished word (a key or URL may span several chunks).
func (t *chatTask) preview(text string) {
	end := strings.LastIndexFunc(text, unicode.IsSpace)
	if end < 0 || len(text) > 16000 || strings.Contains(strings.ToLower(text), "<think>") || sensitiveInput.MatchString(text) {
		text = ""
	} else {
		text = text[:end]
	}
	t.Lock()
	t.status.Partial = text
	t.Unlock()
}

func (t *chatTask) readModel(body io.Reader, open bool, contentType string) ([]byte, error) {
	if strings.HasPrefix(contentType, "application/json") {
		return io.ReadAll(io.LimitReader(body, 1<<20))
	}
	scanner := bufio.NewScanner(io.LimitReader(body, 8<<20))
	scanner.Buffer(nil, 1<<20)
	var answer strings.Builder
	var calls []json.RawMessage
	hidden := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if open {
			if strings.HasPrefix(line, "{") {
				return []byte(line), nil
			}
			data, ok := strings.CutPrefix(line, "data:")
			if !ok {
				continue
			}
			var event struct {
				Type, Delta string
				Item        struct{ Type, Phase string }
				Response    json.RawMessage
			}
			if json.Unmarshal([]byte(data), &event) != nil {
				return nil, modelFailed
			}
			switch event.Type {
			case "response.output_item.added":
				hidden = event.Item.Type == "function_call" || event.Item.Phase == "commentary"
				if hidden {
					t.preview("")
				}
			case "response.output_text.delta":
				if !hidden {
					answer.WriteString(event.Delta)
				}
			case "response.completed", "response.incomplete":
				return event.Response, nil
			case "response.failed", "error":
				return nil, modelFailed
			default:
				continue
			}
		} else {
			var part struct {
				Error   string
				Done    *bool
				Reason  string `json:"done_reason"`
				Prompt  int64  `json:"prompt_eval_count"`
				Count   int64  `json:"eval_count"`
				Message struct {
					Content string
					Calls   []json.RawMessage `json:"tool_calls"`
				}
			}
			if json.Unmarshal([]byte(line), &part) != nil || part.Error != "" {
				return nil, modelFailed
			}
			if part.Done == nil && answer.Len() == 0 && len(calls) == 0 {
				return []byte(line), nil
			}
			answer.WriteString(part.Message.Content)
			calls = append(calls, part.Message.Calls...)
			if len(calls) > 0 {
				hidden = true
				t.preview("")
			}
			if part.Done != nil && *part.Done {
				return json.Marshal(object{"message": object{"role": "assistant", "content": answer.String(), "tool_calls": calls}, "done_reason": part.Reason, "prompt_eval_count": part.Prompt, "eval_count": part.Count})
			}
		}
		if !hidden && answer.Len() <= 16000 {
			t.preview(answer.String())
		}
	}
	return nil, modelFailed
}
