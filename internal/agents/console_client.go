package agents

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"syscall"
	"time"

	"github.com/creack/pty"
	"google.golang.org/grpc"
	pb "pilot/api/proto"
)

func consoleClient(ctx context.Context, conn *grpc.ClientConn) {
	for ctx.Err() == nil {
		runLogin(ctx, conn)
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func window(frame *pb.TerminalInput) *pty.Winsize {
	if frame.Cols < 2 || frame.Cols > 1000 || frame.Rows < 1 || frame.Rows > 500 {
		return nil
	}
	return &pty.Winsize{Rows: uint16(frame.Rows), Cols: uint16(frame.Cols)}
}

// The agent always delegates authentication to the local OS. The browser
// cannot supply an executable, arguments, environment, or a working directory.
func runLogin(parent context.Context, conn *grpc.ClientConn) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stream, err := pb.NewAgentsClient(conn).Console(ctx)
	if err != nil {
		return
	}
	first, err := stream.Recv()
	if err != nil || window(first) == nil || len(first.Input) > 0 {
		return
	}
	login := func(program string) string {
		path := "/usr/bin/" + program
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return "/bin/" + program
		}
		return path
	}
	var accountName string
	cmd := exec.Command(login("login"))
	if os.Geteuid() != 0 {
		account, err := user.Current()
		if err != nil || account.Username == "" {
			stream.Send(&pb.TerminalOutput{Failed: true})
			return
		}
		accountName = account.Username
		cmd = exec.Command(login("su"), "--login", "--", accountName)
	}
	cmd.Dir = "/"
	cmd.Env = []string{"TERM=xterm-256color", "PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	tty, err := pty.StartWithSize(cmd, window(first))
	if err != nil {
		stream.Send(&pb.TerminalOutput{Failed: true})
		return
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	defer func() {
		tty.Close()
		cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(3 * time.Second):
			cmd.Process.Kill()
			<-exited
		}
	}()
	if stream.Send(&pb.TerminalOutput{Ready: true, Account: accountName}) != nil {
		return
	}
	go func() {
		defer cancel()
		for {
			in, err := stream.Recv()
			if err != nil {
				return
			}
			if len(in.Input) > 0 {
				if len(in.Input) > 16384 {
					return
				}
				if _, err = tty.Write(in.Input); err != nil {
					return
				}
			} else if size := window(in); size != nil {
				if pty.Setsize(tty, size) != nil {
					return
				}
			} else {
				return
			}
		}
	}()
	output := make(chan []byte)
	go func() {
		defer close(output)
		for {
			buf := make([]byte, 16384)
			n, err := tty.Read(buf)
			if n > 0 {
				select {
				case output <- buf[:n]:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-exited:
			return
		case data, ok := <-output:
			if !ok || stream.Send(&pb.TerminalOutput{Output: data}) != nil {
				return
			}
		}
	}
}
