package agents

import "testing"

func TestAssistantTerminalInput(t *testing.T) {
	for _, s := range []string{"status\n", "repair\n", "verify\n"} {
		if !validAssistantInput(s) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"", "repair", "repair\nstatus\n", "status --help\n", "status\r\n", "\x03", "sh\n"} {
		if validAssistantInput(s) {
			t.Fatal(s)
		}
	}
}
