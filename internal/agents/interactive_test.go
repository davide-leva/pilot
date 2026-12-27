package agents

import (
	"bytes"
	"os/user"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestInteractiveAssistant(t *testing.T) {
	id := strings.Repeat("a", 32)
	if cmd, _ := interactiveAssistant("", id); cmd != nil {
		t.Fatal("missing account accepted")
	}
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	cmd, name := interactiveAssistant(u.Username, id)
	if cmd == nil || name != u.Username {
		t.Fatal("wrong account")
	}
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { tty.Close(); cmd.Process.Kill(); cmd.Wait() }()
	chunks := make(chan string, 16)
	go func() {
		defer close(chunks)
		for {
			var b [4096]byte
			n, e := tty.Read(b[:])
			if e != nil {
				return
			}
			chunks <- string(b[:n])
		}
	}()
	expect := func(code string) string {
		var buf bytes.Buffer
		deadline := time.After(2 * time.Second)
		for !strings.Contains(buf.String(), id+";"+code+"\a") {
			select {
			case b, ok := <-chunks:
				if !ok {
					t.Fatal("shell stopped")
				}
				buf.WriteString(b)
			case <-deadline:
				t.Fatalf("prompt timeout %q", buf.String())
			}
		}
		return buf.String()
	}
	expect("0")
	tty.WriteString("\x1b[200~cd /tmp && test -t 0 && false\x1b[201~\r")
	if out := expect("1"); !strings.Contains(out, id+";start\a") {
		t.Fatal(out)
	}
	tty.WriteString("pwd\r")
	if out := expect("0"); !strings.Contains(out, "/tmp\r\n") {
		t.Fatal(out)
	}
}
