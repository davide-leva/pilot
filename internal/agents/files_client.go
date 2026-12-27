package agents

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"
	"time"
	"unicode"

	"google.golang.org/grpc"
	pb "pilot/api/proto"
)

const fileChunk = 256 << 10
const stagingPrefix = ".pilot-part-"

func validFilePath(p string) bool {
	if !fs.ValidPath(p) || len(p) > 2048 || strings.ContainsAny(p, "\\") || strings.IndexFunc(p, unicode.IsControl) >= 0 {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if strings.HasPrefix(part, stagingPrefix) || len(part) > 255 {
			return false
		}
	}
	return true
}

func fileVersion(i fs.FileInfo) string {
	s := i.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d-%d-%d-%d-%d-%d", s.Dev, s.Ino, i.Size(), i.ModTime().UnixNano(), s.Ctim.Sec, s.Ctim.Nsec)
}

type fileSession struct {
	root                            *os.Root
	src, dst                        *os.File
	original, temp, target, version string
	readHash                        hash.Hash
	complete                        bool
}

func (f *fileSession) close() {
	if f.src != nil {
		f.src.Close()
	}
	if f.dst != nil {
		f.dst.Close()
	}
	if f.temp != "" {
		f.root.Remove(f.temp)
	}
	*f = fileSession{root: f.root}
}

// These kernel and device trees can expose virtual files without a finite EOF.
func (f *fileSession) allowed(p string) bool {
	if !validFilePath(p) {
		return false
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(path.Join(f.root.Name(), p), "/"), "/")
	return first != "proc" && first != "sys" && first != "dev"
}

func (f *fileSession) validDir(p string) bool {
	if !f.allowed(p) {
		return false
	}
	for p != "." {
		info, err := f.root.Lstat(p)
		if err != nil || !info.IsDir() {
			return false
		}
		p = path.Dir(p)
	}
	return true
}

func regularFile(i fs.FileInfo) bool {
	return i.Mode().IsRegular() && i.Sys().(*syscall.Stat_t).Nlink == 1
}
func (f *fileSession) unchanged() bool {
	info, err := f.root.Lstat(f.original)
	return err == nil && regularFile(info) && fileVersion(info) == f.version
}

func (f *fileSession) handle(c *pb.FileCommand) *pb.FileReply {
	out := &pb.FileReply{}
	bad := func(reason string) *pb.FileReply { return &pb.FileReply{Error: reason} }
	p := c.Path
	switch c.Action {
	case "reset":
		f.close()
	case "list":
		if !f.validDir(p) {
			return bad("folder")
		}
		dir, err := f.root.Open(p)
		if err != nil {
			return bad("folder")
		}
		defer dir.Close()
		names, err := dir.Readdirnames(4001)
		if err != nil && err != io.EOF {
			return bad("folder")
		}
		if len(names) > 4000 {
			return bad("limit")
		}
		out.Root = f.root.Name()
		for _, name := range names {
			relative := path.Join(p, name)
			if !f.allowed(relative) {
				continue
			}
			i, err := f.root.Lstat(relative)
			if err != nil || (!i.IsDir() && !regularFile(i)) {
				continue
			}
			out.Entries = append(out.Entries, &pb.FileEntry{Name: name, Directory: i.IsDir(), Size: i.Size(), Modified: i.ModTime().UnixMilli(), Version: fileVersion(i)})
		}
	case "mkdir", "create":
		if !f.allowed(p) || p == "." || !f.validDir(path.Dir(p)) {
			return bad("folder")
		}
		if _, err := f.root.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			return bad("exists")
		}
		if c.Action == "mkdir" {
			if f.root.Mkdir(p, 0700) != nil {
				return bad("write")
			}
			break
		}
		if f.dst != nil || f.temp != "" {
			return bad("invalid")
		}
		tmp := path.Join(path.Dir(p), stagingPrefix+rand.Text())
		dst, err := f.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			return bad("write")
		}
		f.dst, f.temp, f.target = dst, tmp, p
	case "open":
		if f.src != nil || !f.allowed(p) || !f.validDir(path.Dir(p)) {
			return bad("invalid")
		}
		f.original, f.version = p, c.Version
		if !f.unchanged() {
			return bad("changed")
		}
		src, err := f.root.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return bad("changed")
		}
		f.src = src
		i, err := src.Stat()
		if err != nil || !regularFile(i) || fileVersion(i) != c.Version {
			return bad("changed")
		}
		f.readHash = sha256.New()
	case "read":
		if f.src == nil || f.readHash == nil || f.complete {
			return bad("invalid")
		}
		b := make([]byte, fileChunk)
		n, err := f.src.Read(b)
		if err != nil && err != io.EOF {
			return bad("read")
		}
		out.Data = b[:n]
		f.readHash.Write(out.Data)
		if err == io.EOF {
			if !f.unchanged() {
				return bad("changed")
			}
			f.complete = true
			out.Eof = true
			out.Digest = f.readHash.Sum(nil)
		}
	case "write":
		if f.dst == nil || len(c.Data) > fileChunk {
			return bad("invalid")
		}
		if _, err := f.dst.Write(c.Data); err != nil {
			return bad("write")
		}
	case "commit":
		if f.dst == nil || len(c.Digest) != sha256.Size {
			return bad("integrity")
		}
		if f.dst.Sync() != nil {
			return bad("write")
		}
		// Verify the staged file on disk before publishing it or allowing a move.
		if _, err := f.dst.Seek(0, io.SeekStart); err != nil {
			return bad("read")
		}
		sum := sha256.New()
		if _, err := io.Copy(sum, f.dst); err != nil || !bytes.Equal(sum.Sum(nil), c.Digest) {
			return bad("integrity")
		}
		staged, err := f.dst.Stat()
		if err != nil || !regularFile(staged) {
			return bad("integrity")
		}
		if err := f.dst.Close(); err != nil {
			return bad("write")
		}
		f.dst = nil
		// Publish only a complete file. Link fails atomically if the target now exists.
		if err := f.root.Link(f.temp, f.target); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return bad("exists")
			}
			return bad("write")
		}
		if f.root.Remove(f.temp) != nil {
			return bad("uncertain")
		}
		f.temp = ""
		published, err := f.root.Lstat(f.target)
		if err != nil || !os.SameFile(staged, published) || !regularFile(published) {
			return bad("uncertain")
		}
		dir, err := f.root.Open(path.Dir(f.target))
		if err != nil {
			return bad("uncertain")
		}
		defer dir.Close()
		if dir.Sync() != nil {
			return bad("uncertain")
		}
	case "remove":
		if !f.complete || !bytes.Equal(c.Digest, f.readHash.Sum(nil)) || !f.unchanged() || f.root.Remove(f.original) != nil {
			return bad("retained")
		}
		f.complete = false
	default:
		return bad("invalid")
	}
	return out
}

func fileClient(ctx context.Context, conn *grpc.ClientConn) {
	for ctx.Err() == nil {
		runFiles(ctx, conn, os.Getenv("PILOT_FILES_ROOT"))
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
func openFileRoot(base string) (*os.Root, error) {
	if base == "" {
		base = "/"
	}
	if !path.IsAbs(base) || path.Clean(base) != base {
		return nil, fs.ErrInvalid
	}
	i, err := os.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !i.IsDir() {
		return nil, fs.ErrInvalid
	}
	return os.OpenRoot(base)
}

func runFiles(parent context.Context, conn *grpc.ClientConn, base string) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stream, err := pb.NewAgentsClient(conn).Files(ctx)
	if err != nil {
		return
	}
	var f *fileSession
	defer func() {
		if f != nil {
			f.close()
			f.root.Close()
		}
	}()
	for {
		c, err := stream.Recv()
		if err != nil {
			return
		}
		if f == nil {
			if root, err := openFileRoot(base); err == nil {
				f = &fileSession{root: root}
			}
		}
		reply := &pb.FileReply{Error: "root"}
		if f != nil {
			reply = f.handle(c)
		}
		if stream.Send(reply) != nil {
			return
		}
	}
}
