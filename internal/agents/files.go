package agents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"sync"
	"time"

	"google.golang.org/grpc"
	pb "pilot/api/proto"
)

type fileRegistry struct {
	sync.Mutex
	slots map[int64]*fileSlot
}
type fileSlot struct {
	requests chan fileRequest
	done     chan struct{}
	busy     bool
}
type fileRequest struct {
	ctx     context.Context
	command *pb.FileCommand
	result  chan *pb.FileReply
}

func (h *Hub) Files(stream grpc.BidiStreamingServer[pb.FileReply, pb.FileCommand]) error {
	leaf := certificate(stream.Context())
	if leaf == nil {
		return denied
	}
	watched, release := h.streams.watch(stream.Context(), leaf.Subject.CommonName)
	defer release()
	ctx, cancel := context.WithDeadline(watched, leaf.NotAfter)
	defer cancel()
	hash := sha256.Sum256(leaf.Raw)
	var host int64
	if h.db.QueryRowContext(ctx, "SELECT host_id FROM agents WHERE id=$1 AND certificate_hash=$2", leaf.Subject.CommonName, hash[:]).Scan(&host) != nil {
		return denied
	}
	d := &h.files
	d.Lock()
	if d.slots == nil {
		d.slots = map[int64]*fileSlot{}
	}
	if d.slots[host] != nil {
		d.Unlock()
		return denied
	}
	slot := &fileSlot{requests: make(chan fileRequest), done: make(chan struct{})}
	d.slots[host] = slot
	d.Unlock()
	defer func() {
		d.Lock()
		delete(d.slots, host)
		close(slot.done)
		d.Unlock()
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case req := <-slot.requests:
			if req.ctx.Err() != nil {
				return req.ctx.Err()
			}
			if err := stream.Send(req.command); err != nil {
				return err
			}
			received := make(chan *pb.FileReply, 1)
			go func() { r, _ := stream.Recv(); received <- r }()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-req.ctx.Done():
				return req.ctx.Err()
			case r := <-received:
				if r == nil {
					return denied
				}
				req.result <- r
			}
		}
	}
}

var fileErrors = map[string]string{
	"folder":    "Cartella non accessibile. Aggiorna il percorso.",
	"root":      "Cartella di lavoro non disponibile. Controlla PILOT_FILES_ROOT sull’host.",
	"limit":     "La cartella supera il limite di 4000 elementi.",
	"changed":   "Il file è cambiato o non è più disponibile. Aggiorna l’elenco.",
	"exists":    "Esiste già un elemento con questo nome nella destinazione.",
	"read":      "Lettura del file non riuscita.",
	"write":     "Scrittura non riuscita. Controlla spazio e permessi.",
	"integrity": "Verifica dei dati fallita. Originale conservato.",
	"uncertain": "Verifica la destinazione. Originale conservato.",
	"retained":  "Copia completata. Non è stato possibile rimuovere l’originale.",
}
var errFileStream = errors.New("Connessione all’agent interrotta. Verifica entrambe le cartelle prima di riprovare.")

func (s *fileSlot) call(ctx context.Context, c *pb.FileCommand) (*pb.FileReply, error) {
	r := fileRequest{ctx, c, make(chan *pb.FileReply, 1)}
	select {
	case <-s.done:
		return nil, errFileStream
	case <-ctx.Done():
		return nil, errFileStream
	case s.requests <- r:
	}
	select {
	case <-ctx.Done():
		return nil, errFileStream
	case <-s.done:
		return nil, errFileStream
	case reply := <-r.result:
		if reply.Error != "" {
			msg := fileErrors[reply.Error]
			if msg == "" {
				msg = "Operazione sui file non valida."
			}
			return nil, errors.New(msg)
		}
		return reply, nil
	}
}

// Lease both channels together so opposite transfers cannot deadlock or mix chunks.
func (h *Hub) withFiles(source, target int64, reset bool, run func(fileCall, fileCall) (*pb.FileReply, error)) (*pb.FileReply, error) {
	d := &h.files
	d.Lock()
	src, dst := d.slots[source], d.slots[target]
	if src == nil || dst == nil {
		d.Unlock()
		return nil, errors.New("Canale Files non disponibile. Verifica che gli agent siano aggiornati e online.")
	}
	if src.busy || dst.busy {
		d.Unlock()
		return nil, errors.New("Host impegnato in un’altra operazione sui file. Riprova.")
	}
	src.busy, dst.busy = true, true
	d.Unlock()
	defer func() {
		if reset {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			src.call(cleanup, &pb.FileCommand{Action: "reset"})
			if dst != src {
				dst.call(cleanup, &pb.FileCommand{Action: "reset"})
			}
		}
		d.Lock()
		src.busy, dst.busy = false, false
		d.Unlock()
	}()
	return run(src.call, dst.call)
}

func (h *Hub) FileAction(ctx context.Context, source, target int64, action, from, to, version string) (*pb.FileReply, error) {
	return h.withFiles(source, target, action == "copy" || action == "move", func(src, dst fileCall) (*pb.FileReply, error) {
		switch action {
		case "list", "mkdir":
			return src(ctx, &pb.FileCommand{Action: action, Path: from})
		case "copy", "move":
			return transferFiles(ctx, src, dst, from, to, version, action == "move")
		}
		return nil, errors.New("Operazione non valida")
	})
}

type fileCall func(context.Context, *pb.FileCommand) (*pb.FileReply, error)

func transferFiles(ctx context.Context, src, dst fileCall, from, to, version string, move bool) (*pb.FileReply, error) {
	if _, err := src(ctx, &pb.FileCommand{Action: "open", Path: from, Version: version}); err != nil {
		return nil, err
	}
	if _, err := dst(ctx, &pb.FileCommand{Action: "create", Path: to}); err != nil {
		return nil, err
	}
	for {
		chunk, err := src(ctx, &pb.FileCommand{Action: "read"})
		if err != nil {
			return nil, err
		}
		if len(chunk.Data) > fileChunk || (!chunk.Eof && len(chunk.Data) == 0) {
			return nil, errFileStream
		}
		if len(chunk.Data) > 0 {
			if _, err := dst(ctx, &pb.FileCommand{Action: "write", Data: chunk.Data}); err != nil {
				return nil, err
			}
		}
		if chunk.Eof {
			if len(chunk.Digest) != sha256.Size {
				return nil, errFileStream
			}
			if _, err := dst(ctx, &pb.FileCommand{Action: "commit", Digest: chunk.Digest}); err != nil {
				return nil, err
			}
			if move {
				return src(ctx, &pb.FileCommand{Action: "remove", Digest: chunk.Digest})
			}
			return &pb.FileReply{}, nil
		}
	}
}

// WriteFile streams one version-pinned file without exposing a delete operation.
func (h *Hub) WriteFile(ctx context.Context, host int64, name, version string, out io.Writer) error {
	_, err := h.withFiles(host, host, true, func(src, _ fileCall) (*pb.FileReply, error) {
		if _, err := src(ctx, &pb.FileCommand{Action: "open", Path: name, Version: version}); err != nil {
			return nil, err
		}
		sum := sha256.New()
		for {
			chunk, err := src(ctx, &pb.FileCommand{Action: "read"})
			if err != nil {
				return nil, err
			}
			if len(chunk.Data) > fileChunk || (!chunk.Eof && len(chunk.Data) == 0) {
				return nil, errFileStream
			}
			if len(chunk.Data) > 0 {
				if _, err := out.Write(chunk.Data); err != nil {
					return nil, err
				}
				sum.Write(chunk.Data)
			}
			if chunk.Eof {
				if !bytes.Equal(sum.Sum(nil), chunk.Digest) {
					return nil, errors.New("Verifica del file non riuscita")
				}
				return nil, nil
			}
		}
	})
	return err
}
