package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"sync"

	pb "pilot/api/proto"
)

// Only these fields may leave the host. Never forward raw Docker responses.
type Inspection struct {
	Id, Created, Image string
	State              struct {
		Status, StartedAt, FinishedAt string
		ExitCode                      int
		Health                        *struct{ Status string }
	}
	RestartCount int
	Config       struct{ Hostname, Image string }
	HostConfig   struct {
		NetworkMode   string
		RestartPolicy struct{ Name string }
	}
	NetworkSettings struct {
		Networks map[string]struct{ IPAddress, GlobalIPv6Address, Gateway, IPv6Gateway string }
	}
	Mounts []struct {
		Type, Name, Source, Destination string
		RW                              bool
	}
}
type Port struct {
	IP        string `json:"ip"`
	Private   int    `json:"private_port"`
	Public    int    `json:"public_port"`
	Protocol  string `json:"type"`
	Published bool   `json:"published"`
}
type Stats struct {
	RAM uint64   `json:"ram_usage"`
	CPU *float64 `json:"cpu_usage,omitempty"`
}
type Container struct {
	Update *ImageUpdate `json:"image_update,omitempty"`
	ID     string       `json:"id"`
	Names  []string     `json:"names"`
	Image  string       `json:"image"`
	State  string       `json:"state"`
	Labels struct {
		Project string `json:"com.docker.compose.project,omitempty"`
		Service string `json:"com.docker.compose.service,omitempty"`
	} `json:"labels"`
	Ports  []Port      `json:"ports"`
	Mode   string      `json:"network_mode"`
	Detail *Inspection `json:"inspection,omitempty"`
	Stats  *Stats      `json:"stats,omitempty"`
}
type cpuSample struct {
	CPU struct {
		Total uint64 `json:"total_usage"`
	} `json:"cpu_usage"`
	System uint64 `json:"system_cpu_usage"`
	Count  uint64 `json:"online_cpus"`
}
type usage struct {
	CPU    cpuSample `json:"cpu_stats"`
	Prev   cpuSample `json:"precpu_stats"`
	Memory struct {
		Usage uint64 `json:"usage"`
	} `json:"memory_stats"`
}

var fullID = regexp.MustCompile("^[0-9a-f]{64}$")

func read(ctx context.Context, c *http.Client, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://docker"+path, nil)
	if err != nil {
		return err
	}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New("docker read failed")
	}
	return json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(out)
}

// Collector is owned by a single agent stream. Docker one-shot stats do not
// include the previous CPU reading, so keep one baseline per container.
type Collector struct {
	previous map[string]cpuSample
	Images   map[string]ImageUpdate
}

func (c *Collector) docker(ctx context.Context, socket string) *pb.DockerEnvironment {
	return c.inspectDocker(ctx, socket, true)
}

func (c *Collector) inspectDocker(ctx context.Context, socket string, stats bool) *pb.DockerEnvironment {
	env := &pb.DockerEnvironment{LocalId: "local", Name: "Docker"}
	client := dockerClient(socket)
	defer client.CloseIdleConnections()
	var items []struct {
		Id, Image, State string
		Names            []string
		Labels           map[string]string
		Ports            []struct {
			IP, Type                string
			PrivatePort, PublicPort int
		}
		HostConfig struct{ NetworkMode string }
	}
	if read(ctx, client, "/containers/json?all=1", &items) != nil || items == nil {
		return env
	}
	rows := make([]Container, len(items))
	var wg sync.WaitGroup
	current := make([]cpuSample, len(items))
	slots := make(chan struct{}, 8)
	for i, item := range items {
		if !fullID.MatchString(item.Id) {
			continue
		}
		row := &rows[i]
		row.ID = item.Id
		row.Image = item.Image
		row.State = item.State
		row.Names = item.Names
		row.Mode = item.HostConfig.NetworkMode
		row.Labels.Project = item.Labels["com.docker.compose.project"]
		row.Labels.Service = item.Labels["com.docker.compose.service"]
		row.Ports = []Port{}
		for _, p := range item.Ports {
			row.Ports = append(row.Ports, Port{p.IP, p.PrivatePort, p.PublicPort, p.Type, p.PublicPort > 0})
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			base := "/containers/" + row.ID
			var detail Inspection
			if read(ctx, client, base+"/json", &detail) == nil && detail.Id == row.ID {
				row.Detail = &detail
				if u, ok := c.Images[row.ID]; ok {
					u.Stale = !u.Fresh()
					row.Update = &u
				}
				if row.Mode == "" {
					row.Mode = detail.HostConfig.NetworkMode
				}
			}
			if !stats || row.State != "running" {
				return
			}
			var v usage
			if read(ctx, client, base+"/stats?stream=false&one-shot=true", &v) != nil {
				return
			}
			row.Stats = &Stats{RAM: v.Memory.Usage}
			current[i] = v.CPU
			if v.Prev.System == 0 {
				v.Prev = c.previous[row.ID]
			}
			if v.Prev.System > 0 && v.CPU.System > v.Prev.System && v.CPU.CPU.Total >= v.Prev.CPU.Total && v.CPU.Count > 0 {
				pct := 100 * float64(v.CPU.CPU.Total-v.Prev.CPU.Total) * float64(v.CPU.Count) / float64(v.CPU.System-v.Prev.System)
				row.Stats.CPU = &pct
			}
		})
	}
	wg.Wait()
	c.previous = make(map[string]cpuSample, len(rows))
	for i, r := range rows {
		if current[i].System > 0 {
			c.previous[r.ID] = current[i]
		}
	}
	data, err := json.Marshal(rows)
	if err == nil && len(data) < 3<<20 {
		env.Available = true
		env.ContainersJson = data
	}
	return env
}

func dockerClient(socket string) *http.Client {
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}

	return &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
