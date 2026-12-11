package main

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"
)

// reportedAccessLogStatus pushes the settings report the way the sync worker
// does and returns the access_log_status kashi received.
func reportedAccessLogStatus(t *testing.T, rig *accessLogRig) (accessLogStatusReport, string) {
	t.Helper()
	if err := rig.app.pushSettings(rig.app.ctx, rig.app.photoClient()); err != nil {
		t.Fatalf("push settings: %v", err)
	}
	rig.kashi.mu.Lock()
	raw := string(rig.kashi.settings)
	rig.kashi.mu.Unlock()
	var body struct {
		Status *accessLogStatusReport `json:"access_log_status"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil || body.Status == nil {
		t.Fatalf("no access_log_status in the report (%v): %s", err, raw)
	}
	return *body.Status, raw
}

// The case the Centro till hit: nothing reaches kashi, and the reason was
// only on the till's screen. A wrong panel password now reaches kashi in the
// settings report, without the password.
func TestAccessLogStatusReachesKashiWithoutThePassword(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.add(1, "9", "A", 0, rig.now, false)
	if err := rig.app.UpdateAttendancePanelPassword("pw-WRONG-77"); err != nil {
		t.Fatal(err)
	}
	rig.pass()
	got, raw := reportedAccessLogStatus(t, rig)
	if !got.Enabled || !got.PanelPasswordSet || !strings.Contains(got.ReadError, "refused the panel password") || got.LastReadAt != "" {
		t.Fatalf("wrong password status = %+v", got)
	}
	if strings.Contains(raw, "pw-WRONG-77") || strings.Contains(raw, "secret") {
		t.Fatal("a panel password left the till")
	}

	// The right password: the error clears, the read time and entry show.
	if err := rig.app.UpdateAttendancePanelPassword("secret"); err != nil {
		t.Fatal(err)
	}
	rig.pass()
	got, raw = reportedAccessLogStatus(t, rig)
	if got.ReadError != "" || got.SendError != "" || got.LastEntryID != 1 || got.Waiting != 0 {
		t.Fatalf("good pass status = %+v", got)
	}
	if at, err := time.Parse(time.RFC3339, got.LastReadAt); err != nil || !at.Equal(rig.now) {
		t.Fatalf("last_read_at = %q, want %v", got.LastReadAt, rig.now)
	}
	if strings.Contains(raw, "secret") {
		t.Fatal("the panel password left the till")
	}
}

func TestAccessLogStatusNoPasswordAndUnreachableMachine(t *testing.T) {
	rig := newAccessLogRig(t)
	if err := rig.app.UpdateAttendancePanelPassword(""); err != nil {
		t.Fatal(err)
	}
	rig.pass()
	got, _ := reportedAccessLogStatus(t, rig)
	if got.PanelPasswordSet || got.ReadError != "" {
		t.Fatalf("no password status = %+v", got)
	}

	if err := rig.app.UpdateAttendancePanelPassword("secret"); err != nil {
		t.Fatal(err)
	}
	rig.panel.down = true
	rig.pass()
	got, _ = reportedAccessLogStatus(t, rig)
	if got.ReadError == "" {
		t.Fatalf("an unreachable machine reported no error: %+v", got)
	}
}

// Entries read but kashi refusing them: the send error and the waiting count
// say so, and clear once kashi takes them.
func TestAccessLogStatusSendErrorAndWaiting(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.add(1, "9", "A", 0, rig.now, false)
	rig.panel.add(2, "-", "Visitor", 1, rig.now.Add(time.Second), false)
	rig.kashi.offline = true
	_, _ = rig.app.syncAccessLog(rig.app.ctx)
	status := rig.app.accessLogStatusForReport(rig.app.ctx)
	if status == nil || status.Waiting != 2 || !strings.Contains(status.SendError, "send the access log to kashi") || status.ReadError != "" {
		t.Fatalf("offline kashi status = %+v", status)
	}
	rig.kashi.offline = false
	rig.pass()
	status = rig.app.accessLogStatusForReport(rig.app.ctx)
	if status.Waiting != 0 || status.SendError != "" {
		t.Fatalf("after kashi came back = %+v", status)
	}
}

// A network error quotes the URL; the panel session token never goes out.
func TestScrubAccessLogErrorHidesTheSession(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "http://192.168.0.110/web/accesslog/get?session=TOKEN123&web=1&page=1", Err: errFake("connection refused")}
	text := scrubAccessLogError("the attendance machine is unreachable: " + err.Error())
	if strings.Contains(text, "TOKEN123") || !strings.Contains(text, "session=hidden&web=1") || !strings.Contains(text, "connection refused") {
		t.Fatalf("scrubbed = %q", text)
	}
	for _, in := range []string{"", "plain error", "session=", `"session=abc"`, "a session=x b session=y"} {
		if out := scrubAccessLogError(in); strings.Contains(out, "abc") || strings.Contains(out, "=x ") || strings.HasSuffix(out, "=y") {
			t.Fatalf("%q -> %q", in, out)
		}
	}
}

type errFake string

func (e errFake) Error() string { return string(e) }
