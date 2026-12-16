package inventory

import (
	"context"
	"net"
	"runtime"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	pb "pilot/api/proto"
)

func (c *Collector) Collect(ctx context.Context) *pb.Snapshot {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	s := &pb.Snapshot{CollectedUnixMs: time.Now().UnixMilli(), Arch: runtime.GOARCH, LogicalCount: uint32(runtime.NumCPU())}
	if h, err := host.InfoWithContext(ctx); err == nil {
		s.Platform = h.Platform
		s.PlatformVersion = h.PlatformVersion
		s.Kernel = h.KernelVersion
		s.Uptime = h.Uptime
	}
	if m, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		s.Memory = &pb.Capacity{Used: m.Used, Total: m.Total}
	}
	if d, err := disk.UsageWithContext(ctx, "/"); err == nil {
		s.Root = &pb.Capacity{Used: d.Used, Total: d.Total, Filesystem: d.Fstype}
	}
	if usage, err := cpu.PercentWithContext(ctx, 0, false); err == nil && len(usage) > 0 {
		s.CpuPercent = &usage[0]
	}
	counters, _ := gnet.IOCountersWithContext(ctx, true)
	ports, _ := net.Interfaces()
	s.Interfaces = networkMetadata(ports)
	for _, p := range s.Interfaces {
		for _, c := range counters {
			if c.Name == p.Name {
				p.Received = c.BytesRecv
				p.Sent = c.BytesSent
				break
			}
		}

	}
	s.ListenersAvailable = true
	for _, protocol := range []string{"tcp", "udp"} {
		connections, err := gnet.ConnectionsWithoutUidsWithContext(ctx, protocol)
		if err != nil {
			s.ListenersAvailable = false
			break
		}
		for _, c := range connections {
			if c.Laddr.Port == 0 || protocol == "tcp" && c.Status != "LISTEN" || protocol == "udp" && c.Raddr.Port != 0 {
				continue
			}
			s.Listeners = append(s.Listeners, &pb.Listener{Ip: c.Laddr.IP, Port: c.Laddr.Port, Protocol: protocol})
		}
	}
	s.DockerEnvironments = []*pb.DockerEnvironment{c.docker(ctx, "/var/run/docker.sock")}
	return s
}
