package agents

import (
	"context"
	"sync"
)

// Register before checking the certificate in the database. A concurrent
// removal either cancels this stream or prevents it from authenticating.
type agentStream struct {
	id     string
	cancel context.CancelFunc
}

type streamRegistry struct {
	mu     sync.Mutex
	active map[*agentStream]struct{}
}

func (s *streamRegistry) watch(parent context.Context, id string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	entry := &agentStream{id, cancel}
	s.mu.Lock()
	if s.active == nil {
		s.active = make(map[*agentStream]struct{})
	}
	s.active[entry] = struct{}{}
	s.mu.Unlock()
	return ctx, func() {
		cancel()
		s.mu.Lock()
		delete(s.active, entry)
		s.mu.Unlock()
	}
}

func (s *streamRegistry) disconnect(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for entry := range s.active {
		if entry.id == id {
			entry.cancel()
		}
	}
}

// Remove revokes one identity. Keep the host for historical operations,
// deployments and service references, even if its hostname is reused.
func (h *Hub) Remove(ctx context.Context, id string, actor int64) error {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM setup_invites WHERE agent_id=$1", id); err != nil {
		return err
	}
	var host int64
	if err = tx.QueryRowContext(ctx, "DELETE FROM agents WHERE id=$1 RETURNING host_id", id).Scan(&host); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO catalog_events(actor_id,message)
 SELECT $1,'Agent removed · '||hostname||' · host '||id FROM hosts WHERE id=$2`, actor, host); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	h.streams.disconnect(id)
	return nil
}
