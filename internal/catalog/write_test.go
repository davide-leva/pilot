package catalog

import "testing"

func TestProviderGate(t *testing.T) {
	t.Setenv("PILOT_NPM_URL", "https://proxy.example:81/")
	t.Setenv("PILOT_PROVIDER_WRITES", "0")
	if Writable(Cloudflare) || Writable("https://proxy.example:81") {
		t.Fatal("default write")
	}
	t.Setenv("PILOT_PROVIDER_WRITES", "1")
	if !Writable(Cloudflare) || !Writable("https://proxy.example:81") || Writable("https://other.example") || proxyHost() != "proxy.example" {
		t.Fatal("configured origin")
	}
	t.Setenv("PILOT_NPM_URL", "http://proxy.example")
	if Writable("http://proxy.example") {
		t.Fatal("insecure token")
	}
}

func TestStaticWritesUseConfiguredProviders(t *testing.T) {
	t.Setenv("PILOT_PROVIDER_WRITES", "0")
	for _, panel := range []string{"http://npm.example:81", "https://npm.example"} {
		t.Setenv("PILOT_NPM_URL", panel+"/")
		if !StaticWritable(panel) || !StaticWritable(Cloudflare) || Writable(panel) || Writable(Cloudflare) {
			t.Fatal("invalid static write scope", panel)
		}
		if StaticWritable("http://other.example") || StaticWritable("") {
			t.Fatal("unconfigured endpoint")
		}
	}
	t.Setenv("PILOT_NPM_URL", "invalid")
	if StaticWritable("invalid") {
		t.Fatal("invalid endpoint")
	}
}
