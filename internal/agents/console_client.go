package agents

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"
	"google.golang.org/grpc"
	pb "pilot/api/proto"
)

func consoleClient(ctx context.Context, conn *grpc.ClientConn, human, assistant bool, shell string) {
	for ctx.Err() == nil {
		runLogin(ctx, conn, human, assistant, shell)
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
func runLogin(parent context.Context, conn *grpc.ClientConn, human, assistant bool, shell string) {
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
	if first.Shell != "" {
		if shell != "" && first.Assistant {
			runShell(ctx, stream, shell, first.Shell)
		}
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
	if first.Assistant && first.PromptId != "" {
		cmd, accountName = interactiveAssistant(shell, first.PromptId)
		if cmd == nil {
			return
		}
	} else if first.Assistant {
		if !assistant {
			return
		}
		cmd = assistantCommand()
		if cmd == nil {
			return
		}
		accountName = "pilot-ai"
	} else if !human {
		return
	} else if os.Geteuid() != 0 {
		account, err := user.Current()
		if err != nil || account.Username == "" {
			stream.Send(&pb.TerminalOutput{Failed: true})
			return
		}
		accountName = account.Username
		cmd = exec.Command(login("su"), "--login", "--", accountName)
	}
	cmd.Dir = "/"
	if cmd.Env == nil {
		cmd.Env = []string{"TERM=xterm-256color", "PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	}
	tty, err := pty.StartWithSize(cmd, window(first))
	if err != nil {
		stream.Send(&pb.TerminalOutput{Failed: true})
		return
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	defer func() {
		tty.Close()
		if first.Assistant {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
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
				if first.Assistant && first.PromptId == "" && (!validAssistantInput(string(in.Input)) || !consoleProgram(strings.TrimSuffix(string(in.Input), "\n"))) {
					return
				}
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

// An assistant never sees login(1) or an administrator's shell. Each command
// is an argument-free host-installed program. Only its exit status crosses
// the PTY, even if a program prints credentials or terminal control sequences.
var ConsoleTool = regexp.MustCompile(`^(diag|fix)-[a-z][a-z0-9-]{0,30}$`)

func validAssistantInput(s string) bool {
	return strings.HasSuffix(s, "\n") && ConsoleTool.MatchString(strings.TrimSuffix(s, "\n")) || s == "journal-test\n" || s == "status\n" || s == "repair\n" || s == "verify\n"
}

func consoleProgram(name string) bool {
	dir, e := os.Lstat("/usr/local/lib/pilot-console")
	if e != nil || !dir.IsDir() || dir.Mode().Perm()&0022 != 0 || dir.Sys().(*syscall.Stat_t).Uid != 0 {
		return false
	}
	info, err := os.Lstat("/usr/local/lib/pilot-console/" + name)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0022 == 0 && info.Mode().Perm()&0001 != 0 && info.Sys().(*syscall.Stat_t).Uid == 0
}
func assistantCommand() *exec.Cmd {
	if os.Geteuid() != 0 {
		return nil
	}
	u, err := user.Lookup("pilot-ai")
	if err != nil {
		return nil
	}
	uid, e1 := strconv.ParseUint(u.Uid, 10, 32)
	gid, e2 := strconv.ParseUint(u.Gid, 10, 32)
	if e1 != nil || e2 != nil || uid == 0 || gid == 0 {
		return nil
	}
	for _, name := range []string{"status", "repair", "verify"} {
		if !consoleProgram(name) {
			return nil
		}
	}
	cmd := exec.Command("/bin/sh", "-c", `
 stty -echo || exit 1
 while IFS= read -r verb; do
 case "$verb" in
 diag-*|fix-*)
  result=$("/usr/local/lib/pilot-console/$verb" </dev/null 2>/dev/null)
  code=$?
  printf '%s\n' "$result" | head -c 1000 | grep -Ex '[a-z][a-z0-9_]{0,30}=-?[0-9]{1,10}([.][0-9]{1,3})?' | head -12
  ;;
 status|repair|verify|journal-test)
  "/usr/local/lib/pilot-console/$verb" </dev/null >/dev/null 2>&1
  code=$? ;;
 *) exit 1 ;; esac
 printf 'pilot-result %s %d\n' "$verb" "$code"
 done`)
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}}
	return cmd
}
