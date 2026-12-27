package server

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLiveAnswer(t *testing.T) {
	for _, open := range []bool{false, true} {
		task := &chatTask{status: taskStatus{ID: "one"}}
		server := httptest.NewServer(http.HandlerFunc(task.events))
		defer server.Close()
		client := server.Client()
		client.Timeout = 3 * time.Second
		res, err := client.Get(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		r, w := io.Pipe()
		defer w.Close()
		finished := make(chan error, 1)
		go func() {
			raw, err := task.readModel(r, open, "")
			if err == nil && (!json.Valid(raw) || !strings.Contains(string(raw), "Ciao città") || strings.Contains(string(raw), "private")) {
				err = modelFailed
			}
			finished <- err
		}()
		first, last := `{"message":{"thinking":"private","content":"Ciao ci"},"done":false}
`, `{"message":{"content":"ttà"},"done":true,"eval_count":3}
`
		if open {
			first = `data: {"type":"response.reasoning.delta","delta":"private "}
data: {"type":"response.output_text.delta","delta":"Ciao ci"}

`
			last = `data: {"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Ciao città"}]}]}}

`
		}
		io.WriteString(w, first)
		scan := bufio.NewScanner(res.Body)
		for scan.Scan() {
			if strings.Contains(scan.Text(), "private") {
				t.Fatal("unexpected data")
			}
			if strings.Contains(scan.Text(), `"partial":"Ciao"`) {
				break
			}
		}
		if scan.Err() != nil || !strings.Contains(scan.Text(), "Ciao") {
			t.Fatal("missing partial", scan.Err())
		}
		io.WriteString(w, last)
		w.Close()
		if err := <-finished; err != nil {
			t.Fatal(err)
		}
	}
}
func TestPartialFilter(t *testing.T) {
	task := &chatTask{}
	for _, s := range []string{"test sk-1234", "test sk-123456789012345678 ", "test <think>private text ", "test token=123 "} {
		task.preview(s)
		if p := task.snapshot().Partial; p != "" && p != "test" {
			t.Fatal(p)
		}
	}
	if _, err := task.readModel(strings.NewReader(`{"done":false,"message":{"content":"test"}}`), false, ""); err == nil {
		t.Fatal("truncated stream")
	}
}
