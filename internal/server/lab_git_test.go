package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLabRejectsUnsignedAndUnrelatedPushes(t *testing.T) {
	key := strings.Repeat("x", 48)
	t.Setenv("LAB_HOOK", key)
	body := `{"ref":"refs/heads/main","repository":{"id":1,"full_name":"another/repo"},"after":"` + strings.Repeat("a", 40) + `"}`
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(body))
	for signature, status := range map[string]int{"": 403, "abcd": 403, hex.EncodeToString(mac.Sum(nil)): 400} {
		r := httptest.NewRequest("POST", "/api/lab/gitea/push", strings.NewReader(body))
		r.Header.Set("X-Gitea-Signature", signature)
		r.Header.Set("X-Gitea-Event", "push")
		w := httptest.NewRecorder()
		api{}.labPush(w, r)
		if w.Code != status {
			t.Fatalf("expected %d, got %d", status, w.Code)
		}
	}
}

func TestProjectUsesOnlyPinnedGitFiles(t *testing.T) {
	sha := strings.Repeat("a", 40)
	kind := "file"
	get := func(path string, dst any) bool {
		var data string
		switch path {
		case "":
			data = `{"full_name":"pilotlab/studio","id":42}`
		case "/git/commits/" + sha:
			data = `{"sha":"` + sha + `"}`
		case "/contents/.pilot/pilot.yml?ref=" + sha:
			data = `{"type":"` + kind + `","path":".pilot/pilot.yml","encoding":"base64","content":"b2s="}`
		default:
			t.Fatal("unexpected Git request", path)
		}
		return json.Unmarshal([]byte(data), dst) == nil
	}
	if !verifyCommit(get, 42, sha) || verifyCommit(get, 43, sha) {
		t.Fatal("repository identity")
	}
	if string(projectFile(get, sha, ".pilot/pilot.yml")) != "ok" {
		t.Fatal("missing file")
	}
	kind = "symlink"
	if projectFile(get, sha, ".pilot/pilot.yml") != nil {
		t.Fatal("accepted symlink")
	}
}
