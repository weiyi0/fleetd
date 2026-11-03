package proto

// Commands are signed by an admin's Ed25519 key in the browser; the server only relays them.
// The agent verifies Sig over Payload exactly as received, then parses Payload as a Command.

const (
	TypeExec       = "exec"        // server → agent, Signed (Command kind "exec")
	TypeExecOutput = "exec_output" // agent → server, ExecOutput
	TypeExecDone   = "exec_done"   // agent → server, ExecDone

	TypeShellOpen   = "shell_open"   // server → agent, ShellOpen (Command kind "shell")
	TypeShellData   = "shell_data"   // both ways, ShellData
	TypeShellResize = "shell_resize" // server → agent, ShellResize
	TypeShellClose  = "shell_close"  // both ways, ShellClose

	KindExec  = "exec"
	KindShell = "shell"
)

// Signed carries the exact signed bytes. []byte fields are base64 in JSON.
type Signed struct {
	Payload []byte `json:"payload"`
	Sig     []byte `json:"sig"`
	Signer  []byte `json:"signer"` // Ed25519 public key; must be in the agent's trusted_signers
}

// Command is the signed payload.
type Command struct {
	V         int      `json:"v"`
	ID        string   `json:"id"`      // random, single use
	Kind      string   `json:"kind"`    // KindExec or KindShell
	Targets   []string `json:"targets"` // agent fingerprints
	Argv      []string `json:"argv,omitempty"`
	Action    string   `json:"action,omitempty"` // allowlist entry name, instead of Argv
	IssuedAt  int64    `json:"issued_at"`        // unix seconds
	ExpiresAt int64    `json:"expires_at"`
	Timeout   int      `json:"timeout,omitempty"` // seconds, exec only
}

type ExecOutput struct {
	ID   string `json:"id"`
	Data []byte `json:"data"`
}

type ExecDone struct {
	ID         string `json:"id"`
	ExitCode   int    `json:"exit_code"`
	Error      string `json:"error,omitempty"` // rejected, failed to start, timed out
	Truncated  bool   `json:"truncated,omitempty"`
	DurationMS int64  `json:"duration_ms"`
}

type ShellOpen struct {
	Signed Signed `json:"signed"`
	Rows   uint16 `json:"rows"`
	Cols   uint16 `json:"cols"`
}

// SID is the Command ID of the shell's signed payload.
type ShellData struct {
	SID  string `json:"sid"`
	Data []byte `json:"data"`
}

type ShellResize struct {
	SID  string `json:"sid"`
	Rows uint16 `json:"rows"`
	Cols uint16 `json:"cols"`
}

type ShellClose struct {
	SID    string `json:"sid"`
	Reason string `json:"reason,omitempty"`
}
