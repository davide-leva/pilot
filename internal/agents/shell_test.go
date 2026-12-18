package agents

import (
	"context"
	"os/user"
	"testing"
	"time"
)

func TestShell(t *testing.T) {
	if _, err := shellAccount(""); err == nil {
		t.Fatal("missing opt-in")
	}
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PILOT_TEST_PRIVATE", "hidden")
	result := executeShell(context.Background(), u, "printf 'hello%s' \"$PILOT_TEST_PRIVATE\"; exit 7")
	if !result.Completed || result.ExitCode != 7 || string(result.Output) != "hello" {
		t.Fatal(result)
	}
	result = executeShell(context.Background(), u, "head -c 20000 /dev/zero")
	if !result.Truncated || len(result.Output) != 16384 {
		t.Fatal("unbounded output")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if !executeShell(ctx, u, "sleep 5").Failed || ctx.Err() == nil {
		t.Fatal("missing cancellation")
	}
}
