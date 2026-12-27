package projects

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestArtifactAttempt(t *testing.T) {
	for _, pair := range [][2]int64{{0, 0}, {0, 1}, {1, 1}, {2, 2}} {
		if !artifactAttemptMatches(pair[0], pair[1]) {
			t.Fatal(pair)
		}
	}
	if artifactAttemptMatches(0, 2) || artifactAttemptMatches(1, 2) || artifactAttemptMatches(2, 1) {
		t.Fatal("attempt mismatch accepted")
	}
}

func TestSinglePlatformIndex(t *testing.T) {
	sha := strings.Repeat("a", 40)
	config := []byte(fmt.Sprintf(`{"config":{"Labels":{"org.opencontainers.image.revision":"%s"}}}`, sha))
	child := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":"%s","config":{"digest":"%s"},"layers":[{"digest":"%s"}]}`, ociManifest, hash(config), hash([]byte("layer"))))
	image := fmt.Sprintf(`{"mediaType":"%s","digest":"%s","platform":{"os":"linux","architecture":"amd64"}}`, ociManifest, hash(child))
	attestation := fmt.Sprintf(`{"mediaType":"%s","digest":"%s","platform":{"os":"unknown","architecture":"unknown"},"annotations":{"vnd.docker.reference.type":"attestation-manifest","vnd.docker.reference.digest":"%s"}}`, ociManifest, hash([]byte("attestation")), hash(child))
	index := func(second string) []byte {
		return []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":"%s","manifests":[%s,%s]}`, ociIndex, image, second))
	}
	raw := index(attestation)
	private := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/user" {
			if !private || r.Header.Get("Authorization") != "token repo-only" {
				t.Error("wrong provider credential")
			}
			fmt.Fprint(w, `{"login":"operator"}`)
			return
		}
		if r.URL.Path == "/v2/token" {
			if private {
				if r.Header.Get("Authorization") == "" {
					w.WriteHeader(401)
					return
				}
				user, token, ok := r.BasicAuth()
				if !ok || user != "operator" || token != "repo-only" || r.URL.Query().Get("scope") != "repository:team/app:pull" {
					t.Error("wrong login or grant")
				}
				fmt.Fprint(w, `{"access_token":"package-only"}`)
				return
			}
			if r.Header.Get("Authorization") != "" || r.URL.Query().Get("scope") != "repository:team/app:pull" {
				t.Error("wrong token scope")
			}
			fmt.Fprint(w, `{"token":"public"}`)
			return
		}
		want := "Bearer public"
		if private {
			want = "Bearer package-only"
		}
		if r.Header.Get("Authorization") != want {
			if r.Header.Get("Authorization") != "" {
				t.Error("credential leaked to manifest")
			}
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v2/team/app/manifests/" + hash(raw):
			w.Write(raw)
		case "/v2/team/app/manifests/" + hash(child):
			w.Write(child)
		case "/v2/team/app/blobs/" + hash(config):
			w.Write(config)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	prev := http.DefaultTransport
	http.DefaultTransport = srv.Client().Transport
	defer func() { http.DefaultTransport = prev }()
	c := Connector{Origin: srv.URL, Token: "repo-only", Policy: Policy{Imported: true, Image: strings.TrimPrefix(srv.URL, "https://") + "/team/app"}}
	if !c.verifyImage(t.Context(), sha, hash(raw)) || c.verifyImage(t.Context(), strings.Repeat("b", 40), hash(raw)) {
		t.Fatal("wrong revision check")
	}
	private = true
	c.RegistryPrivate = true
	if !c.verifyImage(t.Context(), sha, hash(raw)) {
		t.Fatal("provider token exchange failed")
	}
	c.Origin = "https://other.invalid"
	if c.verifyImage(t.Context(), sha, hash(raw)) {
		t.Fatal("provider token used on another origin")
	}
	for _, bad := range []string{image, strings.ReplaceAll(attestation, hash(child), hash(config))} {
		var doc ociDocument
		if json.Unmarshal(index(bad), &doc) != nil || doc.singleImage() != "" {
			t.Fatal("unexpected child accepted")
		}
	}
}
