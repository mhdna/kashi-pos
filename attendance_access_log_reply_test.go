package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The reply the Centro machine gave on 2026-12-10 (cut to two entries). The
// till looked for "item" and so read nothing at all: kashi's Access log stayed
// empty while the till reported a good read.
const centroAccessLogReply = `{ "retcode": 0, "action": "get", "message": "OK", "data": { "accesslogList": [ { "id": 16822, "userID": "9", "name": "Mahdi A.", "code": "-", "relay": "A", "type": 4, "date": "2026-12-10", "time": "18:00:38", "status": 0, "picture": "2026-12-10_18-0-38.jpg" }, { "id": 16821, "userID": "-", "name": "Visitor", "code": "-", "relay": "", "type": 4, "date": "2026-12-10", "time": "17:16:56", "status": 1, "picture": "2026-12-10_17-16-56.jpg" } ], "search": "", "logstatus": 3, "starttime": "2026-12-08", "endtime": "2026-12-10", "sum": 45, "pageNum": 15 } }`

func TestAccessLogReadsCentroMachineReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json;charset=utf8")
		_, _ = w.Write([]byte(centroAccessLogReply))
	}))
	defer srv.Close()
	panel := newAkuvoxPanel(strings.TrimPrefix(srv.URL, "http://"))
	panel.token = "tok"
	page, err := panel.listAccessLog(context.Background(), "2026-12-08", "2026-12-10", 1)
	if err != nil {
		t.Fatal(err)
	}
	if page.Sum != 45 || len(page.Entries) != 2 {
		t.Fatalf("sum %d, %d entries; want 45 and 2", page.Sum, len(page.Entries))
	}
	staff, visitor := page.Entries[0], page.Entries[1]
	if staff.ID != 16822 || staff.UserID != "9" || staff.Name != "Mahdi A." || staff.Type != 4 || staff.Status != 0 ||
		staff.Date != "2026-12-10" || staff.Time != "18:00:38" || staff.Picture != "2026-12-10_18-0-38.jpg" || staff.Relay != "A" {
		t.Fatalf("staff = %+v", staff)
	}
	if visitor.ID != 16821 || visitor.Name != "Visitor" || visitor.Status != 1 || visitor.Relay != "" {
		t.Fatalf("visitor = %+v", visitor)
	}
}

// Older firmware names the list "item"; that still reads end to end.
func TestAccessLogOlderFirmwareListKey(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.oldListKey = true
	rig.panel.add(500, "9", "Mahdi A.", 0, rig.now.Add(-time.Hour), true)
	result := rig.pass()
	if result.Read != 1 || result.Sent != 1 || rig.kashi.entries[500].Name != "Mahdi A." {
		t.Fatalf("result = %+v", result)
	}
}
