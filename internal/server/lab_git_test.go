package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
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
