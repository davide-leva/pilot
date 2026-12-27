package monitor

import (
	"context"
	"fmt"
	"time"
)

// Each service has one schedule. The five-second sampler consumes completed
// results only; a slow domain never stalls agent sampling or alert delivery.
type schedule struct {
	target  target
	cancel  context.CancelFunc
	ctx     context.Context
	checks  map[string]Check
	next    map[string]time.Time
	pending map[string]chan Check
}
type scheduler struct {
	ctx      context.Context
	services map[int64]*schedule
	slots    chan struct{}
}

func newScheduler(ctx context.Context) *scheduler {
	return &scheduler{ctx: ctx, services: map[int64]*schedule{}, slots: make(chan struct{}, 24)}
}
func (q *scheduler) update(now time.Time, services []Service) {
	current := map[int64]bool{}
	for i := range services {
		s := &services[i]
		if s.Maintenance || !s.Published {
			continue
		}
		current[s.ID] = true
		entry := q.services[s.ID]
		if entry == nil || entry.target != s.target {
			if entry != nil {
				entry.cancel()
			}
			ctx, cancel := context.WithCancel(q.ctx)
			entry = &schedule{target: s.target, ctx: ctx, cancel: cancel, checks: map[string]Check{}, next: map[string]time.Time{}, pending: map[string]chan Check{}}
			q.services[s.ID] = entry
		} else if !s.OriginAllowed {
			delete(entry.pending, "origin")
			delete(entry.next, "origin")
			delete(entry.checks, "origin")
		}
		for kind, period := range s.periods() {
			last := entry.checks[kind]
			if done := entry.pending[kind]; done != nil {
				select {
				case result := <-done:
					delete(entry.pending, kind)
					if result.Code == "down" || result.Code == "error" {
						result.Failures = min(last.Failures+1, s.Config.Failures)
					}
					entry.checks[kind] = result
				default:
					continue
				}
			}
			if now.Add(250 * time.Millisecond).Before(entry.next[kind]) {
				continue
			}
			entry.next[kind] = now.Add(time.Duration(period) * time.Second)
			done := make(chan Check, 1)
			entry.pending[kind] = done
			go func(ctx context.Context, t target) {
				select {
				case q.slots <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-q.slots }()
				start := time.Now()
				ctx, cancel := context.WithTimeout(ctx, time.Duration(t.Config.Timeout)*time.Second)
				defer cancel()
				result := t.run(ctx, kind)
				ms := time.Since(start).Milliseconds()
				result.MS = &ms
				result.At = start
				done <- result
			}(entry.ctx, s.target)
		}
		s.Checks = map[string]Check{}
		for kind, period := range s.periods() {
			check := entry.checks[kind]
			if check.At.IsZero() {
				check = Check{Code: "unknown", Detail: "In attesa di verifica"}
			} else if now.Sub(check.At) > time.Duration(period+s.Config.Timeout+10)*time.Second {
				check = Check{Code: "unknown", At: check.At, Detail: "Ultima verifica scaduta"}
			}
			s.Checks[kind] = check
		}
	}
	for id, entry := range q.services {
		if !current[id] {
			entry.cancel()
			delete(q.services, id)
		}
	}
}

func (s *Service) docker(online, fresh bool, state, health string) {
	s.Host = Check{Code: "up", Detail: "Agent e Docker disponibili"}
	s.Container = Check{Code: "unknown", Detail: "Inventario non disponibile"}
	if !online {
		s.Host = Check{Code: "down", Detail: "Agent offline"}
		return
	}
	if !fresh {
		s.Host = Check{Code: "degraded", Detail: "Dati Docker assenti o scaduti"}
		return
	}
	if state == "" {
		s.Container = Check{Code: "down", Detail: "Container assente dall’inventario"}
		return
	}
	s.Container = Check{Code: "down", Detail: state}
	if state == "running" {
		s.Container.Code = "up"
		if health != "" {
			s.Container.Detail += " · " + health
		}
		if health == "unhealthy" {
			s.Container.Code = "error"
		}
		if health == "starting" {
			s.Container.Code = "degraded"
		}
	}
}

func (s Service) summary(now time.Time) Health {
	if s.Maintenance {
		return Health{Code: "maintenance"}
	}
	h := Health{Code: s.Status, MS: s.Latency, Checks: map[string]Check{}}
	for k, c := range s.Checks {
		h.Checks[k] = c
	}
	for k, c := range map[string]Check{"route": s.Route, "host": s.Host, "container": s.Container} {
		if c.Code != "" {
			c.At = now
			h.Checks[k] = c
		}
	}
	if s.Published && !s.OriginAllowed {
		h.Checks["origin"] = Check{Code: "unknown", Detail: "Destinazione non confermata da NPM"}
	}
	if !s.Published {
		if !s.HTTPProbe && s.Container.Code != "" && s.Status == "up" {
			h.Code = s.Container.Code
		}
		return h
	}
	public := h.Checks["public"]
	h.Code = public.Code
	h.MS = public.MS
	if h.Code == "" || h.Code == "unknown" {
		h.Code = "unknown"
		h.Message = "In attesa della verifica del dominio"
		if !public.At.IsZero() {
			h.Message = public.Detail
		}
		return h
	}
	var issue string
	for _, k := range []string{"host", "container", "route", "origin", "proxy", "dns", "tls"} {
		c, ok := h.Checks[k]
		if !ok || c.Code == "up" || c.At.IsZero() {
			continue
		}
		label := map[string]string{"origin": "Applicazione", "route": "NPM", "proxy": "Proxy", "dns": "DNS", "tls": "TLS", "host": "Host", "container": "Container"}[k]
		issue = label + " · " + c.Detail
		break
	}
	if public.Failures > 0 {
		h.Message = "Dominio · " + public.Detail
		if public.Failures < s.Config.Failures {
			h.Code = "degraded"
			h.Message += fmt.Sprintf(" · Tentativo %d di %d", public.Failures, s.Config.Failures)
		}
		if issue != "" {
			h.Message += " · " + issue
		}
	} else if issue != "" {
		h.Code = "degraded"
		h.Message = issue
	}
	return h
}
