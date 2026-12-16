package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDockerReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docker.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 64)
	var counter atomic.Int64
	s := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write")
		}
		switch r.URL.Path {
		case "/containers/json":
			fmt.Fprintf(w, `[{"Id":"%s","Names":["/demo"],"State":"running","Labels":{"secret":"PRIVATE","com.docker.compose.project":"pilot"},"Ports":[{"IP":"127.0.0.1","PublicPort":8080,"PrivatePort":80,"Type":"tcp"}]}]`, id)
		case "/containers/" + id + "/json":
			fmt.Fprintf(w, `{"Id":"%s","Config":{"Image":"app","Env":["PRIVATE"],"Cmd":["PRIVATE"]},"State":{"Health":{"Log":["PRIVATE"]}}}`, id)
		case "/containers/" + id + "/stats":
			n := counter.Add(1)
			fmt.Fprintf(w, `{"cpu_stats":{"cpu_usage":{"total_usage":%d},"system_cpu_usage":%d,"online_cpus":2},"memory_stats":{"usage":345}}`, n*10, n*100)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})}
	go s.Serve(l)
	defer s.Close()
	var c Collector
	ctx := context.Background()
	c.docker(ctx, path)
	env := c.docker(ctx, path)
	if !env.Available || strings.Contains(string(env.ContainersJson), "PRIVATE") {
		t.Fatal("unfiltered inventory")
	}
	var rows []Container
	if err = json.Unmarshal(env.ContainersJson, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Labels.Project != "pilot" || rows[0].Detail.Config.Image != "app" || rows[0].Ports[0].Public != 8080 || *rows[0].Stats.CPU != 20 {
		t.Fatal("missing container data")
	}
	if c.docker(ctx, path+".missing").Available {
		t.Fatal("missing socket marked available")
	}
}
