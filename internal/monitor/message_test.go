package monitor

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestNotificationMatchesPreview(t *testing.T) {
	raw, err := os.ReadFile("testdata/messages.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Rule    Rule
		Preview string
	}
	if err = json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		resource := "Studio {host}"
		placeholder := c.Rule.Group
		if placeholder == "cert" {
			placeholder = "domain"
		}
		expected := strings.Replace(c.Preview, "{"+placeholder+"}", resource, 1)
		if got := c.Rule.message(resource, "alert"); got != expected {
			t.Errorf("want %q got %q", expected, got)
		}
		if got := c.Rule.message(resource, "recovery"); !strings.Contains(got, resource) || !strings.Contains(got, "rientrato") {
			t.Error(got)
		}
	}
}
