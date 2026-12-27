package agents

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc"
	pb "pilot/api/proto"
)

// The local operator chooses the account. A terminal frame cannot override it.
func shellAccount(name string) (*user.User, error) {
	if name == "" {
		return nil, errors.New("shell disabilitata")
	}
	u, err := user.Lookup(name)
	if err != nil {
		return nil, err
	}
	if os.Geteuid() != 0 && u.Uid != strconv.Itoa(os.Geteuid()) {
		return nil, errors.New("account shell non disponibile")
	}
	return u, nil
}

type limitedOutput struct {
	data      []byte
	truncated bool
}

func (b *limitedOutput) Write(p []byte) (int, error) {
	n := min(len(p), 16384-len(b.data))
	b.data = append(b.data, p[:n]...)
	b.truncated = b.truncated || n < len(p)
	return len(p), nil
}
func executeShell(ctx context.Context, u *user.User, line string) *pb.TerminalOutput {
	result := &pb.TerminalOutput{Failed: true, Account: u.Username}
	if len(line) > 8192 || strings.TrimSpace(line) == "" || strings.ContainsRune(line, 0) {
		return result
	}
	uid, e1 := strconv.ParseUint(u.Uid, 10, 32)
	gid, e2 := strconv.ParseUint(u.Gid, 10, 32)
	if e1 != nil || e2 != nil {
		return result
	}
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", line)
	cmd.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8", "HOME=" + u.HomeDir, "USER=" + u.Username}
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if os.Geteuid() == 0 {
		cmd.SysProcAttr.Credential = &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}
	}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var output limitedOutput
	cmd.Stdout = &output
	cmd.Stderr = &output
	err := cmd.Run()
	if ctx.Err() != nil || err != nil && (cmd.ProcessState == nil || !cmd.ProcessState.Exited()) {
		return result
	}
	return &pb.TerminalOutput{Completed: true, Account: u.Username, Output: output.data, ExitCode: int32(cmd.ProcessState.ExitCode()), Truncated: output.truncated}
}
func runShell(parent context.Context, stream grpc.BidiStreamingClient[pb.TerminalOutput, pb.TerminalInput], account, line string) {
	u, err := shellAccount(account)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	// One invocation per RPC. A revoked grant closes the stream.
	go func() { stream.Recv(); cancel() }()
	stream.Send(executeShell(ctx, u, line))
	<-ctx.Done()
}

// Both participants use the same PTY under the account selected on this host.
// Bash expands PS0 after reading a complete command and PS1 at the next prompt.
// Private OSC sequences delimit the command output independently of read sizes.
func interactiveAssistant(account, id string) (*exec.Cmd, string) {
	if len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" {
		return nil, ""
	}
	u, err := shellAccount(account)
	if err != nil {
		return nil, ""
	}
	uid, e1 := strconv.ParseUint(u.Uid, 10, 32)
	gid, e2 := strconv.ParseUint(u.Gid, 10, 32)
	if e1 != nil || e2 != nil {
		return nil, ""
	}
	cmd := exec.Command("/bin/bash", "--noprofile", "--norc", "-i")
	if os.Geteuid() == 0 {
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}}
	}
	prefix := "\x1b]777;" + id + ";"
	cmd.Env = []string{"TERM=xterm-256color", "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8", "HOME=" + u.HomeDir, "USER=" + u.Username, "HISTFILE=/dev/null", "INPUTRC=/dev/null",
		"PS0=" + prefix + "start\a",
		"PS1=" + `\[` + prefix + "$?\a" + `\]\[\e[32m\]\u@\h\[\e[0m\]:\[\e[34m\]\w\[\e[0m\]\$ `,
	}
	return cmd, u.Username
}
