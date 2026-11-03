// Package proto defines the wire format shared by fleetd-server and fleetd-agent.
//
// Every WebSocket binary message carries exactly one Noise ciphertext. The
// first two messages are the Noise IK handshake (payloads Hello / Welcome);
// every message after that decrypts to a JSON Envelope.
package proto

import (
	"encoding/json"
	"time"
)

// Version is set at build time: -ldflags "-X github.com/weiyi0/fleetd/proto.Version=0.2.0".
var Version = "0.0.0-dev"

// Envelope types.
const (
	TypeInfo         = "info"          // agent → server, HostInfo
	TypeReport       = "report"        // agent → server, Report
	TypePing         = "ping"          // server → agent, no data; lets the agent detect a dead link
	TypeUpdate       = "update"        // server → agent, Update
	TypeUpdateResult = "update_result" // agent → server, UpdateResult
)

// Update asks the agent to install a release. The server chooses when, never what:
// the agent only installs a bundle signed by the offline release key and newer than itself.
type Update struct {
	ReleaseID int64  `json:"release_id"`
	Version   string `json:"version"` // informational; the signed manifest is authoritative
}

type UpdateResult struct {
	Version string `json:"version"`
	Error   string `json:"error,omitempty"` // empty: installed, agent restarts now
}

const (
	PingEvery   = 30 * time.Second
	RecvTimeout = 75 * time.Second // both sides drop a connection silent for this long
)

// Welcome statuses.
const (
	StatusApproved = "approved"
	StatusPending  = "pending"
	StatusRejected = "rejected"
)

type Envelope struct {
	Type string          `json:"t"`
	Data json.RawMessage `json:"d,omitempty"`
}

// Hello is the payload of handshake message 1 (agent → server).
type Hello struct {
	Version  string `json:"version"`
	Hostname string `json:"hostname"`
}

// Welcome is the payload of handshake message 2 (server → agent).
// Anything other than StatusApproved is followed by the server closing the connection.
type Welcome struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// HostInfo is static information, sent on connect and hourly.
type HostInfo struct {
	Hostname     string `json:"hostname"`
	OS           string `json:"os"`
	Kernel       string `json:"kernel"`
	Arch         string `json:"arch"`
	CPUModel     string `json:"cpu_model"`
	Cores        int    `json:"cores"`
	MemTotal     uint64 `json:"mem_total"`
	AgentVersion string `json:"agent_version"`
}

// Report is sent every 10 seconds. Slow is filled roughly every 60 seconds.
type Report struct {
	Time         int64      `json:"time"` // unix seconds, agent clock
	CPU          float64    `json:"cpu"`  // percent, all cores
	Load         [3]float64 `json:"load"`
	MemTotal     uint64     `json:"mem_total"`
	MemAvailable uint64     `json:"mem_available"`
	SwapTotal    uint64     `json:"swap_total"`
	SwapFree     uint64     `json:"swap_free"`
	Uptime       uint64     `json:"uptime"` // seconds
	Procs        int        `json:"procs"`
	TCPConns     int        `json:"tcp_conns"`
	DefaultIface string     `json:"default_iface,omitempty"`
	Net          []NetIface `json:"net"`
	Slow         *Slow      `json:"slow,omitempty"`
}

type NetIface struct {
	Name    string  `json:"name"`
	RxBytes uint64  `json:"rx_bytes"`
	TxBytes uint64  `json:"tx_bytes"`
	RxRate  float64 `json:"rx_rate"` // bytes/s
	TxRate  float64 `json:"tx_rate"`
}

type Slow struct {
	Disks       []Disk      `json:"disks"`
	FailedUnits []string    `json:"failed_units"` // nil when systemd is absent
	Containers  []Container `json:"containers"`   // nil when docker is absent
	WireGuard   []WGPeer    `json:"wireguard"`    // nil when wg is absent
}

type Disk struct {
	Mount      string `json:"mount"`
	Device     string `json:"device"`
	FSType     string `json:"fstype"`
	Total      uint64 `json:"total"`
	Used       uint64 `json:"used"`
	InodesUsed uint64 `json:"inodes_used"`
	Inodes     uint64 `json:"inodes"`
}

type Container struct {
	Name   string `json:"name"`
	State  string `json:"state"`  // running, exited, restarting, ...
	Status string `json:"status"` // e.g. "Up 3 hours (healthy)"
}

type WGPeer struct {
	Iface         string `json:"iface"`
	PublicKey     string `json:"public_key"`
	Endpoint      string `json:"endpoint"`
	LastHandshake int64  `json:"last_handshake"` // unix seconds, 0 = never
	RxBytes       uint64 `json:"rx_bytes"`
	TxBytes       uint64 `json:"tx_bytes"`
}
