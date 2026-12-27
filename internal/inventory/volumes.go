package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"time"

	pb "pilot/api/proto"
)

var VolumeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,127}$`)

type volumeInfo struct {
	Name, Driver, CreatedAt, Scope string
	Options                        map[string]string
	UsageData                      *struct{ Size, RefCount int64 }
}

func (v volumeInfo) local() bool {
	return v.Driver == "local" && v.Scope == "local" && len(v.Options) == 0 && v.CreatedAt != "" && VolumeName.MatchString(v.Name)
}

// Never forward driver options, labels or arbitrary paths from the daemon.
func VolumeAction(parent context.Context, socket string, c *pb.VolumeCommand) *pb.VolumeResult {
	out := &pb.VolumeResult{Id: c.Id, Error: "unavailable"}
	if c.Expires <= time.Now().Unix() {
		return out
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	client := dockerClient(socket)
	defer client.CloseIdleConnections()
	if c.Action == "list" {
		var data struct{ Volumes []volumeInfo }
		if read(ctx, client, "/system/df?type=volume", &data) != nil {
			data.Volumes = nil
			if read(ctx, client, "/volumes", &data) != nil {
				return out
			}
		}
		for _, v := range data.Volumes {
			item := &pb.Volume{Name: v.Name, Driver: v.Driver, Created: v.CreatedAt, Size: -1, References: -1}
			if v.UsageData != nil {
				item.Size = v.UsageData.Size
				item.References = v.UsageData.RefCount
				item.Removable = v.local() && item.References == 0
			}
			out.Volumes = append(out.Volumes, item)
		}
		if len(out.Volumes) > 5000 {
			return &pb.VolumeResult{Id: c.Id, Error: "limit"}
		}
		out.Error = ""
		return out
	}
	if !VolumeName.MatchString(c.Name) {
		return out
	}
	path := "/volumes/" + c.Name
	method := http.MethodDelete
	var body []byte
	var v volumeInfo
	switch c.Action {
	case "create":
		var all struct{ Volumes []volumeInfo }
		if read(ctx, client, "/volumes", &all) != nil {
			return out
		}
		for _, row := range all.Volumes {
			if row.Name == c.Name {
				out.Error = "exists"
				return out
			}
		}
		method = http.MethodPost
		path = "/volumes/create"
		body, _ = json.Marshal(map[string]string{"Name": c.Name, "Driver": "local"})
	case "delete":
		if read(ctx, client, path, &v) != nil || v.Name != c.Name || !v.local() || v.CreatedAt != c.Created {
			out.Error = "changed"
			return out
		}
	default:
		return out
	}
	if time.Now().Unix() >= c.Expires {
		return out
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://docker"+path, bytes.NewReader(body))
	if err != nil {
		return out
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		out.Error = "uncertain"
		return out
	}
	defer res.Body.Close()
	if res.StatusCode == 409 {
		out.Error = "in_use"
		return out
	}
	if method == http.MethodDelete && res.StatusCode == 204 || method == http.MethodPost && res.StatusCode == 201 {
		out.Error = ""
	}
	return out
}
