package logs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	pb "pilot/api/proto"
)

// Archive is opt-in. A slow external sink never blocks the live log path.
type Archive struct {
	endpoint string
	client   *http.Client
	queue    chan Record
}

func OpenArchive(ctx context.Context, address string) (*Archive, error) {
	if address == "" {
		return nil, nil
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("PILOT_VICTORIALOGS_URL non valido")
	}
	a := &Archive{strings.TrimRight(address, "/"), &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, make(chan Record, 2048)}
	go a.run(ctx)
	return a, nil
}
func (a *Archive) Add(r Record) {
	select {
	case a.queue <- r:
	default:
	}
}
func (a *Archive) run(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-a.queue:
			enc.Encode(r)
			if buf.Len() < 256*1024 {
				continue
			}
		case <-tick.C:
			if buf.Len() == 0 {
				continue
			}
		}
		req, err := http.NewRequestWithContext(ctx, "POST", a.endpoint+"/insert/jsonline?_stream_fields=host_id,container_id&_time_field=timestamp&_msg_field=message", bytes.NewReader(buf.Bytes()))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/stream+json")
		res, err := a.client.Do(req)
		if err == nil {
			io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
			res.Body.Close()
		}
		if err != nil || res.StatusCode/100 != 2 {
			log.Print("VictoriaLogs non disponibile, lotto di log scartato")
		}
		buf.Reset()
	}
}

func (b *Broker) Archived() bool { return b.archive != nil }
func (b *Broker) Track(host int64, snapshot *pb.Snapshot) {
	if b.archive == nil {
		return
	}
	keys := map[Source]bool{{host, "host"}: true}
	for _, env := range snapshot.DockerEnvironments {
		if !env.Available || env.LocalId != "local" {
			continue
		}
		var items []struct{ ID string }
		if json.Unmarshal(env.ContainersJson, &items) == nil {
			for _, c := range items {
				if dockerID.MatchString(c.ID) {
					keys[Source{host, c.ID}] = true
				}
			}
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for k, f := range b.feeds {
		if k.Host == host && !keys[k] {
			f.archive = false
			if len(f.readers) == 0 {
				delete(b.feeds, k)
			}
		}
	}
	for k := range keys {
		b.feed(k).archive = true
	}
	b.notify()
}

// Query only known inventory sources. Neither raw LogsQL nor an arbitrary URL
// is accepted from a browser.
func (b *Broker) History(ctx context.Context, keys []Source) ([]Record, error) {
	if b.archive == nil {
		return nil, fmt.Errorf("archive disabled")
	}
	allowed := map[Source]bool{}
	for _, k := range keys {
		allowed[k] = true
	}
	query := "_time:24h id:*"
	if len(keys) == 1 {
		query += fmt.Sprintf(` host_id:="%d" container_id:="%s"`, keys[0].Host, keys[0].ID)
	} else if len(keys) > 0 {
		one := true
		for _, k := range keys {
			if k.Host != keys[0].Host {
				one = false
			}
		}
		if one {
			query += fmt.Sprintf(` host_id:="%d"`, keys[0].Host)
		}
	}
	form := url.Values{"query": {query}, "limit": {"500"}}
	req, err := http.NewRequestWithContext(ctx, "POST", b.archive.endpoint+"/select/logsql/query", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := b.archive.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("archive unavailable")
	}
	dec := json.NewDecoder(io.LimitReader(res.Body, 6<<20))
	var rows []Record
	for len(rows) < 500 {
		var item struct {
			Host      string    `json:"host_id"`
			Source    string    `json:"container_id"`
			Timestamp time.Time `json:"_time"`
			Message   string    `json:"_msg"`
			Level     string
			ID        string
		}
		if err := dec.Decode(&item); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		host, _ := strconv.ParseInt(item.Host, 10, 64)
		if allowed[Source{host, item.Source}] && item.ID != "" {
			rows = append(rows, Record{host, item.Source, item.Timestamp, item.Level, item.Message, item.ID})
		}
	}
	return rows, nil
}
