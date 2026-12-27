package agents

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const updateFile = "/var/lib/pilot-agent/.pending-update.deb"

var upstreamPattern = regexp.MustCompile(`^https://github\.com/[a-zA-Z0-9][a-zA-Z0-9-]{0,38}/[a-zA-Z0-9_.-]{1,100}$`)
var stableVersion = regexp.MustCompile(`^[0-9]{1,10}\.[0-9]{1,10}\.[0-9]{1,10}$`)

func ValidUpstream(repo string) bool {
	return upstreamPattern.MatchString(repo) && filepath.Base(repo) != "." && filepath.Base(repo) != ".." && !strings.HasSuffix(repo, ".git")
}

type Updater struct {
	requestID, status string
	version           string
	managed           bool
	repo              string
	ready             chan candidate
	cancel            context.CancelFunc
}
type candidate struct {
	version, path string
	err           error
}

func NewUpdater(systemd bool) *Updater {
	u := &Updater{version: "0.10.1"}
	if systemd && os.Getenv("INVOCATION_ID") != "" {
		b, err := exec.Command("/usr/bin/dpkg-query", "-W", "-f=${Version}", "pilot-agent").Output()
		if err == nil && stableVersion.Match(b) {
			u.version = string(b)
			u.managed = true
			// A successful postinst restarts us before the previous process can clean up.
			os.Remove(updateFile)
		}
	}
	return u
}

func (u *Updater) capabilities(caps []string) []string {
	if u.managed {
		return append(caps, "agent.manual-update.v1")
	}
	return caps
}

// A receipt may repeat until the server records the result. A new request
// invalidates even a download that already finished while the host was busy.
func (u *Updater) request(id string) {
	if id == u.requestID {
		return
	}
	u.stopDownload()
	u.requestID, u.status = id, ""
}

func (u *Updater) stopDownload() {
	if u.cancel != nil {
		u.cancel()
		u.cancel = nil
	}
}

var errNoRelease = errors.New("release GitHub non disponibile")

// poll runs on the heartbeat loop. Download off-thread, then recheck both
// the current policy and host activity before handing off to systemd.
func (u *Updater) poll(ctx context.Context, repo string, idle bool) bool {
	if !u.managed {
		return false
	}
	if repo != u.repo {
		u.stopDownload()
		u.repo = repo
	}
	if u.ready != nil {
		valid := u.requestID != "" && u.cancel != nil && ValidUpstream(repo)
		if valid && !idle {
			return false
		}
		select {
		case pkg := <-u.ready:
			u.ready = nil
			u.stopDownload()
			if pkg.path != "" {
				defer os.Remove(pkg.path)
			}
			if !valid || ctx.Err() != nil {
				return false
			}
			u.status = "failed"
			if pkg.err != nil {
				if errors.Is(pkg.err, errNoRelease) {
					u.status = "missing"
				}
				log.Printf("Aggiornamento agent: %v", pkg.err)
				return false
			}
			if pkg.path == "" {
				u.status = "current"
				return false
			}
			if err := os.Rename(pkg.path, updateFile); err != nil {
				log.Printf("Preparazione aggiornamento agent: %v", err)
				return false
			}
			defer os.Remove(updateFile)
			log.Printf("Installazione pilot-agent %s da %s", pkg.version, repo)
			// dpkg restarts this service in postinst. Its own process must live
			// in a separate unit so systemd cannot kill it with the old agent.
			cmd := exec.Command("/usr/bin/systemd-run", "--unit=pilot-agent-update", "--collect", "--wait", "/usr/bin/dpkg", "--refuse-downgrade", "--skip-same-version", "--install", updateFile)
			cmd.Stderr = os.Stderr
			if err := cmd.Run(); err != nil {
				log.Printf("Installazione agent non riuscita: %v", err)
				return false
			}
			return true
		default:
			return false
		}
	}
	if !idle || u.requestID == "" || u.status != "" || !ValidUpstream(repo) || ctx.Err() != nil {
		return false
	}
	u.status = "checking"
	done := make(chan candidate, 1)
	u.ready = done
	download, cancel := context.WithTimeout(ctx, 2*time.Minute)
	u.cancel = cancel
	go func() {
		defer cancel()
		done <- fetchAgent(download, githubClient, repo, u.version, runtime.GOARCH, "/var/lib/pilot-agent")
	}()
	return false
}

var githubClient = &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) > 3 || via[0].URL.Host != "github.com" || req.URL.Scheme != "https" || req.URL.Host != "release-assets.githubusercontent.com" || req.URL.User != nil {
		return errors.New("redirect GitHub non consentito")
	}
	return nil
}}

func getReleaseData(ctx context.Context, client *http.Client, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("download GitHub non riuscito")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errNoRelease
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("risposta GitHub incompleta o troppo grande")
	}
	return data, nil
}

func fetchAgent(ctx context.Context, client *http.Client, repo, current, arch, dir string) candidate {
	fail := func(err error) candidate { return candidate{err: err} }
	if !ValidUpstream(repo) || !stableVersion.MatchString(current) {
		return fail(errors.New("upstream o versione locale non valida"))
	}
	data, err := getReleaseData(ctx, client, "https://api.github.com/repos/"+strings.TrimPrefix(repo, "https://github.com/")+"/releases/latest", 2<<20)
	if err != nil {
		return fail(err)
	}
	var release struct {
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
		Assets            []struct {
			Name, Digest string
			Size         int64
		}
	}
	version := ""
	if err = json.Unmarshal(data, &release); err == nil && !release.Draft && !release.Prerelease && strings.HasPrefix(release.Tag, "v") {
		version = release.Tag[1:]
	}
	if !stableVersion.MatchString(version) {
		return fail(errors.New("release stabile non valida"))
	}
	if err = exec.CommandContext(ctx, "/usr/bin/dpkg", "--compare-versions", version, "gt", current).Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
			return candidate{}
		}
		return fail(err)
	}
	name := "pilot-agent_" + version + "_" + arch + ".deb"
	for _, asset := range release.Assets {
		if asset.Name != name {
			continue
		}
		if asset.Size <= 0 || asset.Size > 64<<20 || !strings.HasPrefix(asset.Digest, "sha256:") {
			return fail(errors.New("dimensione o digest GitHub non valido"))
		}
		deb, err := getReleaseData(ctx, client, repo+"/releases/download/"+release.Tag+"/"+name, asset.Size)
		if err != nil {
			return fail(err)
		}
		if int64(len(deb)) != asset.Size || fmt.Sprintf("sha256:%x", sha256.Sum256(deb)) != asset.Digest {
			return fail(errors.New("digest del pacchetto errato"))
		}
		f, err := os.CreateTemp(dir, ".update-*.deb")
		if err != nil {
			return fail(err)
		}
		_, err = f.Write(deb)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			os.Remove(f.Name())
			return fail(errors.New("scrittura pacchetto fallita"))
		}
		for field, want := range map[string]string{"Package": "pilot-agent", "Version": version, "Architecture": arch} {
			b, err := exec.CommandContext(ctx, "/usr/bin/dpkg-deb", "-f", f.Name(), field).Output()
			if err != nil || strings.TrimSpace(string(b)) != want {
				os.Remove(f.Name())
				return fail(fmt.Errorf("campo %s del pacchetto non valido", field))
			}
		}
		return candidate{path: f.Name(), version: version}
	}
	return fail(fmt.Errorf("%w: allegato %s assente", errNoRelease, name))
}
