// Package monitor evaluates durable, per-resource alerts independently of the UI.
package monitor

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

type Condition struct {
	Key   string `json:"key"`
	Op    string `json:"op"`
	Value any    `json:"value"`
}
type Rule struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Group      string      `json:"group"`
	Target     string      `json:"target"`
	Join       string      `json:"join"`
	Conditions []Condition `json:"conditions"`
	Enabled    bool        `json:"enabled"`
	Severity   string      `json:"severity"`
	Channel    string      `json:"channel"`
	Duration   int         `json:"duration"`
}

var fields = map[string]map[string][]string{
	"service":   {"status": {"up", "down", "error", "degraded"}, "tls": {"yes", "no"}},
	"host":      {"online": {"up", "down"}, "cpu": nil, "memory": nil, "disk": nil, "offline": nil},
	"container": {"state": {"running", "exited", "paused", "restarting", "dead"}, "image": {"yes", "no"}, "cpu": nil, "ram": nil},
	"cert":      {"expiry": nil},
}
var ident = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,90}$`)

func Valid(rules []Rule) bool {
	seen := map[string]bool{}
	if rules == nil || len(rules) > 100 {
		return false
	}
	for _, r := range rules {
		if !ident.MatchString(r.ID) || seen[r.ID] || strings.TrimSpace(r.Name) == "" || len([]rune(r.Name)) > 90 || len(r.Target) > 512 || r.Duration < 0 || r.Duration > 86400 || len(r.Conditions) < 1 || len(r.Conditions) > 12 || r.Join != "all" && r.Join != "any" || !slices.Contains([]string{"Bassa", "Media", "Alta", "Critica"}, r.Severity) || r.Channel != "Pannello" && r.Channel != "Telegram" && r.Channel != "Gotify" && r.Channel != "Webhook" {
			return false
		}
		seen[r.ID] = true
		for _, c := range r.Conditions {
			options, ok := fields[r.Group][c.Key]
			if !ok {
				return false
			}
			if options != nil {
				v, ok := c.Value.(string)
				if !ok || !slices.Contains(options, v) || c.Op != "eq" && c.Op != "ne" {
					return false
				}
			} else {
				v, ok := c.Value.(float64)
				if !ok || v < 0 && c.Key != "expiry" || r.Group == "host" && c.Key != "offline" && v > 100 || !slices.Contains([]string{"eq", "ne", "gt", "gte", "lt", "lte"}, c.Op) {
					return false
				}
			}
		}
	}
	return true
}

type Resource map[string]any
type Resources map[string][]Resource
type State struct {
	Since  int64 `json:"since"`
	Last   int64 `json:"last"`
	Active bool  `json:"active"`
}
type States map[string]map[string]State

func (c Condition) test(value any) (bool, bool) {
	if value == nil {
		return false, false
	}
	switch v := value.(type) {
	case string:
		expected, ok := c.Value.(string)
		return (v == expected) == (c.Op == "eq"), ok
	case float64:
		n, ok := c.Value.(float64)
		if ok {
			switch c.Op {
			case "eq":
				return v == n, true
			case "ne":
				return v != n, true
			case "gt":
				return v > n, true
			case "gte":
				return v >= n, true
			case "lt":
				return v < n, true
			case "lte":
				return v <= n, true
			}
		}
	}
	return false, false
}

// An unknown operand cannot establish recovery. A decisive false (all) or
// true (any) still determines the result without the remaining operands.
func (r Rule) match(x Resource) (bool, bool) {
	anyOf := r.Join == "any"
	known := true
	for _, c := range r.Conditions {
		yes, ok := c.test(x[c.Key])
		if !ok {
			known = false
			continue
		}
		if yes == anyOf {
			return yes, true
		}
	}
	return !anyOf, known
}

func (s *State) observe(r Rule, x Resource, now time.Time) string {
	at := now.UnixMilli()
	if x["skip"] == true {
		*s = State{}
		return ""
	}
	maxGap := int64(8500)
	if r.Group == "service" || r.Group == "container" || r.Group == "host" && slices.ContainsFunc(r.Conditions, func(c Condition) bool { return c.Key != "online" && c.Key != "offline" }) {
		if v, ok := x["sample"].(float64); ok {
			at = int64(v)
			maxGap = 16000
		}
	}
	yes, known := r.match(x)
	if !known {
		s.Since = 0
		return ""
	}
	if at <= s.Last {
		return ""
	}
	if at-s.Last > maxGap {
		s.Since = 0
	}
	s.Last = at
	if !yes {
		s.Since = 0
		if s.Active {
			s.Active = false
			return "recovery"
		}
		return ""
	}
	if s.Since == 0 {
		s.Since = at
	}
	if !s.Active && at-s.Since >= int64(r.Duration)*1000 {
		s.Active = true
		return "alert"
	}
	return ""
}
