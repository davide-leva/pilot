package agents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRelease func(*http.Request) (*http.Response, error)

func (f fakeRelease) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAgentRelease(t *testing.T) {
	if _, err := os.Stat("/usr/bin/dpkg-deb"); err != nil {
		t.Skip("requires dpkg")
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(filepath.Join(root, "DEBIAN"), 0755); err != nil {
		t.Fatal(err)
	}
	control := "Package: pilot-agent\nVersion: 1.10.0\nArchitecture: amd64\nMaintainer: Test <test@example.org>\nDescription: test\n"
	if err := os.WriteFile(filepath.Join(root, "DEBIAN/control"), []byte(control), 0644); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command("dpkg-deb", "-b", root, root+".deb").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	deb, err := os.ReadFile(root + ".deb")
	if err != nil {
		t.Fatal(err)
	}
	const repo = "https://github.com/davide-leva/pilot"
	for _, tc := range []struct {
		name, current, ver                    string
		corrupt, pre, download, success, fail bool
	}{
		{"upgrade", "1.9.0", "1.10.0", false, false, true, true, false},
		{"downgrade", "2.0.0", "1.10.0", false, false, false, false, false},
		{"same", "1.10.0", "1.10.0", false, false, false, false, false},
		{"corrupt", "1.0.0", "1.10.0", true, false, true, false, true},
		{"wrong control", "1.0.0", "1.11.0", false, false, true, false, true},
		{"preview", "1.0.0", "1.10.0", false, true, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			downloaded := false
			digest := sha256.Sum256(deb)
			if tc.corrupt {
				digest[0] ^= 1
			}
			name := "pilot-agent_" + tc.ver + "_amd64.deb"
			client := &http.Client{Transport: fakeRelease(func(r *http.Request) (*http.Response, error) {
				var body io.Reader
				switch r.URL.String() {
				case "https://api.github.com/repos/davide-leva/pilot/releases/latest":
					body = strings.NewReader(fmt.Sprintf(`{"tag_name":"v%s","prerelease":%t,"assets":[{"name":"%s","size":%d,"digest":"sha256:%x"}]}`, tc.ver, tc.pre, name, len(deb), digest))
				case repo + "/releases/download/v" + tc.ver + "/" + name:
					downloaded = true
					body = bytes.NewReader(deb)
				default:
					t.Fatal(r.URL)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(body)}, nil
			})}
			result := fetchAgent(context.Background(), client, repo, tc.current, "amd64", dir)
			if (result.err != nil) != tc.fail || downloaded != tc.download || (result.path != "") != tc.success {
				t.Fatal(result, downloaded)
			}
		})
	}
}

func TestUpdatePolicy(t *testing.T) {
	const repo = "https://github.com/davide-leva/pilot"
	for _, s := range []string{"http://github.com/x/y", "https://github.com.evil/x/y", repo + "/../bad", repo + "?redirect=1", "https://github.com/user/.."} {
		if ValidUpstream(s) {
			t.Fatal(s)
		}
	}
	u := NewUpdater(false)
	ctx := context.Background()
	if u.poll(ctx, repo, true) || u.ready != nil {
		t.Fatal("manual agent started update")
	}
	path := filepath.Join(t.TempDir(), "pending.deb")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	u.managed = true
	u.repo = repo
	if u.poll(ctx, repo, true) || u.ready != nil {
		t.Fatal("repository alone triggered an update")
	}
	u.request("manual")
	u.cancel = func() {}
	u.ready = make(chan candidate, 1)
	u.ready <- candidate{path: path}
	if u.poll(ctx, repo, false) || len(u.ready) != 1 {
		t.Fatal("busy agent consumed package")
	}
	if u.poll(ctx, "", true) || u.ready != nil {
		t.Fatal("disabled update")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("package retained")
	}
}

func TestManualUpdateOnce(t *testing.T) {
	const repo = "https://github.com/davide-leva/pilot"
	u := &Updater{managed: true, repo: repo}
	u.request("manual")
	u.cancel = func() {}
	u.ready = make(chan candidate, 1)
	u.ready <- candidate{err: errNoRelease}
	u.poll(context.Background(), repo, true)
	u.request("manual")
	if u.poll(context.Background(), repo, true) || u.ready != nil || u.status != "missing" {
		t.Fatal("duplicate request or lost result")
	}
	u.request("")
	if u.status != "" {
		t.Fatal("stale status")
	}
}
