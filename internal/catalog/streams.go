package catalog

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

type socket struct {
	Protocol, IP string
	Port         uint16
}
type networkState struct {
	Identity               string
	Proxy, Host, Published []socket
	Addresses              []string
}

var errNetwork = errors.New("ascolti o pubblicazioni Docker non verificabili. Verifica il feed di inventario NPM")

func liveNetwork(ctx context.Context) (networkState, error) {
	var n networkState
	conn, e := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", "/inventory/live")
	if e != nil {
		return n, errNetwork
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(6 * time.Second))
	if json.NewDecoder(conn).Decode(&n) != nil || n.Identity == "" || len(n.Addresses) == 0 || n.Host == nil || n.Proxy == nil || n.Published == nil {
		return n, errNetwork
	}
	return n, nil
}

// An IPv6 wildcard can also own IPv4 unless IPV6_V6ONLY is known.
func occupied(list []socket, proto string, ap netip.AddrPort) bool {
	for _, l := range list {
		if l.Port != ap.Port() || l.Protocol != proto {
			continue
		}
		ip, e := netip.ParseAddr(l.IP)
		if e != nil {
			return true
		}
		ip = ip.Unmap()
		a := ap.Addr().Unmap()
		if ip == a || ip.IsUnspecified() && (ip.Is6() || a.Is4()) || a.IsUnspecified() && (a.Is6() || ip.Is4()) {
			return true
		}
	}
	return false
}
func (n networkState) check(w Resource, old uint16) error {
	ap, e := netip.ParseAddrPort(w.Listen)
	if e != nil || ap.Port() == 0 {
		return ErrUnsupported
	}
	if !ap.Addr().Is4() || !ap.Addr().IsUnspecified() {
		if !slices.Contains(n.Addresses, ap.Addr().String()) {
			return errors.New("indirizzo non assegnato all’host")
		}
		if occupied(n.Host, w.Protocol, ap) || occupied(n.Published, w.Protocol, ap) {
			return errors.New("indirizzo occupato sull’host da un socket o da Docker")
		}
		return errors.New("NPM non supporta il vincolo a un IP. Nessuna pubblicazione sull’host")
	}
	if old != 0 && !occupied(n.Proxy, w.Protocol, netip.AddrPortFrom(ap.Addr(), old)) {
		return errNetwork
	}
	if ap.Port() != old && occupied(n.Proxy, w.Protocol, ap) {
		return errors.New("porta occupata nel container NPM")
	}
	return nil
}
func (n networkState) admin() []socket {
	var out []socket
	for _, s := range append(slices.Clone(n.Host), n.Published...) {
		if s.Port == 22 && s.Protocol == "tcp" {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b socket) int { return strings.Compare(a.IP, b.IP) })
	return out
}
func (a Adapter) streamPlan(ctx context.Context, c *Change, doc map[string]any) error {
	w := c.Comparison.Desired
	var info struct {
		Version struct{ Major, Minor, Revision int }
	}
	if a.get(ctx, "/api/", &info) != nil || info.Version.Major != 2 || info.Version.Minor != 17 || info.Version.Revision != 1 {
		return errors.New("capacità di binding NPM non verificate per questa versione")
	}
	port, ok := doc["incoming_port"].(float64)
	if !ok || port < 1 || port > 65535 || doc["certificate_id"] != float64(0) || doc["tcp_forwarding"] != (w.Protocol == "tcp") || doc["udp_forwarding"] != (w.Protocol == "udp") || w.Protocol != "tcp" && w.Protocol != "udp" {
		return ErrUnsupported
	}
	n, e := liveNetwork(ctx)
	if e != nil {
		return e
	}
	if e = n.check(w, uint16(port)); e != nil {
		return e
	}
	c.network = &n
	doc["pilot_namespace"] = n.Identity
	doc["pilot_admin"] = n.admin()
	ap, _ := netip.ParseAddrPort(w.Listen)
	host, p, _ := net.SplitHostPort(w.Upstream)
	target, _ := strconv.Atoi(p)
	if StreamTarget(w.Upstream) == "" || host == proxyHost() || Lab && (w.Protocol == "tcp" && host != "gitea" || w.Protocol == "udp" && host != "studio") {
		return errors.New("nel lab sono verificabili Git SSH su gitea e UDP su studio")
	}
	c.fields = map[string]any{"forwarding_host": host, "forwarding_port": float64(target), "incoming_port": float64(ap.Port())}
	return nil
}
func (c Change) probeStream(ctx context.Context) error {
	w := c.Comparison.Desired
	ap, _ := netip.ParseAddrPort(w.Listen)
	addr := net.JoinHostPort(proxyHost(), strconv.Itoa(int(ap.Port())))
	for i := 0; i < 5; i++ {
		select {
		case <-ctx.Done():
			return ErrProvider
		case <-time.After(300 * time.Millisecond):
		}
		if !Lab || streamResponds(ctx, w, addr) {
			n, e := liveNetwork(ctx)
			if e == nil && n.Identity == c.network.Identity && reflect.DeepEqual(n.admin(), c.network.admin()) && n.check(w, ap.Port()) == nil {
				return nil
			}
		}
	}
	return ErrProvider
}
func streamResponds(ctx context.Context, w Resource, addr string) bool {
	conn, e := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, w.Protocol, addr)
	if e != nil {
		return false
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(time.Second))
	if w.Protocol == "tcp" {
		line, e := bufio.NewReaderSize(conn, 256).ReadSlice('\n')
		return e == nil && strings.HasPrefix(string(line), "SSH-2.0-")
	}
	if _, e = conn.Write([]byte("pilot-check")); e != nil {
		return false
	}
	var b [64]byte
	n, e := conn.Read(b[:])
	_, p, _ := net.SplitHostPort(w.Upstream)
	return e == nil && string(b[:n]) == "studio-"+p
}
