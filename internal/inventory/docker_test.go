package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	pb "pilot/api/proto"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

func TestDockerCommandGuard(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docker.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	c := member("a", "demo", "bridge")
	var writes atomic.Int64
	s := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /containers/json":
			fmt.Fprintf(w, `[{"Id":"%s","Names":["/demo"],"State":"running","HostConfig":{"NetworkMode":"bridge"}}]`, c.ID)
		case "GET /containers/" + c.ID + "/json":
			json.NewEncoder(w).Encode(c.Detail)
		case "POST /containers/" + c.ID + "/restart":
			writes.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	})}
	go s.Serve(l)
	defer s.Close()
	cmd := &pb.DockerCommand{Id: c.ID, Operation: "plan", Action: "docker.restart", Mode: c.Mode, Started: "before"}
	run := func() bool { return Execute(context.Background(), path, cmd).Success }
	if run() {
		t.Fatal("expired command")
	}
	cmd.Expires = time.Now().Add(time.Minute).Unix()
	cmd.Started = "changed"
	if run() {
		t.Fatal("inventory changed")
	}
	cmd.Started = "before"
	cmd.Action = "docker.remove"
	if run() {
		t.Fatal("unapproved command")
	}
	cmd.Action = "docker.restart"
	if !run() || writes.Load() != 1 {
		t.Fatal("expected exactly one restart")
	}
}

func TestVolumeAction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docker.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	const row = `{"Name":"demo","Driver":"local","Scope":"local","CreatedAt":"today","UsageData":{"Size":128,"RefCount":0}}`
	var deletes atomic.Int64
	s := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET /system/df?type=volume", "GET /volumes":
			fmt.Fprint(w, `{"Volumes":[`+row+`]}`)
		case "GET /volumes/demo":
			fmt.Fprint(w, row)
		case "DELETE /volumes/demo":
			deletes.Add(1)
			w.WriteHeader(409)
		case "POST /volumes/create":
			w.WriteHeader(201)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	})}
	go s.Serve(l)
	defer s.Close()
	call := func(action, name, created string) *pb.VolumeResult {
		return VolumeAction(context.Background(), path, &pb.VolumeCommand{Id: "id", Action: action, Name: name, Created: created, Expires: time.Now().Unix() + 30})
	}
	list := call("list", "", "")
	if len(list.Volumes) != 1 || !list.Volumes[0].Removable || list.Volumes[0].Size != 128 {
		t.Fatal(list)
	}
	if call("delete", "demo", "old").Error != "changed" || call("delete", "../demo", "today").Error == "" || deletes.Load() != 0 {
		t.Fatal("unsafe delete")
	}
	if call("delete", "demo", "today").Error != "in_use" || deletes.Load() != 1 {
		t.Fatal("missing Docker conflict")
	}
	if call("create", "demo", "").Error != "exists" || call("create", "new", "").Error != "" {
		t.Fatal("create")
	}
}
