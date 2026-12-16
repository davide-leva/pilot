package inventory

import (
	"net"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
	pb "pilot/api/proto"
)

var dockerBridge = regexp.MustCompile("^(docker[0-9]+|br-[0-9a-f]{12})$")

func classify(port net.Interface, kind string, physical bool) (string, string) {
	if port.Flags&net.FlagLoopback != 0 {
		return "loopback", "Loopback"
	}
	switch kind {
	case "wireguard":
		return "vpn", "WireGuard"
	case "tun", "tuntap", "tap", "ovpn", "ovpn-dco", "xfrm", "ipip", "ip6tnl", "gre", "gretap", "vti", "vti6":
		if kind == "tuntap" {
			kind = "tun"
		}
		return "vpn", strings.ToUpper(kind)
	case "vlan":
		return "vlan", "VLAN"
	case "bond", "team":
		return "bond", "Bond"
	case "bridge":
		if dockerBridge.MatchString(port.Name) {
			return "docker", "Docker bridge"
		}
		return "virtual", "Bridge"
	case "veth":
		return "veth", "veth"
	case "vxlan", "macvlan", "ipvlan", "macvtap", "dummy", "geneve":
		return "virtual", kind
	}
	if physical {
		if _, err := os.Stat("/sys/class/net/" + port.Name + "/wireless"); err == nil {
			return "physical", "Wi-Fi"
		}
		return "physical", "Ethernet"
	}
	return "other", kind
}

// Netlink reports the driver even when a tunnel has an arbitrary name.
// Inspect all routing tables but never infer remote membership from a route.
func networkMetadata(ports []net.Interface) []*pb.NetworkInterface {
	links, _ := netlink.LinkList()
	kinds := map[int]string{}
	for _, l := range links {
		kinds[l.Attrs().Index] = l.Type()
	}
	routes, _ := netlink.RouteListFiltered(netlink.FAMILY_ALL, &netlink.Route{}, netlink.RT_FILTER_TABLE)
	byLink := map[int][]string{}
	for _, r := range routes {
		if r.Type != unix.RTN_UNICAST || r.Dst == nil || r.Table == unix.RT_TABLE_LOCAL {
			continue
		}
		byLink[r.LinkIndex] = append(byLink[r.LinkIndex], r.Dst.String())
	}
	var result []*pb.NetworkInterface
	for _, port := range ports {
		_, err := os.Stat("/sys/class/net/" + port.Name + "/device")
		physical := err == nil
		category, tech := classify(port, kinds[port.Index], physical)
		p := &pb.NetworkInterface{LocalId: port.Name, Name: port.Name, Physical: physical, LinkUp: port.Flags&net.FlagUp != 0 && port.Flags&net.FlagRunning != 0, HardwareAddr: port.HardwareAddr.String(), Mtu: int32(port.MTU), Category: category, Technology: tech}
		if category == "vpn" {
			dest := byLink[port.Index]
			slices.Sort(dest)
			p.Routes = slices.Compact(dest)
		}
		addrs, _ := port.Addrs()
		for _, addr := range addrs {
			p.Addresses = append(p.Addresses, addr.String())
		}
		slices.Sort(p.Addresses)
		result = append(result, p)
	}
	return result
}
