package catalog

import "testing"

func TestProviderGate(t *testing.T) {
	if Lab {
		t.Skip("gate di produzione")
	}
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

func TestStaticGate(t *testing.T) {
	if Lab {
		t.Skip("production only")
	}
	const panel = "http://npm.example:81"
	t.Setenv("PILOT_NPM_URL", panel)
	t.Setenv("PILOT_PROVIDER_WRITES", "0")
	t.Setenv("PILOT_STATIC_WRITES", "1")
	t.Setenv("PILOT_STATIC_NPM_ORIGIN", "http://other.example")
	if StaticWritable(panel) || StaticWritable("http://other.example") {
		t.Fatal("unapproved endpoint")
	}
	t.Setenv("PILOT_STATIC_NPM_ORIGIN", panel)
	if !StaticWritable(panel) || !StaticWritable(Cloudflare) || Writable(panel) || Writable(Cloudflare) {
		t.Fatal("invalid static write scope")
	}
}
