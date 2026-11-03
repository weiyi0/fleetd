package collect

import (
	"reflect"
	"testing"
)

func TestParsers(t *testing.T) {
	idle, total := parseCPU("cpu  100 0 50 800 50 0 0 0 0 0\ncpu0 1 2 3 4 5\n")
	if idle != 850 || total != 1000 {
		t.Errorf("cpu = %d/%d", idle, total)
	}

	m := parseMeminfo("MemTotal:       2048 kB\nMemAvailable:   1024 kB\nHugePages_Total:       0\n")
	if m["MemTotal"] != 2048*1024 || m["MemAvailable"] != 1024*1024 || m["HugePages_Total"] != 0 {
		t.Errorf("meminfo = %v", m)
	}

	load, procs := parseLoadavg("0.52 0.40 0.31 2/187 12345\n")
	if load != [3]float64{0.52, 0.40, 0.31} || procs != 187 {
		t.Errorf("loadavg = %v %d", load, procs)
	}

	nd := parseNetDev(`Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 1000 10 0 0 0 0 0 0 1000 10 0 0 0 0 0 0
  eth0: 5000 40 0 0 0 0 0 0 7000 50 0 0 0 0 0 0
`)
	if len(nd) != 1 || nd[0].Name != "eth0" || nd[0].RxBytes != 5000 || nd[0].TxBytes != 7000 {
		t.Errorf("netdev = %+v", nd)
	}

	route := "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\nwg0\t0000420A\t00000000\t0001\t0\t0\t0\t00FFFFFF\neth0\t00000000\t0100A8C0\t0003\t0\t0\t100\t00000000\n"
	if got := parseDefaultIface(route); got != "eth0" {
		t.Errorf("default iface = %q", got)
	}

	tcp := "  sl  local_address rem_address   st\n   0: 0100007F:1F90 00000000:0000 0A\n   1: 0100007F:1F90 0100007F:D2A4 01\n"
	if n := countEstablished(tcp); n != 1 {
		t.Errorf("established = %d", n)
	}

	ms := parseMounts(`/dev/vda1 / ext4 rw 0 0
proc /proc proc rw 0 0
/dev/vda1 /var/lib/docker ext4 rw 0 0
overlay /var/lib/docker/overlay2/abc/merged overlay rw 0 0
/dev/vdb1 /mnt/my\040disk xfs rw 0 0
`)
	want := []mount{{"/dev/vda1", "/", "ext4"}, {"/dev/vdb1", "/mnt/my disk", "xfs"}}
	if !reflect.DeepEqual(ms, want) {
		t.Errorf("mounts = %+v", ms)
	}

	if u := parseFailedUnits("fwupd-refresh.service loaded failed failed Refresh fwupd\n"); !reflect.DeepEqual(u, []string{"fwupd-refresh.service"}) {
		t.Errorf("units = %v", u)
	}
	if u := parseFailedUnits(""); u == nil || len(u) != 0 {
		t.Errorf("no failed units must be empty, not nil: %v", u)
	}

	cs := parseDocker("sub2api\trunning\tUp 3 hours (healthy)\nold\texited\tExited (1) 2 days ago\n")
	if len(cs) != 2 || cs[1].State != "exited" || cs[0].Status != "Up 3 hours (healthy)" {
		t.Errorf("docker = %+v", cs)
	}

	wg := parseWG("wg0\tPRIV\tPUB\t51820\toff\n" +
		"wg0\tPEER1\t(none)\t1.2.3.4:51820\t10.0.0.2/32\t1700000000\t100\t200\t25\n" +
		"wg0\tPEER2\t(none)\t(none)\t10.0.0.3/32\t0\t0\t0\toff\n")
	if len(wg) != 2 || wg[0].Endpoint != "1.2.3.4:51820" || wg[0].LastHandshake != 1700000000 || wg[1].Endpoint != "" {
		t.Errorf("wg = %+v", wg)
	}

	if s := osRelease("NAME=OpenWrt\nPRETTY_NAME=\"OpenWrt 23.05.3\"\n"); s != "OpenWrt 23.05.3" {
		t.Errorf("os = %q", s)
	}
}
