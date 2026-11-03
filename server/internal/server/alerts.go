package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/weiyi0/fleetd/proto"
)

const alertEvery = 5 * time.Second

type alertKey struct {
	machine int64
	kind    string
}

func (s *Server) alertLoop(ctx context.Context) {
	t := time.NewTicker(alertEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := s.evaluate(ctx); err != nil && ctx.Err() == nil {
			slog.Error("alert evaluation", "err", err)
		}
	}
}

// evaluate computes the set of firing alerts, opens new ones and resolves cleared ones.
func (s *Server) evaluate(ctx context.Context) error {
	a := s.cfg.Alerts
	now := time.Now()

	active := map[alertKey]string{}
	rows, err := s.db.Query(ctx, `SELECT machine_id, kind, message FROM alerts WHERE resolved_at IS NULL`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k alertKey
		var msg string
		if err := rows.Scan(&k.machine, &k.kind, &msg); err != nil {
			return err
		}
		active[k] = msg
	}
	if err := rows.Err(); err != nil {
		return err
	}

	type sustained struct {
		cpu, mem float64
		oldest   time.Time
	}
	sus := map[int64]sustained{}
	rows, err = s.db.Query(ctx, `SELECT machine_id, min(cpu), min(mem), min(ts) FROM metrics
		WHERE ts > now() - make_interval(secs => $1) GROUP BY machine_id`, a.Sustain.Seconds())
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var v sustained
		if err := rows.Scan(&id, &v.cpu, &v.mem, &v.oldest); err != nil {
			return err
		}
		sus[id] = v
	}
	if err := rows.Err(); err != nil {
		return err
	}

	type machine struct {
		id       int64
		name     string
		lastSeen *time.Time
		agentNow *int64
		slow     []byte
	}
	var ms []machine
	rows, err = s.db.Query(ctx, `SELECT id, name, last_seen, (report->>'time')::bigint, slow FROM machines WHERE approved`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var m machine
		if err := rows.Scan(&m.id, &m.name, &m.lastSeen, &m.agentNow, &m.slow); err != nil {
			return err
		}
		ms = append(ms, m)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// Right after a restart nobody has reconnected yet; don't call everyone offline.
	grace := now.Sub(s.started) < a.Offline+15*time.Second
	want := map[alertKey]string{}
	names := map[int64]string{}
	for _, m := range ms {
		names[m.id] = m.name
		if m.lastSeen == nil {
			continue // approved but never reported yet: not an outage
		}
		online := now.Sub(*m.lastSeen) < a.Offline
		if !online {
			// Data is stale: keep whatever was firing, neither open nor resolve anything else.
			for k, msg := range active {
				if k.machine == m.id {
					want[k] = msg
				}
			}
			if !grace {
				if _, ok := want[alertKey{m.id, "offline"}]; !ok {
					want[alertKey{m.id, "offline"}] = fmt.Sprintf(tr("Offline: no report for over %s"), a.Offline)
				}
			}
			continue
		}
		if v, ok := sus[m.id]; ok && now.Sub(v.oldest) >= a.Sustain-30*time.Second {
			if v.cpu > a.CPUPercent {
				want[alertKey{m.id, "cpu"}] = fmt.Sprintf(tr("CPU above the limit for %s: over %.0f%%"), a.Sustain, a.CPUPercent)
			}
			if v.mem > a.MemPercent {
				want[alertKey{m.id, "mem"}] = fmt.Sprintf(tr("Memory above the limit for %s: over %.0f%%"), a.Sustain, a.MemPercent)
			}
		}
		var slow proto.Slow
		if m.slow != nil && json.Unmarshal(m.slow, &slow) == nil {
			var agentNow int64
			if m.agentNow != nil {
				agentNow = *m.agentNow
			}
			for k, msg := range slowAlerts(a, slow, agentNow) {
				want[alertKey{m.id, k}] = msg
			}
		}
	}

	var lines []string
	for k, msg := range want {
		if _, ok := active[k]; ok {
			continue
		}
		tag, err := s.db.Exec(ctx, `INSERT INTO alerts (machine_id, kind, message) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
			k.machine, k.kind, msg)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			lines = append(lines, fmt.Sprintf(tr("[alert] %s: %s"), names[k.machine], msg))
		}
	}
	for k, msg := range active {
		if _, ok := want[k]; ok {
			continue
		}
		if _, err := s.db.Exec(ctx, `UPDATE alerts SET resolved_at = now() WHERE machine_id = $1 AND kind = $2 AND resolved_at IS NULL`,
			k.machine, k.kind); err != nil {
			return err
		}
		if name, ok := names[k.machine]; ok { // machine may have just been unapproved
			lines = append(lines, fmt.Sprintf(tr("[resolved] %s: %s"), name, msg))
		}
	}
	s.notify(lines)
	return nil
}

// slowAlerts returns firing alerts derived from disk/service/container/WireGuard data, keyed by kind.
// agentNow is the agent's clock at its last report, so WireGuard ages don't depend on clock sync.
func slowAlerts(a Alerts, slow proto.Slow, agentNow int64) map[string]string {
	out := map[string]string{}
	for _, d := range slow.Disks {
		if d.Total > 0 {
			if p := 100 * float64(d.Used) / float64(d.Total); p > a.DiskPercent {
				out["disk:"+d.Mount] = fmt.Sprintf(tr("Disk %s is %.0f%% full"), d.Mount, p)
			}
		}
		if d.Inodes > 0 {
			if p := 100 * float64(d.InodesUsed) / float64(d.Inodes); p > a.InodePercent {
				out["inode:"+d.Mount] = fmt.Sprintf(tr("Disk %s uses %.0f%% of its inodes"), d.Mount, p)
			}
		}
	}
	for _, u := range slow.FailedUnits {
		out["unit:"+u] = fmt.Sprintf(tr("Service %s failed"), u)
	}
	for _, c := range slow.Containers {
		bad := c.State == "restarting" || strings.Contains(c.Status, "(unhealthy)") ||
			(c.State == "exited" && !strings.HasPrefix(c.Status, "Exited (0)"))
		if bad {
			out["container:"+c.Name] = fmt.Sprintf(tr("Container %s is unhealthy: %s"), c.Name, c.Status)
		}
	}
	if a.WGHandshake > 0 && agentNow > 0 {
		for _, p := range slow.WireGuard {
			if p.LastHandshake > 0 && time.Duration(agentNow-p.LastHandshake)*time.Second > a.WGHandshake {
				short := p.PublicKey[:min(8, len(p.PublicKey))]
				out["wg:"+p.Iface+":"+short] = fmt.Sprintf(tr("WireGuard %s peer %s… has not completed a handshake for over %s"), p.Iface, short, a.WGHandshake)
			}
		}
	}
	return out
}

// event records a one-off notification (already resolved) and mails it.
func (s *Server) event(ctx context.Context, machine int64, name, kind, msg string) {
	if _, err := s.db.Exec(ctx, `INSERT INTO alerts (machine_id, kind, message, resolved_at) VALUES ($1, $2, $3, now())`,
		machine, kind, msg); err != nil {
		slog.Error("record event", "err", err)
	}
	s.notify([]string{fmt.Sprintf(tr("[notice] %s: %s"), name, msg)})
}

// notify mails all lines from one evaluation as a single message, in the background.
func (s *Server) notify(lines []string) {
	if len(lines) == 0 {
		return
	}
	sort.Strings(lines)
	subject := "[fleetd] " + lines[0]
	if len(lines) > 1 {
		subject = fmt.Sprintf(tr("[fleetd] %d alert changes: %s and more"), len(lines), lines[0])
	}
	body := strings.Join(lines, "\n") + tr("\n\nTime: ") + time.Now().Format("2006-01-02 15:04:05 MST") + "\n"
	go func() {
		if err := s.mailer.send(subject, body); err != nil {
			slog.Error("send alert mail", "err", err, "subject", subject)
		}
	}()
}
