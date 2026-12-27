package server

import (
	"context"
	pb "pilot/api/proto"
	"pilot/internal/agents"
	"strings"
	"testing"
	"time"
)

func TestSharedTerminal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	term := &agents.Terminal{Input: make(chan *pb.TerminalInput, 8), Output: make(chan *pb.TerminalOutput, 16), Done: make(chan struct{})}
	s := &sharedPTY{id: strings.Repeat("a", 32), host: 1, ctx: ctx, cancel: cancel, terminal: term, commands: make(chan liveCommand), viewers: make(chan viewer)}
	go s.run()
	read := func() *pb.TerminalInput {
		select {
		case msg := <-term.Input:
			return msg
		case <-ctx.Done():
			t.Fatal("missing terminal input")
			return nil
		}
	}
	first := read()
	if !first.Assistant || first.PromptId != s.id {
		t.Fatal("wrong session")
	}
	term.Output <- &pb.TerminalOutput{Ready: true, Account: "user"}
	prefix := "\x1b]777;" + s.id + ";"
	output := func(text string) { term.Output <- &pb.TerminalOutput{Output: []byte(text)} }
	output(prefix + "0\auser$ ")
	c := liveCommand{"pwd", make(chan *pb.TerminalOutput, 1)}
	select {
	case s.commands <- c:
	case <-ctx.Done():
		t.Fatal("missing prompt")
	}
	if !strings.Contains(string(read().Input), "pwd") {
		t.Fatal("not the AI command")
	}
	output("pwd\r\n" + prefix[:8])
	output(prefix[8:] + "start\a/tmp\r\n" + prefix + "0\auser$ ")
	select {
	case res := <-c.result:
		if res == nil || string(res.Output) != "/tmp\r\n" || res.ExitCode != 0 {
			t.Fatal(res)
		}
	case <-ctx.Done():
		t.Fatal("no command result")
	}
	g := consoleGrant{shells: map[int64]*sharedPTY{1: s}}
	if _, err := g.attach(ctx, 1, "other"); err == nil {
		t.Fatal("wrong terminal attached")
	}
	viewer, err := g.attach(ctx, 1, s.id)
	if err != nil {
		t.Fatal(err)
	}
	if !(<-viewer.Output).Ready || string((<-viewer.Output).Output) != "user$ pwd\r\n/tmp\r\nuser$ " {
		t.Fatal("replay")
	}
	viewer.Input <- &pb.TerminalInput{Input: []byte("echo test\r")}
	if string(read().Input) != "echo test\r" {
		t.Fatal("operator input lost")
	}
	s.commands <- c
	if <-c.result != nil {
		t.Fatal("overlapping input")
	}
	output("test\r\n")
	if string((<-viewer.Output).Output) != "test\r\n" {
		t.Fatal("live output lost")
	}
	cancel()
	select {
	case <-viewer.Done:
	case <-time.After(time.Second):
		t.Fatal("revocation failed")
	}
}
