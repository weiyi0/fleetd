package main

import (
	"bytes"
	"context"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/weiyi0/fleetd/proto"
)

type recorder struct {
	mu  sync.Mutex
	out bytes.Buffer
}

func (r *recorder) send(typ string, v any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if o, ok := v.(proto.ExecOutput); ok {
		if len(o.Data) > outputChunk {
			panic("chunk too large for one message")
		}
		r.out.Write(o.Data)
	}
	return nil
}

func TestRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	run := func(timeout int, script string) (proto.ExecDone, string) {
		var r recorder
		cm := newCommander(context.Background(), nil, r.send)
		d := cm.run(proto.Command{ID: "x", Timeout: timeout}, []string{"sh", "-c", script})
		return d, r.out.String()
	}

	d, out := run(0, "echo hello; echo oops >&2; exit 3")
	if d.ExitCode != 3 || d.Error != "" || out != "hello\noops\n" {
		t.Errorf("exit = %+v, out = %q", d, out)
	}

	d, out = run(0, "head -c 3000000 /dev/zero")
	if !d.Truncated || len(out) != maxOutput || d.ExitCode != 0 {
		t.Errorf("truncation: %+v len=%d", d, len(out))
	}

	d, _ = run(1, "sleep 30")
	if !strings.Contains(d.Error, "timed out") || d.DurationMS > 10_000 {
		t.Errorf("timeout: %+v", d)
	}

	if d, _ := run(0, "exec /nonexistent"); d.ExitCode == 0 {
		t.Errorf("missing binary: %+v", d)
	}
}
