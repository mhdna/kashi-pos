package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeAkuvoxPanel answers like the Centro E16C's web panel did in the probe:
// login in two steps (set -> encrypt, login -> token), three wrong passwords
// lock the login (retcode -3), the access log in pages of 15, newest first,
// with data.sum the total, and snapshots under /Image/DoorPicture/.
type fakeAkuvoxPanel struct {
	mu            sync.Mutex
	password      string
	wrong         int
	logins        int
	logouts       int
	entries       []akuvoxAccessEntry // any order; served newest first
	pictures      map[string][]byte
	pictureNeeds  bool // pictures only with ?session=
	pictureHTML   bool // a missing picture answers 200 with an HTML page
	oldListKey    bool // older firmware names the list "item", not "accesslogList"
	down          bool
	failPage      int // the list fails once this many pages were served (0: never)
	lastStart     string
	starts        []string // every list's starttime, in order
	pagesServed   int
	pictureAsks   map[string]int
	seenSessions  map[string]bool
	tokenSequence int
}

func newFakeAkuvoxPanel(password string) *fakeAkuvoxPanel {
	return &fakeAkuvoxPanel{password: password, pictures: map[string][]byte{}, pictureAsks: map[string]int{}, seenSessions: map[string]bool{}}
}

// fakeJPEG is enough bytes for http.DetectContentType to say image/jpeg.
func fakeJPEG(tag string) []byte {
	return append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0}, []byte(tag)...)
}

func (f *fakeAkuvoxPanel) add(id int64, userID, name string, status int, at time.Time, withPicture bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e := akuvoxAccessEntry{ID: id, UserID: userID, Name: name, Code: "-", Relay: "A", Type: 4,
		Date: at.Format("2006-01-02"), Time: at.Format("15:04:05"), Status: status}
	if userID == "-" {
		e.Relay = ""
	}
	if withPicture {
		e.Picture = fmt.Sprintf("%s_%d.jpg", at.Format("2006-01-02_15-4-5"), id)
		f.pictures[e.Picture] = fakeJPEG(e.Picture)
	}
	f.entries = append(f.entries, e)
}

func (f *fakeAkuvoxPanel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	reply := func(code int, data any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"retcode": code, "message": "", "data": data})
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/web":
		var body struct {
			Target, Action, Session string
			Data                    map[string]string
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body.Action {
		case "set":
			reply(0, map[string]string{"encrypt": "enc:" + body.Data["password"]})
		case "login":
			if f.wrong >= 3 {
				reply(-3, map[string]string{})
				return
			}
			if body.Data["userName"] != "admin" || body.Data["password"] != "enc:"+akuvoxPanelPasswordPrefix+f.password {
				f.wrong++
				reply(-1, map[string]string{})
				return
			}
			f.logins++
			f.tokenSequence++
			token := "tok" + strconv.Itoa(f.tokenSequence)
			f.seenSessions[token] = true
			reply(0, map[string]string{"token": token})
		case "logout":
			f.logouts++
			delete(f.seenSessions, body.Session)
			reply(0, map[string]string{})
		}
	case r.Method == http.MethodGet && r.URL.Path == "/web/accesslog/get":
		q := r.URL.Query()
		if !f.seenSessions[q.Get("session")] || q.Get("web") != "1" {
			reply(-1, nil)
			return
		}
		if f.failPage > 0 && f.pagesServed >= f.failPage {
			f.failPage = 0
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		f.lastStart = q.Get("starttime")
		f.starts = append(f.starts, q.Get("starttime"))
		f.pagesServed++
		var in []akuvoxAccessEntry
		for _, e := range f.entries {
			if e.Date >= q.Get("starttime") && e.Date <= q.Get("endtime") {
				in = append(in, e)
			}
		}
		sort.Slice(in, func(i, j int) bool { return in[i].ID > in[j].ID })
		page, _ := strconv.Atoi(q.Get("page"))
		from := (page - 1) * 15
		items := []map[string]any{}
		for i := from; i < from+15 && i < len(in); i++ {
			e := in[i]
			// The machine sends ids as numbers, user ids as strings.
			items = append(items, map[string]any{"id": e.ID, "userID": e.UserID, "name": e.Name, "code": e.Code,
				"relay": e.Relay, "type": e.Type, "date": e.Date, "time": e.Time, "status": e.Status, "picture": e.Picture})
		}
		key := "accesslogList"
		if f.oldListKey {
			key = "item"
		}
		reply(0, map[string]any{"sum": len(in), key: items})
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/Image/DoorPicture/"):
		name := strings.TrimPrefix(r.URL.Path, "/Image/DoorPicture/")
		f.pictureAsks[name]++
		data, ok := f.pictures[name]
		if f.pictureNeeds && !f.seenSessions[r.URL.Query().Get("session")] {
			ok = false
		}
		if !ok {
			if f.pictureHTML {
				_, _ = w.Write([]byte("<!DOCTYPE html><html><body>Not here</body></html>"))
				return
			}
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(data)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// fakeAccessLogKashi stores what the till sends, keyed like kashi's unique
// (branch, device_entry_id).
type fakeAccessLogKashi struct {
	mu        sync.Mutex
	entries   map[int64]accessLogEntryPayload
	order     []int64
	pictures  map[int64][]byte
	offline   bool
	refuse    map[int64]bool // pictures kashi answers 400 for
	old       bool           // an older kashi: 404 on everything
	postCalls int
	settings  []byte // the last settings report
}

func newFakeAccessLogKashi() *fakeAccessLogKashi {
	return &fakeAccessLogKashi{entries: map[int64]accessLogEntryPayload{}, pictures: map[int64][]byte{}, refuse: map[int64]bool{}}
}

func (k *fakeAccessLogKashi) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if r.Header.Get("X-Branch-Key") != "key" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if k.offline {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if k.old {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	switch {
	case r.Method == http.MethodPut && r.URL.Path == "/branch/settings":
		k.settings, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"branch_code":"CT"}`))
	case r.Method == http.MethodPost && r.URL.Path == "/branch/access_log":
		k.postCalls++
		var body struct {
			Entries []accessLogEntryPayload `json:"entries"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for _, e := range body.Entries {
			if _, ok := k.entries[e.DeviceEntryID]; ok {
				continue
			}
			k.entries[e.DeviceEntryID] = e
			k.order = append(k.order, e.DeviceEntryID)
		}
		_, _ = w.Write([]byte(`{}`))
	case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/branch/access_log/"):
		id, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/branch/access_log/"), "/picture"), 10, 64)
		if _, ok := k.entries[id]; !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if k.refuse[id] {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"not a picture"}`))
			return
		}
		file, _, err := r.FormFile("picture")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		data, _ := io.ReadAll(file)
		k.pictures[id] = data
		_, _ = w.Write([]byte(`{}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

type accessLogRig struct {
	t     *testing.T
	app   *App
	panel *fakeAkuvoxPanel
	kashi *fakeAccessLogKashi
	now   time.Time
}

func newAccessLogRig(t *testing.T) *accessLogRig {
	t.Helper()
	rig := &accessLogRig{t: t, panel: newFakeAkuvoxPanel("secret"), kashi: newFakeAccessLogKashi(),
		now: time.Date(2026, 12, 10, 18, 0, 0, 0, time.Local)}
	central := httptest.NewServer(rig.kashi)
	t.Cleanup(central.Close)
	app, _ := setUpTestAttendanceApp(t, central.URL)
	if _, err := app.conn.Exec(`UPDATE settings SET branch_code = 'CT', api_key = 'key'`); err != nil {
		t.Fatal(err)
	}
	machine := httptest.NewServer(rig.panel)
	t.Cleanup(machine.Close)
	if err := app.UpdateAttendanceConfig(strings.TrimPrefix(machine.URL, "http://"), "", "", true); err != nil {
		t.Fatal(err)
	}
	if err := app.UpdateAttendancePanelPassword("secret"); err != nil {
		t.Fatal(err)
	}
	app.attendanceStaffClock = func() time.Time { return rig.now }
	rig.app = app
	return rig
}

func (r *accessLogRig) pass() accessLogResult {
	r.t.Helper()
	result, err := r.app.syncAccessLog(r.app.ctx)
	if err != nil {
		r.t.Fatalf("pass: %v", err)
	}
	return result
}

func (r *accessLogRig) outboxCount() int {
	var n int
	if err := r.app.conn.QueryRow(`SELECT COUNT(*) FROM attendance_access_log_outbox`).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

// The entry shapes from the probe: a staff face punch and a refused visitor.
func TestAccessLogReadsStaffAndVisitorsWithPictures(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.add(16822, "9", "Mahdi A.", 0, rig.now.Add(-time.Hour), true)
	rig.panel.add(16823, "-", "Visitor", 1, rig.now.Add(-30*time.Minute), true)

	result := rig.pass()
	if result.Read != 2 || result.PicturesFetched != 2 || result.Sent != 2 || result.PicturesSent != 2 {
		t.Fatalf("result = %+v", result)
	}
	staff := rig.kashi.entries[16822]
	if staff.DeviceUserID != "9" || staff.Name != "Mahdi A." || staff.Method != 4 || staff.Door != "A" || staff.Status != 0 || !staff.HasPicture {
		t.Fatalf("staff entry = %+v", staff)
	}
	if staff.Day != "2026-12-10" {
		t.Fatalf("day = %q", staff.Day)
	}
	at, err := time.Parse(time.RFC3339, staff.HappenedAt)
	if err != nil || !at.Equal(rig.now.Add(-time.Hour).Truncate(time.Second)) {
		t.Fatalf("happened_at = %q (%v)", staff.HappenedAt, err)
	}
	visitor := rig.kashi.entries[16823]
	if visitor.DeviceUserID != "" || visitor.Name != "Visitor" || visitor.Status != 1 || visitor.Door != "" {
		t.Fatalf("visitor entry = %+v", visitor)
	}
	if string(rig.kashi.pictures[16823]) != string(rig.panel.pictures[rig.panel.entries[1].Picture]) {
		t.Fatal("visitor picture not sent as read")
	}
	if rig.panel.logins != 1 || rig.panel.logouts != 1 {
		t.Fatalf("logins %d logouts %d, want one each", rig.panel.logins, rig.panel.logouts)
	}
	// The blob is dropped once kashi has it.
	var withBlob int
	_ = rig.app.conn.QueryRow(`SELECT COUNT(*) FROM attendance_access_log_outbox WHERE picture IS NOT NULL`).Scan(&withBlob)
	if withBlob != 0 {
		t.Fatalf("%d pictures still kept after sending", withBlob)
	}

	// A second pass reads only what is new.
	again := rig.pass()
	if again.Read != 0 || again.Sent != 0 || rig.kashi.postCalls != 1 {
		t.Fatalf("second pass = %+v, posts %d", again, rig.kashi.postCalls)
	}
	rig.panel.add(16824, "9", "Mahdi A.", 0, rig.now.Add(-time.Minute), false)
	third := rig.pass()
	if third.Read != 1 || third.Sent != 1 || rig.kashi.entries[16824].HasPicture {
		t.Fatalf("third pass = %+v, entry %+v", third, rig.kashi.entries[16824])
	}
}

// The new entries are read from two days back, then the older history on
// the same pass, so kashi gets the whole log.
func TestAccessLogFirstReadGoesBackTwoDaysThenTheHistory(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.add(1, "9", "Old", 0, rig.now.AddDate(0, 0, -20), false)
	rig.panel.add(2, "9", "Yesterday", 0, rig.now.AddDate(0, 0, -1), false)
	rig.panel.add(3, "9", "Today", 0, rig.now, false)
	result := rig.pass()
	if rig.panel.starts[0] != "2026-12-09" {
		t.Fatalf("first read started at %s", rig.panel.starts[0])
	}
	if result.Read != 2 || result.HistoryRead != 1 {
		t.Fatalf("result %+v, want 2 new and 1 from the history", result)
	}
	if len(rig.kashi.entries) != 3 || rig.kashi.entries[1].Name != "Old" {
		t.Fatalf("sent %v, want all three", rig.kashi.order)
	}
	// Later reads start on the day of the last entry read, and the history
	// is not read again.
	rig.now = rig.now.AddDate(0, 0, 3)
	rig.panel.add(4, "9", "Later", 0, rig.now, false)
	rig.panel.starts = nil
	rig.pass()
	if len(rig.panel.starts) != 1 || rig.panel.starts[0] != "2026-12-10" || len(rig.kashi.entries) != 4 {
		t.Fatalf("starts %v, sent %v", rig.panel.starts, rig.kashi.order)
	}
}

func TestAccessLogPagesUntilTheLastEntryRead(t *testing.T) {
	rig := newAccessLogRig(t)
	for i := int64(1); i <= 20; i++ {
		rig.panel.add(i, "9", "A", 0, rig.now.Add(time.Duration(i)*time.Second-time.Hour), false)
	}
	rig.pass()
	if len(rig.kashi.entries) != 20 {
		t.Fatalf("sent %d, want 20", len(rig.kashi.entries))
	}
	for i := int64(21); i <= 64; i++ {
		rig.panel.add(i, "9", "A", 0, rig.now.Add(time.Duration(i)*time.Second-time.Hour), false)
	}
	rig.panel.pagesServed = 0
	result := rig.pass()
	if result.Read != 44 {
		t.Fatalf("read %d, want 44", result.Read)
	}
	// 44 new entries: pages 1-3 (45 rows) reach entry 20 and stop there.
	if rig.panel.pagesServed != 3 {
		t.Fatalf("read %d pages, want 3", rig.panel.pagesServed)
	}
	assertSentInOrderOnce(t, rig, 64)
}

func TestAccessLogWipedMachineIsReadAgain(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.add(500, "9", "A", 0, rig.now.Add(-time.Hour), false)
	rig.pass()
	rig.panel.mu.Lock()
	rig.panel.entries = nil
	rig.panel.mu.Unlock()
	rig.panel.add(1, "9", "After reset", 0, rig.now, false)
	if result := rig.pass(); result.Read != 1 {
		t.Fatalf("read %d after a reset, want 1", result.Read)
	}
	if rig.kashi.entries[1].Name != "After reset" {
		t.Fatalf("entries %v", rig.kashi.order)
	}
}

// A wrong password is tried once, then not again for 15 minutes (three
// tries would lock the panel); a new password is tried at once.
func TestAccessLogWrongPasswordDoesNotBurnTheLockout(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.add(1, "9", "A", 0, rig.now, false)
	if err := rig.app.UpdateAttendancePanelPassword("wrong"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		rig.pass()
		rig.now = rig.now.Add(2 * time.Minute)
	}
	if rig.panel.wrong != 1 {
		t.Fatalf("wrong logins = %d, want 1", rig.panel.wrong)
	}
	status, err := rig.app.GetAttendanceAccessLogStatus()
	if err != nil || status["error"] == "" || status["panelPasswordSet"] != true {
		t.Fatalf("status = %v (%v)", status, err)
	}
	rig.now = rig.now.Add(accessLogLoginRetryAfter)
	rig.pass()
	if rig.panel.wrong != 2 {
		t.Fatalf("wrong logins after the pause = %d, want 2", rig.panel.wrong)
	}
	if err := rig.app.UpdateAttendancePanelPassword("secret"); err != nil {
		t.Fatal(err)
	}
	rig.pass()
	if len(rig.kashi.entries) != 1 {
		t.Fatal("the right password did not read the log at once")
	}
	if status, _ := rig.app.GetAttendanceAccessLogStatus(); status["error"] != "" {
		t.Fatalf("error kept after success: %v", status["error"])
	}
}

func TestAccessLogLockedPanelWaits(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.wrong = 3 // someone mistyped on the machine's own page
	rig.pass()
	rig.pass()
	if rig.panel.logins != 0 || rig.panel.wrong != 3 {
		t.Fatalf("logins %d wrong %d", rig.panel.logins, rig.panel.wrong)
	}
}

func TestAkuvoxPanelLoginErrors(t *testing.T) {
	panel := newFakeAkuvoxPanel("secret")
	server := httptest.NewServer(panel)
	defer server.Close()
	ip := strings.TrimPrefix(server.URL, "http://")
	ctx := t.Context()
	if err := newAkuvoxPanel(ip).login(ctx, "nope"); err != errAkuvoxPanelLoginRefused {
		t.Fatalf("wrong password: %v", err)
	}
	panel.wrong = 3
	if err := newAkuvoxPanel(ip).login(ctx, "secret"); err != errAkuvoxPanelLocked {
		t.Fatalf("locked: %v", err)
	}
	panel.wrong = 0
	p := newAkuvoxPanel(ip)
	if err := p.login(ctx, "secret"); err != nil || p.token == "" {
		t.Fatalf("login: %v", err)
	}
	p.logout(ctx)
	if p.token != "" || panel.logouts != 1 {
		t.Fatal("logout did not end the session")
	}
	panel.down = true
	if err := newAkuvoxPanel(ip).login(ctx, "secret"); err == nil {
		t.Fatal("a machine answering 502 logged in")
	}
}

// The picture URL is unproven on the real machine: without the session
// first, then with it. A 404 or an HTML page both mean no picture.
func TestAccessLogPicturePaths(t *testing.T) {
	for _, tc := range []struct {
		name         string
		needsSession bool
		html         bool
	}{{"plain", false, false}, {"needs session", true, false}, {"html for missing", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newAccessLogRig(t)
			rig.panel.pictureNeeds = tc.needsSession
			rig.panel.pictureHTML = tc.html
			rig.panel.add(7, "9", "A", 0, rig.now, true)
			name := rig.panel.entries[0].Picture
			if result := rig.pass(); result.PicturesSent != 1 {
				t.Fatalf("result %+v", result)
			}
			want := 1
			if tc.needsSession {
				want = 2
			}
			if rig.panel.pictureAsks[name] != want {
				t.Fatalf("asked %d times, want %d", rig.panel.pictureAsks[name], want)
			}
		})
	}
	for _, bad := range []string{"../etc/passwd", "a/b.jpg", "", "x?y"} {
		if _, err := (&akuvoxPanel{base: "http://127.0.0.1:1", http: http.DefaultClient}).fetchAccessPicture(t.Context(), bad); err != errAccessPictureMissing {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

// A picture the machine doesn't have yet is asked for on a few passes, then
// given up on; the entry itself reaches kashi at once.
func TestAccessLogMissingPictureGivesUp(t *testing.T) {
	for _, html := range []bool{false, true} {
		rig := newAccessLogRig(t)
		rig.panel.pictureHTML = html
		rig.panel.add(7, "9", "A", 0, rig.now, true)
		name := rig.panel.entries[0].Picture
		delete(rig.panel.pictures, name)
		for i := 0; i < accessLogPictureMissingTries+2; i++ {
			rig.pass()
		}
		if got := rig.panel.pictureAsks[name]; got != 2*accessLogPictureMissingTries {
			t.Fatalf("html=%v: asked %d times, want %d", html, got, 2*accessLogPictureMissingTries)
		}
		if len(rig.kashi.entries) != 1 || len(rig.kashi.pictures) != 0 {
			t.Fatal("the entry should be in kashi without a picture")
		}
		var state string
		_ = rig.app.conn.QueryRow(`SELECT picture_state FROM attendance_access_log_outbox`).Scan(&state)
		if state != "missing" {
			t.Fatalf("state %q", state)
		}
	}
}

func TestAccessLogPictureArrivesOnALaterPass(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.add(7, "9", "A", 0, rig.now, true)
	name := rig.panel.entries[0].Picture
	data := rig.panel.pictures[name]
	delete(rig.panel.pictures, name)
	rig.pass()
	rig.panel.pictures[name] = data
	rig.pass()
	if string(rig.kashi.pictures[7]) != string(data) {
		t.Fatal("the picture written late was not sent")
	}
}

func TestAccessLogOfflineThenOnline(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.kashi.offline = true
	rig.panel.add(1, "9", "A", 0, rig.now, true)
	if _, err := rig.app.syncAccessLog(rig.app.ctx); err == nil {
		t.Fatal("an offline kashi should report an error")
	}
	rig.panel.add(2, "-", "Visitor", 1, rig.now.Add(time.Second), true)
	_, _ = rig.app.syncAccessLog(rig.app.ctx)
	if rig.outboxCount() != 2 {
		t.Fatalf("outbox %d, want 2 kept", rig.outboxCount())
	}
	// The machine goes away too; what was read still goes out.
	rig.panel.down = true
	rig.kashi.offline = false
	rig.pass()
	if len(rig.kashi.entries) != 2 || len(rig.kashi.pictures) != 2 {
		t.Fatalf("after coming back: %d entries %d pictures", len(rig.kashi.entries), len(rig.kashi.pictures))
	}
}

func TestAccessLogOlderKashiKeepsEverything(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.kashi.old = true
	rig.panel.add(1, "9", "A", 0, rig.now, true)
	_, _ = rig.app.syncAccessLog(rig.app.ctx)
	rig.now = rig.now.Add(10 * 24 * time.Hour)
	_, _ = rig.app.syncAccessLog(rig.app.ctx)
	if rig.outboxCount() != 1 {
		t.Fatal("an entry kashi never took was dropped")
	}
	rig.kashi.old = false
	rig.pass()
	if len(rig.kashi.entries) != 1 || len(rig.kashi.pictures) != 1 {
		t.Fatal("not sent once kashi was updated")
	}
}

func TestAccessLogRefusedPictureIsDroppedNotRetried(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.kashi.refuse[1] = true
	rig.panel.add(1, "9", "A", 0, rig.now, true)
	rig.panel.add(2, "9", "A", 0, rig.now.Add(time.Second), true)
	result := rig.pass()
	if result.PicturesSent != 1 || rig.kashi.pictures[2] == nil {
		t.Fatalf("result %+v", result)
	}
	if again := rig.pass(); again.PicturesSent != 0 {
		t.Fatal("a refused picture was sent again")
	}
}

func TestAccessLogPrunesSentRows(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.add(1, "9", "A", 0, rig.now, true)
	rig.panel.add(2, "9", "A", 0, rig.now.Add(time.Second), false)
	rig.pass()
	if rig.outboxCount() != 2 {
		t.Fatal("sent rows dropped too early")
	}
	rig.now = rig.now.Add(accessLogKeepSent + time.Hour)
	rig.pass()
	if rig.outboxCount() != 0 {
		t.Fatalf("%d sent rows kept past %s", rig.outboxCount(), accessLogKeepSent)
	}
}

func TestAccessLogOffWithoutPanelPasswordOrWhenDisabled(t *testing.T) {
	rig := newAccessLogRig(t)
	rig.panel.add(1, "9", "A", 0, rig.now, false)
	if err := rig.app.UpdateAttendancePanelPassword(""); err != nil {
		t.Fatal(err)
	}
	rig.pass()
	ip, user, _, _, _, _ := rig.app.attendanceConfig()
	if err := rig.app.UpdateAttendancePanelPassword("secret"); err != nil {
		t.Fatal(err)
	}
	if err := rig.app.UpdateAttendanceConfig(ip, user, "", false); err != nil {
		t.Fatal(err)
	}
	rig.pass()
	if rig.panel.logins+rig.panel.wrong != 0 || len(rig.kashi.entries) != 0 {
		t.Fatal("the panel was used with the log turned off")
	}
	// Saving the device settings keeps the panel password.
	var pw string
	_ = rig.app.conn.QueryRow(`SELECT akuvox_panel_password FROM attendance_config`).Scan(&pw)
	if pw != "secret" {
		t.Fatalf("panel password %q", pw)
	}
}

// The panel password never leaves the till: not in the settings kashi
// mirrors, nor in anything sent with the log.
func TestAccessLogPanelPasswordStaysOnTheTill(t *testing.T) {
	rig := newAccessLogRig(t)
	if err := rig.app.UpdateAttendancePanelPassword("pw-SECRET-123"); err != nil {
		t.Fatal(err)
	}
	cfg, err := rig.app.GetAttendanceConfig()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(cfg)
	status, _ := rig.app.GetAttendanceAccessLogStatus()
	rawStatus, _ := json.Marshal(status)
	if strings.Contains(string(raw)+string(rawStatus), "pw-SECRET-123") {
		t.Fatal("the panel password is shown back")
	}
}

// Hundreds of random passes: entries arrive between passes, kashi and the
// machine come and go, pictures appear late. Every entry must reach kashi
// exactly once, in id order, with its picture when the machine has one.
func TestAccessLogRandomizedEveryEntryOnceInOrder(t *testing.T) {
	for seed := int64(1); seed <= 25; seed++ {
		rng := rand.New(rand.NewSource(seed))
		rig := newAccessLogRig(t)
		var id int64 = 1000
		late := map[string][]byte{}
		for step := 0; step < 30; step++ {
			for n := rng.Intn(40); n > 0; n-- {
				id++
				rig.now = rig.now.Add(time.Duration(1+rng.Intn(600)) * time.Second)
				user, name, status := "9", "Staff", 0
				if rng.Intn(3) == 0 {
					user, name, status = "-", "Visitor", 1
				}
				rig.panel.add(id, user, name, status, rig.now, rng.Intn(5) != 0)
				if e := rig.panel.entries[len(rig.panel.entries)-1]; e.Picture != "" && rng.Intn(4) == 0 {
					late[e.Picture] = rig.panel.pictures[e.Picture]
					delete(rig.panel.pictures, e.Picture)
				}
			}
			rig.kashi.mu.Lock()
			rig.kashi.offline = rng.Intn(4) == 0
			rig.kashi.mu.Unlock()
			rig.panel.mu.Lock()
			rig.panel.down = rng.Intn(5) == 0
			if rng.Intn(2) == 0 {
				for k, v := range late {
					rig.panel.pictures[k] = v
					delete(late, k)
				}
			}
			rig.panel.mu.Unlock()
			_, _ = rig.app.syncAccessLog(rig.app.ctx)
			rig.now = rig.now.Add(time.Duration(rng.Intn(3)) * time.Hour)
		}
		rig.kashi.offline, rig.panel.down = false, false
		for k, v := range late {
			rig.panel.pictures[k] = v
		}
		rig.pass()
		assertSentInOrderOnce(t, rig, int(id-1000))
		for _, e := range rig.panel.entries {
			if e.Picture == "" {
				continue
			}
			got, ok := rig.kashi.pictures[e.ID]
			state := "pruned" // dropped after it was sent or given up on
			_ = rig.app.conn.QueryRow(`SELECT picture_state FROM attendance_access_log_outbox WHERE device_entry_id = ?`, e.ID).Scan(&state)
			if !ok && state != "missing" && state != "pruned" {
				t.Fatalf("seed %d: entry %d picture not sent (state %q)", seed, e.ID, state)
			}
			if ok && string(got) != string(fakeJPEG(e.Picture)) {
				t.Fatalf("seed %d: entry %d got another picture", seed, e.ID)
			}
		}
	}
}

func assertSentInOrderOnce(t *testing.T, rig *accessLogRig, want int) {
	t.Helper()
	if len(rig.kashi.order) != want {
		t.Fatalf("kashi has %d entries, want %d", len(rig.kashi.order), want)
	}
	for i := 1; i < len(rig.kashi.order); i++ {
		if rig.kashi.order[i] <= rig.kashi.order[i-1] {
			t.Fatalf("entry %d arrived after %d", rig.kashi.order[i], rig.kashi.order[i-1])
		}
	}
}

// The till reads the machine every accessLogInterval. A wrong password must
// still not be tried again on each of those passes: in a whole retry window
// of passes one interval apart it is tried once, never the three tries
// that lock the panel; and passes with nothing new send nothing.
func TestAccessLogEveryIntervalNeverLocksThePanel(t *testing.T) {
	if accessLogInterval > 2*time.Minute {
		t.Fatalf("accessLogInterval = %v: visitors would wait too long to show in kashi", accessLogInterval)
	}
	if accessLogInterval >= accessLogLoginRetryAfter {
		t.Fatal("the retry pause must span several passes")
	}
	rig := newAccessLogRig(t)
	rig.panel.add(1, "9", "A", 0, rig.now, false)
	if err := rig.app.UpdateAttendancePanelPassword("wrong"); err != nil {
		t.Fatal(err)
	}
	passes := int(accessLogLoginRetryAfter/accessLogInterval) - 1
	for i := 0; i < passes; i++ {
		rig.pass()
		rig.now = rig.now.Add(accessLogInterval)
	}
	if rig.panel.wrong != 1 {
		t.Fatalf("wrong logins over %d passes = %d, want 1", passes, rig.panel.wrong)
	}

	if err := rig.app.UpdateAttendancePanelPassword("secret"); err != nil {
		t.Fatal(err)
	}
	rig.pass()
	if len(rig.kashi.entries) != 1 {
		t.Fatalf("sent %d entries, want 1", len(rig.kashi.entries))
	}
	for i := 0; i < 10; i++ {
		rig.now = rig.now.Add(accessLogInterval)
		if result := rig.pass(); result.Read != 0 || result.Sent != 0 {
			t.Fatalf("an idle pass read %d and sent %d", result.Read, result.Sent)
		}
	}
	rig.panel.add(2, "-", "Visitor", 1, rig.now, false)
	rig.now = rig.now.Add(accessLogInterval)
	if result := rig.pass(); result.Read != 1 {
		t.Fatalf("the next pass read %d, want the new visitor", result.Read)
	}
}
