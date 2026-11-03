package collect

import (
	"syscall"

	"github.com/weiyi0/fleetd/proto"
)

func disks(ms []mount) []proto.Disk {
	out := []proto.Disk{}
	for _, m := range ms {
		var st syscall.Statfs_t
		if syscall.Statfs(m.point, &st) != nil || st.Blocks == 0 {
			continue
		}
		bs := uint64(st.Bsize)
		out = append(out, proto.Disk{
			Mount: m.point, Device: m.device, FSType: m.fstype,
			// Same as df: Used/Total is df's Use%, the root-reserved blocks are excluded.
			Total:      (st.Blocks - st.Bfree + st.Bavail) * bs,
			Used:       (st.Blocks - st.Bfree) * bs,
			Inodes:     st.Files,
			InodesUsed: st.Files - st.Ffree,
		})
	}
	return out
}
