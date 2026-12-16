package logs

import (
	"context"
	"slices"
	"sync"
	"time"

	pb "pilot/api/proto"
)

type Source struct {
	Host int64
	ID   string
}
type Record struct {
	Host      int64     `json:"host_id"`
	Container string    `json:"container_id"`
	Timestamp time.Time `json:"timestamp"`
	Level     string    `json:"level"`
	Message   string    `json:"message"`
	ID        string    `json:"id"`
}
type Event struct {
	Source               Source
	Records              []Record
	Initial, Unavailable bool
}

type feed struct {
	recent                      []Record
	ready, unavailable, archive bool
	readers                     map[*Subscription]bool
}

type Broker struct {
	mu      sync.Mutex
	feeds   map[Source]*feed
	changed chan struct{}
	archive *Archive
}

func New(archive *Archive) *Broker {
	return &Broker{feeds: make(map[Source]*feed), changed: make(chan struct{}), archive: archive}
}
func (b *Broker) notify() { close(b.changed); b.changed = make(chan struct{}) }
func (b *Broker) Sources(host int64) ([]string, <-chan struct{}) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var ids []string
	for key := range b.feeds {
		if key.Host == host {
			ids = append(ids, key.ID)
		}
	}
	slices.Sort(ids)
	return ids, b.changed
}
func (b *Broker) feed(k Source) *feed {
	if b.feeds[k] == nil {
		b.feeds[k] = &feed{readers: map[*Subscription]bool{}}
	}
	return b.feeds[k]
}

type Subscription struct {
	Events chan Event
	Done   chan struct{}
	cancel context.CancelFunc
}

func (b *Broker) Subscribe(keys []Source) (*Subscription, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := &Subscription{Events: make(chan Event, len(keys)+256), Done: make(chan struct{})}
	var once sync.Once
	s.cancel = func() { once.Do(func() { close(s.Done) }) }
	for _, k := range keys {
		f := b.feed(k)
		f.readers[s] = true
		if f.ready {
			s.Events <- Event{k, slices.Clone(f.recent), true, f.unavailable}
		}
	}
	b.notify()
	return s, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		s.cancel()
		for _, k := range keys {
			f := b.feeds[k]
			if f == nil {
				continue
			}
			delete(f.readers, s)
			if len(f.readers) == 0 && !f.archive {
				delete(b.feeds, k)
			}
		}
		b.notify()
	}
}

// A slow browser reconnects from the bounded replay window. It must not
// block other subscribers, the agent heartbeat or a Docker command.
func (b *Broker) Publish(host int64, batch *pb.LogBatch) {
	b.mu.Lock()
	defer b.mu.Unlock()
	k := Source{host, batch.Source}
	f := b.feeds[k]
	if f == nil || len(batch.Lines) > 100 {
		return
	}
	event := Event{Source: k, Initial: batch.Initial, Unavailable: batch.Unavailable}
	if batch.Unavailable && f.unavailable {
		return
	}
	for _, line := range batch.Lines {
		if line == nil || line.UnixNano <= 0 || len(line.Level) > 16 || len(line.Message) > 8192 || len(line.Id) > 64 {
			continue
		}
		record := Record{host, k.ID, time.Unix(0, line.UnixNano).UTC(), line.Level, line.Message, line.Id}
		if slices.ContainsFunc(f.recent, func(old Record) bool { return old.ID == record.ID }) {
			continue
		}
		event.Records = append(event.Records, record)
		if len(f.recent) == 100 {
			copy(f.recent, f.recent[1:])
			f.recent = f.recent[:99]
		}
		f.recent = append(f.recent, record)
		if f.archive && !batch.Initial {
			b.archive.Add(record)
		}
	}
	if len(event.Records) == 0 && !event.Initial {
		return
	}
	f.ready = true
	f.unavailable = event.Unavailable
	for s := range f.readers {
		select {
		case s.Events <- event:
		default:
			s.cancel()
		}
	}
}

func (b *Broker) Disconnect(host int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for k, f := range b.feeds {
		if k.Host != host {
			continue
		}
		f.ready = false
		f.unavailable = false
		for s := range f.readers {
			s.cancel()
		}
	}
}
