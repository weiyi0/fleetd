// Package collect reads system metrics from /proc, /sys and a few standard CLIs.
// Parsers take file contents as strings so they are testable on any OS.
package collect

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/weiyi0/fleetd/proto"
)

type netSample struct{ rx, tx uint64 }

// Collector keeps the previous sample so it can report CPU usage and network rates.
type Collector struct {
	prevIdle, prevTotal uint64
	prevNet             map[string]netSample
	prevTime            time.Time
}

func read(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

// Report samples fast metrics, plus disks/services/containers/WireGuard when slow is set.
func (c *Collector) Report(ctx context.Context, slow bool) proto.Report {
	now := time.Now()
	r := proto.Report{Time: now.Unix()}

	idle, total := parseCPU(read("/proc/stat"))
	if c.prevTotal > 0 && total > c.prevTotal {
		r.CPU = 100 * (1 - float64(idle-c.prevIdle)/float64(total-c.prevTotal))
	}
	c.prevIdle, c.prevTotal = idle, total

	mem := parseMeminfo(read("/proc/meminfo"))
	r.MemTotal, r.MemAvailable = mem["MemTotal"], mem["MemAvailable"]
	r.SwapTotal, r.SwapFree = mem["SwapTotal"], mem["SwapFree"]
	r.Load, r.Procs = parseLoadavg(read("/proc/loadavg"))
	if f := strings.Fields(read("/proc/uptime")); len(f) > 0 {
		up, _ := strconv.ParseFloat(f[0], 64)
		r.Uptime = uint64(up)
	}
	r.TCPConns = countEstablished(read("/proc/net/tcp")) + countEstablished(read("/proc/net/tcp6"))
	r.DefaultIface = parseDefaultIface(read("/proc/net/route"))

	r.Net = parseNetDev(read("/proc/net/dev"))
	dt := now.Sub(c.prevTime).Seconds()
	cur := make(map[string]netSample, len(r.Net))
	for i := range r.Net {
		n := &r.Net[i]
		cur[n.Name] = netSample{n.RxBytes, n.TxBytes}
		// Counters can reset (interface re-created); skip rates for that sample.
		if p, ok := c.prevNet[n.Name]; ok && dt > 0 && n.RxBytes >= p.rx && n.TxBytes >= p.tx {
			n.RxRate = float64(n.RxBytes-p.rx) / dt
			n.TxRate = float64(n.TxBytes-p.tx) / dt
		}
	}
	c.prevNet, c.prevTime = cur, now

	if slow {
		r.Slow = &proto.Slow{
			Disks:       disks(parseMounts(read("/proc/mounts"))),
			FailedUnits: failedUnits(ctx),
			Containers:  containers(ctx),
			WireGuard:   wireguard(ctx),
		}
	}
	return r
}

func Info() proto.HostInfo {
	h, _ := os.Hostname()
	mem := parseMeminfo(read("/proc/meminfo"))
	return proto.HostInfo{
		Hostname:     h,
		OS:           osRelease(read("/etc/os-release")),
		Kernel:       strings.TrimSpace(read("/proc/sys/kernel/osrelease")),
		Arch:         runtime.GOARCH,
		CPUModel:     cpuModel(read("/proc/cpuinfo")),
		Cores:        runtime.NumCPU(),
		MemTotal:     mem["MemTotal"],
		AgentVersion: proto.Version,
	}
}

func lines(s string) []string { return strings.Split(strings.TrimSpace(s), "\n") }

func atou(s string) uint64 { n, _ := strconv.ParseUint(s, 10, 64); return n }

// parseCPU returns idle (idle+iowait) and total jiffies from the aggregate "cpu" line.
func parseCPU(s string) (idle, total uint64) {
	for _, l := range lines(s) {
		f := strings.Fields(l)
		if len(f) < 5 || f[0] != "cpu" {
			continue
		}
		// user nice system idle iowait irq softirq steal (guest is already in user)
		for i, v := range f[1:min(len(f), 9)] {
			n := atou(v)
			total += n
			if i == 3 || i == 4 {
				idle += n
			}
		}
		return
	}
	return
}

// parseMeminfo returns values in bytes.
func parseMeminfo(s string) map[string]uint64 {
	m := map[string]uint64{}
	for _, l := range lines(s) {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		f := strings.Fields(v)
		if len(f) == 0 {
			continue
		}
		n := atou(f[0])
		if len(f) > 1 && f[1] == "kB" {
			n *= 1024
		}
		m[k] = n
	}
	return m
}

func parseLoadavg(s string) (load [3]float64, procs int) {
	f := strings.Fields(s)
	if len(f) < 4 {
		return
	}
	for i := range 3 {
		load[i], _ = strconv.ParseFloat(f[i], 64)
	}
	if _, total, ok := strings.Cut(f[3], "/"); ok {
		procs, _ = strconv.Atoi(total)
	}
	return
}

func parseNetDev(s string) []proto.NetIface {
	var out []proto.NetIface
	for _, l := range lines(s) {
		name, rest, ok := strings.Cut(l, ":")
		name = strings.TrimSpace(name)
		f := strings.Fields(rest)
		if !ok || name == "lo" || len(f) < 9 {
			continue
		}
		out = append(out, proto.NetIface{Name: name, RxBytes: atou(f[0]), TxBytes: atou(f[8])})
	}
	return out
}

// parseDefaultIface returns the interface of the IPv4 default route.
func parseDefaultIface(s string) string {
	for _, l := range lines(s) {
		f := strings.Fields(l)
		if len(f) > 7 && f[1] == "00000000" && f[7] == "00000000" {
			return f[0]
		}
	}
	return ""
}

func countEstablished(s string) int {
	n := 0
	for _, l := range lines(s) {
		if f := strings.Fields(l); len(f) > 3 && f[3] == "01" {
			n++
		}
	}
	return n
}

type mount struct{ device, point, fstype string }

var realFS = map[string]bool{
	"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true,
	"f2fs": true, "zfs": true, "vfat": true, "exfat": true, "ntfs3": true,
	"overlay": true, // OpenWrt root
}

func parseMounts(s string) []mount {
	var out []mount
	seen := map[string]bool{}
	for _, l := range lines(s) {
		f := strings.Fields(l)
		if len(f) < 3 || !realFS[f[2]] || seen[f[0]] {
			continue
		}
		// Docker's per-container overlays would flood the list.
		if strings.Contains(f[1], "/docker/") || strings.Contains(f[1], "/containerd/") {
			continue
		}
		seen[f[0]] = true
		out = append(out, mount{f[0], unescapeMount(f[1]), f[2]})
	}
	return out
}

// unescapeMount decodes octal escapes such as "\040" (space) used in /proc/mounts.
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func run(ctx context.Context, name string, args ...string) (string, bool) {
	if _, err := exec.LookPath(name); err != nil {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err == nil
}

func failedUnits(ctx context.Context) []string {
	out, ok := run(ctx, "systemctl", "list-units", "--state=failed", "--no-legend", "--plain")
	if !ok {
		return nil
	}
	return parseFailedUnits(out)
}

func parseFailedUnits(s string) []string {
	units := []string{}
	for _, l := range lines(s) {
		if f := strings.Fields(l); len(f) > 0 {
			units = append(units, f[0])
		}
	}
	return units
}

func containers(ctx context.Context) []proto.Container {
	out, ok := run(ctx, "docker", "ps", "-a", "--format", "{{.Names}}\t{{.State}}\t{{.Status}}")
	if !ok {
		return nil
	}
	return parseDocker(out)
}

func parseDocker(s string) []proto.Container {
	cs := []proto.Container{}
	for _, l := range lines(s) {
		f := strings.SplitN(l, "\t", 3)
		if len(f) == 3 {
			cs = append(cs, proto.Container{Name: f[0], State: f[1], Status: f[2]})
		}
	}
	return cs
}

func wireguard(ctx context.Context) []proto.WGPeer {
	out, ok := run(ctx, "wg", "show", "all", "dump")
	if !ok {
		return nil
	}
	return parseWG(out)
}

// parseWG reads `wg show all dump`; peer lines have 9 tab-separated fields.
func parseWG(s string) []proto.WGPeer {
	peers := []proto.WGPeer{}
	for _, l := range lines(s) {
		f := strings.Split(l, "\t")
		if len(f) != 9 {
			continue
		}
		hs, _ := strconv.ParseInt(f[5], 10, 64)
		ep := f[3]
		if ep == "(none)" {
			ep = ""
		}
		peers = append(peers, proto.WGPeer{
			Iface: f[0], PublicKey: f[1], Endpoint: ep, LastHandshake: hs,
			RxBytes: atou(f[6]), TxBytes: atou(f[7]),
		})
	}
	return peers
}

func osRelease(s string) string {
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "PRETTY_NAME="); ok {
			return strings.Trim(v, `"'`)
		}
	}
	return ""
}

func cpuModel(s string) string {
	for _, l := range lines(s) {
		if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "model name" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
