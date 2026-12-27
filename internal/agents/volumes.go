package agents

import (
	"context"
	"errors"
	"sync"

	pb "pilot/api/proto"
)

type volumeRequest struct {
	command *pb.VolumeCommand
	sent    bool
	done    chan *pb.VolumeResult
}
type volumeDispatch struct {
	sync.Mutex
	pending map[string]*volumeRequest
}

var ErrVolumeBusy = errors.New("agent occupato")

func (h *Hub) Volume(ctx context.Context, agent string, c *pb.VolumeCommand) (*pb.VolumeResult, error) {
	d := &h.volumes
	d.Lock()
	if d.pending == nil {
		d.pending = make(map[string]*volumeRequest)
	}
	if d.pending[agent] != nil {
		d.Unlock()
		return nil, ErrVolumeBusy
	}
	p := &volumeRequest{command: c, done: make(chan *pb.VolumeResult, 1)}
	d.pending[agent] = p
	d.Unlock()
	defer func() { d.Lock(); delete(d.pending, agent); d.Unlock() }()
	select {
	case result := <-p.done:
		return result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (d *volumeDispatch) exchange(agent string, result *pb.VolumeResult, ready bool) *pb.VolumeCommand {
	d.Lock()
	defer d.Unlock()
	p := d.pending[agent]
	if p == nil {
		return nil
	}
	if p.sent {
		if result != nil && result.Id == p.command.Id {
			select {
			case p.done <- result:
			default:
			}
		}
		return nil
	}
	if !ready {
		return nil
	}
	p.sent = true
	return p.command
}
