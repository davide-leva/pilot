package inventory

import (
	"net"
	"testing"
)

func TestNetworkKinds(t *testing.T) {
	for _, tc := range []struct{ name, kind, want string }{
		{"oci", "wireguard", "vpn"}, {"customer", "tuntap", "vpn"}, {"br-0123456789ab", "bridge", "docker"},
		{"docker0", "bridge", "docker"}, {"br-office", "bridge", "virtual"}, {"veth0", "veth", "veth"},
		{"bond0", "bond", "bond"}, {"lan30", "vlan", "vlan"}, {"tun0", "dummy", "virtual"}, {"unidentified", "device", "other"},
	} {
		got, _ := classify(net.Interface{Name: tc.name}, tc.kind, false)
		if got != tc.want {
			t.Errorf("%s (%s) = %s, want %s", tc.name, tc.kind, got, tc.want)
		}
	}
}
