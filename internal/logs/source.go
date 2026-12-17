// Package logs reads bounded records from local sources. No shell, log path
// or Docker query is supplied by the browser.
package logs

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	pb "pilot/api/proto"
)

var dockerID = regexp.MustCompile("^[a-f0-9]{64}$")
var severity = regexp.MustCompile(`(?i)\b(debug|info|warn(?:ing)?|error|fatal|panic)\b`)
var secret = regexp.MustCompile(`(?i)(\b(?:authorization|cookie|set-cookie|[a-z0-9_-]*(?:password|passwd|secret|token|api[_-]?key))["']?\s*[:=]\s*).*`)
var credentials = regexp.MustCompile(`(://)[^/@\s]+:[^/@\s]+@`)

func Line(stamp int64, level, message, key string) *pb.LogLine {
	message = credentials.ReplaceAllString(secret.ReplaceAllString(message, "${1}[omesso]"), "${1}[omesso]@")
	if len(message) > 4096 {
		message = message[:4096] + "…"
	}
	message = strings.ToValidUTF8(message, "�")
	if label := strings.ToLower(severity.FindString(message)); label != "" {
		level = label
		if level == "warning" {
			level = "warn"
		}
		if level == "panic" {
			level = "fatal"
		}
	}
	id := sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%s:%s", stamp, key, level, message)))
	return &pb.LogLine{UnixNano: stamp, Level: level, Message: message, Id: fmt.Sprintf("%x", id[:16])}
}

type emit func(*pb.LogBatch) bool

func Follow(ctx context.Context, source string, send emit) {
	if source != "host" && !dockerID.MatchString(source) {
		return
	}
	for ctx.Err() == nil {
		if source == "host" {
			journal(ctx, send)
		} else {
			docker(ctx, "/var/run/docker.sock", source, send)
		}
		if ctx.Err() != nil || !send(&pb.LogBatch{Source: source, Initial: true, Unavailable: true}) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func journal(ctx context.Context, send emit) {
	var cursor string
	for _, initial := range []bool{true, false} {
		args := []string{"--quiet", "--no-pager", "--output=json", "--output-fields=MESSAGE,PRIORITY,SYSLOG_IDENTIFIER"}
		if initial {
			args = append(args, "-n", "100")
		} else {
			args = append(args, "--follow")
			if cursor != "" {
				args = append(args, "--after-cursor="+cursor, "--lines=all")
			} else {
				args = append(args, "-n", "100")
			}
		}
		sub, cancel := context.WithCancel(ctx)
		cmd := exec.CommandContext(sub, "journalctl", args...)
		pipe, err := cmd.StdoutPipe()
		if err != nil || cmd.Start() != nil {
			cancel()
			return
		}
		scan := bufio.NewScanner(pipe)
		scan.Buffer(nil, 1<<20)
		batch := &pb.LogBatch{Source: "host", Initial: initial}
		for scan.Scan() {
			var item struct {
				Cursor   string `json:"__CURSOR"`
				Time     string `json:"__REALTIME_TIMESTAMP"`
				Message  string `json:"MESSAGE"`
				Priority string `json:"PRIORITY"`
				Tag      string `json:"SYSLOG_IDENTIFIER"`
			}
			if json.Unmarshal(scan.Bytes(), &item) != nil {
				continue
			}
			micros, err := strconv.ParseInt(item.Time, 10, 64)
			if err != nil || item.Cursor == "" {
				continue
			}
			cursor = item.Cursor
			level := map[string]string{"0": "fatal", "1": "fatal", "2": "error", "3": "error", "4": "warn", "7": "debug"}[item.Priority]
			if level == "" {
				level = "info"
			}
			if item.Tag != "" {
				item.Message = item.Tag + ": " + item.Message
			}
			line := Line(micros*1000, level, item.Message, cursor)
			if initial {
				batch.Lines = append(batch.Lines, line)
			} else if !send(&pb.LogBatch{Source: "host", Lines: []*pb.LogLine{line}}) {
				break
			}
		}
		if scan.Err() != nil || !initial {
			cancel()
		}
		err = cmd.Wait()
		cancel()
		if err != nil || scan.Err() != nil || !initial || !send(batch) {
			return
		}
	}
}

func docker(ctx context.Context, socket, source string, send emit) {
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}, ResponseHeaderTimeout: 8 * time.Second}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	since := time.Now().UnixNano()
	for _, initial := range []bool{true, false} {
		query := "tail=100"
		if !initial {
			query = fmt.Sprintf("follow=1&since=%d.%09d", since/1e9, since%1e9)
		}
		req, err := http.NewRequestWithContext(ctx, "GET", "http://docker/containers/"+source+"/logs?stdout=1&stderr=1&timestamps=1&"+query, nil)
		if err != nil {
			return
		}
		res, err := client.Do(req)
		if err != nil {
			return
		}
		if res.StatusCode != 200 {
			res.Body.Close()
			return
		}
		batch := &pb.LogBatch{Source: source, Initial: initial}
		err = decodeDocker(res.Body, func(line *pb.LogLine) bool {
			if !initial {
				return send(&pb.LogBatch{Source: source, Lines: []*pb.LogLine{line}})
			}
			since = line.UnixNano + 1
			batch.Lines = append(batch.Lines, line)
			if len(batch.Lines) > 100 {
				batch.Lines = batch.Lines[1:]
			}
			return true
		})
		res.Body.Close()
		if err != nil || !initial || !send(batch) {
			return
		}
	}
}

// Docker prepends an eight-byte stream header unless the container has a TTY.
func decodeDocker(r io.Reader, add func(*pb.LogLine) bool) error {
	reader := bufio.NewReader(r)
	first, err := reader.Peek(1)
	if err == io.EOF {
		return nil
	}
	if err != nil {
		return err
	}
	framed := first[0] == 1 || first[0] == 2
	scan := bufio.NewScanner(reader)
	scan.Buffer(nil, 1<<20)
	for {
		var text string
		if framed {
			var header [8]byte
			_, err := io.ReadFull(reader, header[:])
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			size := binary.BigEndian.Uint32(header[4:])
			if size > 1<<20 || header[0] != 1 && header[0] != 2 {
				return fmt.Errorf("invalid Docker log frame")
			}
			data := make([]byte, size)
			if _, err = io.ReadFull(reader, data); err != nil {
				return err
			}
			text = strings.TrimRight(string(data), "\r\n")
		} else if scan.Scan() {
			text = scan.Text()
		} else {
			return scan.Err()
		}
		stamp, msg, ok := strings.Cut(text, " ")
		t, err := time.Parse(time.RFC3339Nano, stamp)
		// Docker identifies the stream, not the severity. Go and PostgreSQL
		// also send routine diagnostics to stderr.
		if ok && err == nil && !add(Line(t.UnixNano(), "info", msg, "")) {
			return context.Canceled
		}
	}
}
