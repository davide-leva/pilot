package pve

import "testing"

func TestConfig(t *testing.T) {
	c := Config{Name: "Datacenter", Endpoint: "https://PVE.example.org:8006/", TokenID: "pilot@pve!read", Token: "secret"}
	if err := c.Validate(); err != nil || c.Endpoint != "https://pve.example.org:8006" {
		t.Fatal("valid source rejected")
	}
	for _, bad := range []string{"http://pve.local", "https://user@pve.local", "https://pve.local/api", "https://pve.local?other", "https://pve.local:0", "https://pve.local:99999"} {
		invalid := c
		invalid.Endpoint = bad
		if invalid.Validate() == nil {
			t.Fatal(bad)
		}
	}
	c.TokenID = "pilot@pve!read\r\n"
	c.Token = "bad\r\nvalue"
	if c.Validate() == nil {
		t.Fatal("invalid token accepted")
	}
}
