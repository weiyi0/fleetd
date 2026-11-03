//go:build !linux

package collect

import "github.com/weiyi0/fleetd/proto"

// The agent only targets Linux; this keeps the package buildable for development elsewhere.
func disks([]mount) []proto.Disk { return nil }
