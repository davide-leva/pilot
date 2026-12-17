package agents

import "testing"

func TestAssistantTerminalInput(t *testing.T) {
	for _, s := range []string{"journal-test\n", "status\n", "repair\n", "verify\n"} {
		if !validAssistantInput(s) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"", "repair", "journal-test example\n", "repair\nstatus\n", "status --help\n", "status\r\n", "\x03", "sh\n"} {
		if validAssistantInput(s) {
			t.Fatal(s)
		}
	}
}
