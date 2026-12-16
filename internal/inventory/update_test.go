package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	pb "pilot/api/proto"
)

func digest(ch string) string { return "sha256:" + strings.Repeat(ch, 64) }

func TestImageCheck(t *testing.T) {
	c := member("a", "media", "bridge")
	c.Detail.Image = digest("1")
	c.Detail.Config.Image = "registry.local:5000/media/app:v1"
	current, latest := digest("2"), digest("3")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/images/" + digest("1") + "/json":
			json.NewEncoder(w).Encode(imageInfo{digest("1"), []string{"other@" + latest, "registry.local:5000/media/app@" + current}})
		case "/distribution/registry.local:5000/media/app:v1/json":
			json.NewEncoder(w).Encode(map[string]any{"Descriptor": map[string]string{"Digest": latest}})
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer server.Close()
	client := server.Client()
	client.Transport = rewriteHost{strings.TrimPrefix(server.URL, "http://"), client.Transport}
	u := checkImage(context.Background(), client, c.Detail)
	if u.Current != current || !u.Available || u.Latest != latest || !u.Fresh() {
		t.Fatal(u)
	}
	c.Update = &u
	u.Checked = time.Now().Add(-16 * time.Minute)
	if _, err := PlanUpdate([]Container{c}, c.ID); !errors.Is(err, ErrImage) {
		t.Fatal(err)
	}
	c.Detail.Config.Image = "app@" + latest
	if checkImage(context.Background(), client, c.Detail).Available {
		t.Fatal("pinned digest")
	}
}

type rewriteHost struct {
	host string
	http.RoundTripper
}

func (r rewriteHost) RoundTrip(req *http.Request) (*http.Response, error) {
	copy := req.Clone(req.Context())
	copy.URL.Host = r.host
	return r.RoundTripper.RoundTrip(copy)
}

func TestUpdateGraph(t *testing.T) {
	owner := member("a", "vpn", "bridge")
	owner.Update = &ImageUpdate{Current: digest("1"), Latest: digest("2"), Checked: time.Now(), Available: true}
	owner.Detail.Config.Image = "qmcgaw/gluetun:latest"
	owner.Detail.State.Health = &struct{ Status string }{"healthy"}
	child := member("b", "other", "container:"+owner.ID)
	stopped := member("c", "vpn", "container:a")
	stopped.State = "exited"
	stopped.Detail.State.Status = stopped.State
	plan, err := PlanUpdate([]Container{child, stopped, owner}, owner.ID)
	if err != nil || len(plan.Dependents) != 2 || plan.Target.ID != owner.ID {
		t.Fatal(plan, err)
	}
	replace := func(c *Container, id, mode string) {
		c.ID = strings.Repeat(id, 64)
		c.Detail.Id = c.ID
		c.Mode = mode
		c.Detail.HostConfig.NetworkMode = mode
	}
	replace(&owner, "d", "bridge")
	owner.Update.Current = plan.Digest
	replace(&child, "e", "container:"+owner.ID)
	replace(&stopped, "f", "container:"+owner.ID)
	stopped.State = "created"
	stopped.Detail.State.Status = stopped.State
	ok := func() bool {
		return plan.Verified([]Container{owner, child, stopped}, &pb.DockerResult{Replacement: owner.ID})
	}
	if !ok() {
		t.Fatal("valid replacement rejected")
	}
	owner.Detail.State.Health.Status = "unhealthy"
	if ok() {
		t.Fatal("unhealthy VPN accepted")
	}
	owner.Detail.State.Health.Status = "healthy"
	replace(&child, "e", "host")
	if ok() {
		t.Fatal("host fallback")
	}
	replace(&child, "e", "container:"+plan.Target.ID)
	if ok() {
		t.Fatal("old namespace")
	}
}

func TestUpdatePayload(t *testing.T) {
	var c localConfig
	json.Unmarshal([]byte(`{"Config":{"Image":"app","Hostname":"vpn","Env":["PRIVATE"]},"HostConfig":{"NetworkMode":"container:old"},"Mounts":[{"Type":"volume","Name":"anon","Destination":"/data"}]}`), &c)
	id := strings.Repeat("a", 64)
	if c.payload(id) != nil {
		t.Fatal("anonymous volume lost")
	}
	c.HostConfig["Binds"] = json.RawMessage(`["anon:/data"]`)
	body := string(c.payload(id))
	if !strings.Contains(body, "container:"+id) || strings.Contains(body, "Hostname") || !strings.Contains(body, "PRIVATE") {
		t.Fatal("invalid local config")
	}
	if c.payload("host") != nil {
		t.Fatal("fallback")
	}
}

func TestGluetunRequiresTunnel(t *testing.T) {
	for _, ref := range []string{"qmcgaw/gluetun:latest", "ghcr.io/qdm12/gluetun@" + digest("1")} {
		if !isVPN(ref) {
			t.Fatal("unrecognized VPN", ref)
		}
	}
	if isVPN("gluetun-ui") || tunnel(-1) {
		t.Fatal("invalid tunnel")
	}
}
