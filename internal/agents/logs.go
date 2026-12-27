package agents

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"slices"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	pb "pilot/api/proto"
	"pilot/internal/logs"
)

func certificate(ctx context.Context) *x509.Certificate {
	p, ok := peer.FromContext(ctx)
	if !ok {
		return nil
	}
	info, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok || len(info.State.VerifiedChains) == 0 {
		return nil
	}
	return info.State.VerifiedChains[0][0]
}

func (h *Hub) Logs(stream grpc.BidiStreamingServer[pb.LogBatch, pb.LogControl]) error {
	ctx := stream.Context()
	leaf := certificate(ctx)
	if leaf == nil {
		return denied
	}
	ctx, release := h.streams.watch(ctx, leaf.Subject.CommonName)
	defer release()
	hash := sha256.Sum256(leaf.Raw)
	var host int64
	if h.db.QueryRowContext(ctx, "SELECT host_id FROM agents WHERE id=$1 AND certificate_hash=$2", leaf.Subject.CommonName, hash[:]).Scan(&host) != nil {
		return denied
	}
	defer h.LogsBroker.Disconnect(host)
	incoming := make(chan *pb.LogBatch)
	go func() {
		defer close(incoming)
		for {
			batch, err := stream.Recv()
			if err != nil {
				return
			}
			select {
			case incoming <- batch:
			case <-ctx.Done():
				return
			}
		}
	}()
	expiry := time.NewTimer(time.Until(leaf.NotAfter))
	defer expiry.Stop()
	var sources []string
	var changed <-chan struct{}
	for {
		if changed == nil {
			next, wake := h.LogsBroker.Sources(host)
			changed = wake
			if !slices.Equal(sources, next) {
				sources = next
				if err := stream.Send(&pb.LogControl{Sources: sources}); err != nil {
					return err
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-expiry.C:
			return denied
		case <-changed:
			changed = nil
		case batch, ok := <-incoming:
			if !ok {
				return nil
			}
			h.LogsBroker.Publish(host, batch)
		}
	}
}

func logClient(parent context.Context, conn *grpc.ClientConn) {
	for parent.Err() == nil {
		streamLogs(parent, conn)
		select {
		case <-parent.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
func streamLogs(parent context.Context, conn *grpc.ClientConn) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stream, err := pb.NewAgentsClient(conn).Logs(ctx)
	if err != nil {
		return
	}
	controls := make(chan *pb.LogControl)
	go func() {
		defer close(controls)
		for {
			control, err := stream.Recv()
			if err != nil {
				return
			}
			select {
			case controls <- control:
			case <-ctx.Done():
				return
			}
		}
	}()
	active := map[string]context.CancelFunc{}
	out := make(chan *pb.LogBatch, 32)
	for {
		select {
		case <-ctx.Done():
			return
		case control, ok := <-controls:
			if !ok {
				return
			}
			for id, stop := range active {
				if !slices.Contains(control.Sources, id) {
					stop()
					delete(active, id)
				}
			}
			for _, id := range control.Sources {
				if active[id] != nil {
					continue
				}
				source, stop := context.WithCancel(ctx)
				active[id] = stop
				go logs.Follow(source, id, func(batch *pb.LogBatch) bool {
					select {
					case <-source.Done():
						return false
					case out <- batch:
						return true
					}
				})
			}
		case batch := <-out:
			if err := stream.Send(batch); err != nil {
				return
			}
		}
	}
}
