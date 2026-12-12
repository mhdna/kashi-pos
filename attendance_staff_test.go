package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	db "kashi-pos/db/sqlc"
)

// fakeAkuvoxMachine answers like the E16C at Centro did in the probes: GET
// /api/user/get lists everyone, add answers retcode 1, set answers 0, and a
// face it can't use is -2 "Only face failed". It downloads FaceUrl itself.
type fakeAkuvoxMachine struct {
	mu        sync.Mutex
	users     []akuvoxUser
	faces     map[string][]byte // by row ID
	nextID    int
	writes    int
	refuseAll bool // every face fails, like a photo without a face
	lastFace  string
	// The web panel (faces as the machine's own Edit page uploads them).
	panelPassword string
	panelTokens   map[string]bool
	panelEdits    []url.Values
	panelNoFace   bool // the machine answers ok but keeps no face
	faceIDs       map[string]int // by row ID
	nextFaceID    int
}

func newFakeAkuvoxMachine(existing ...akuvoxUser) *fakeAkuvoxMachine {
	f := &fakeAkuvoxMachine{faces: map[string][]byte{}, nextID: 10}
	for _, u := range existing {
		f.nextID++
		u.ID = strconv.Itoa(f.nextID)
		f.users = append(f.users, u)
	}
	return f
}

func (f *fakeAkuvoxMachine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/web" || strings.HasPrefix(r.URL.Path, "/web/") {
		f.servePanel(w, r)
		return
	}
	reply := func(code int, msg string, items []akuvoxUser) {
		out := map[string]any{"retcode": code, "message": msg}
		if items != nil {
			out["data"] = map[string]any{"num": len(items), "item": items}
		}
		_ = json.NewEncoder(w).Encode(out)
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/user/get" {
		f.mu.Lock()
		items := append([]akuvoxUser{}, f.users...)
		f.mu.Unlock()
		reply(0, "OK", items)
		return
	}
	var body struct {
		Data struct {
			Item []map[string]string `json:"item"`
		} `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Data.Item) != 1 {
		reply(-1, "bad request", nil)
		return
	}
	item := body.Data.Item[0]
	switch r.URL.Path {
	case "/api/user/add":
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, u := range f.users {
			if u.UserID == item["UserID"] {
				reply(-1, "user exist", nil)
				return
			}
		}
		f.nextID++
		f.writes++
		f.users = append(f.users, akuvoxUser{ID: strconv.Itoa(f.nextID), UserID: item["UserID"], Name: item["Name"]})
		reply(1, "OK", nil)
	case "/api/user/set":
		var face []byte
		faceOK := true
		if url := item["FaceUrl"]; url != "" {
			resp, err := http.Get(url)
			if err == nil {
				face, _ = io.ReadAll(resp.Body)
				resp.Body.Close()
				faceOK = resp.StatusCode == http.StatusOK && len(face) > 0
			} else {
				faceOK = false
			}
			f.mu.Lock()
			f.lastFace = url
			if f.refuseAll {
				faceOK = false
			}
			f.mu.Unlock()
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		for i := range f.users {
			if f.users[i].ID != item["ID"] {
				continue
			}
			f.writes++
			f.users[i].UserID, f.users[i].Name = item["UserID"], item["Name"]
			if item["FaceUrl"] != "" {
				if !faceOK {
					reply(-2, "Only face failed", nil)
					return
				}
				f.faces[item["ID"]] = face
			}
			reply(0, "OK", nil)
			return
		}
		reply(-1, "no such user", nil)
	default:
		reply(-1, "No hanlders for this request", nil)
	}
}

func (f *fakeAkuvoxMachine) byUserID(id string) (akuvoxUser, []byte, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	var found akuvoxUser
	for _, u := range f.users {
		if u.UserID == id {
			n++
			found = u
		}
	}
	return found, f.faces[found.ID], n
}

func (f *fakeAkuvoxMachine) writeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.writes
}

type staffRig struct {
	t       *testing.T
	app     *App
	store   *db.Store
	device  *fakeAkuvoxMachine
	photos  map[int64][]byte
	photoMu sync.Mutex
	now     time.Time
}

func newStaffRig(t *testing.T, device *fakeAkuvoxMachine) *staffRig {
	t.Helper()
	rig := &staffRig{t: t, device: device, photos: map[int64][]byte{}, now: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
	central := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Branch-Key") != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		id, err := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/branch/salesperson_photos/"), 10, 64)
		rig.photoMu.Lock()
		data, ok := rig.photos[id]
		rig.photoMu.Unlock()
		if err != nil || !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(data)
	}))
	t.Cleanup(central.Close)
	app, store := setUpTestAttendanceApp(t, central.URL)
	if _, err := app.conn.Exec(`UPDATE settings SET branch_code = 'CT', api_key = 'key'`); err != nil {
		t.Fatal(err)
	}
	machine := httptest.NewServer(device)
	t.Cleanup(machine.Close)
	if err := app.UpdateAttendanceConfig(strings.TrimPrefix(machine.URL, "http://"), "", "", true); err != nil {
		t.Fatal(err)
	}
	listener := http.NewServeMux()
	listener.HandleFunc("/attendance/face/", app.handleAttendanceFace)
	faces := httptest.NewServer(listener)
	t.Cleanup(faces.Close)
	app.attendanceFaceBaseOverride = faces.URL
	app.attendanceStaffClock = func() time.Time { return rig.now }
	rig.app, rig.store = app, store
	return rig
}

// person adds a kashi-synced salesperson (remote id = 100 + local id).
func (r *staffRig) person(name, attendanceID string, photo []byte) db.Salesperson {
	r.t.Helper()
	sp := makeSalesperson(r.t, r.app, r.store, name, attendanceID)
	remote := 100 + sp.ID
	sha := ""
	if photo != nil {
		sha = fmt.Sprintf("sha%d-%d", remote, len(photo))
		r.photoMu.Lock()
		r.photos[remote] = photo
		r.photoMu.Unlock()
	}
	if _, err := r.app.conn.Exec(`UPDATE salespersons SET remote_id = ?, photo_sha = ? WHERE id = ?`, remote, sha, sp.ID); err != nil {
		r.t.Fatal(err)
	}
	return sp
}

func (r *staffRig) exec(q string, args ...any) {
	r.t.Helper()
	if _, err := r.app.conn.Exec(q, args...); err != nil {
		r.t.Fatal(err)
	}
}

func (r *staffRig) setPhoto(sp db.Salesperson, photo []byte, sha string) {
	r.photoMu.Lock()
	r.photos[100+sp.ID] = photo
	r.photoMu.Unlock()
	r.exec(`UPDATE salespersons SET photo_sha = ? WHERE id = ?`, sha, sp.ID)
}

func (r *staffRig) sync() attendanceStaffResult {
	r.t.Helper()
	res, err := r.app.syncAttendanceStaff(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	return res
}

func (r *staffRig) failure(sp db.Salesperson) string {
	var msg string
	_ = r.app.conn.QueryRow(`SELECT error FROM attendance_machine_staff WHERE salesperson_id = ?`, sp.ID).Scan(&msg)
	return msg
}

var testFace = []byte("\xff\xd8\xff\xe0 a face jpeg")

// The case the feature is for: someone added in kashi with an attendance ID
// and a photo appears on the machine with that ID, name and the exact photo.
// A second pass writes nothing.
func TestAttendanceStaff_AddsNewPersonWithFace(t *testing.T) {
	rig := newStaffRig(t, newFakeAkuvoxMachine(akuvoxUser{UserID: "1", Name: "Hussein Ramadan"}))
	rig.person("Rama Saad", "29", testFace)

	res := rig.sync()
	if res.Written != 1 || res.Failed != 0 {
		t.Fatalf("result %+v", res)
	}
	u, face, n := rig.device.byUserID("29")
	if n != 1 || u.Name != "Rama Saad" || !bytes.Equal(face, testFace) {
		t.Fatalf("on machine: %+v face %q count %d", u, face, n)
	}
	if !strings.Contains(rig.device.lastFace, "/attendance/face/") {
		t.Fatalf("face url %q", rig.device.lastFace)
	}
	writes := rig.device.writeCount()
	if res := rig.sync(); res != (attendanceStaffResult{}) || rig.device.writeCount() != writes {
		t.Fatalf("second pass wrote: %+v", res)
	}
	// The one-time link is gone once the machine has the photo.
	resp, err := http.Get(rig.device.lastFace)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("photo link still served: %d", resp.StatusCode)
	}
}

// People already on the machine under their ID are left as they are on the
// first pass (no mass rename to kashi's spelling); a rename in kashi later
// is written.
func TestAttendanceStaff_AdoptsExistingThenRenames(t *testing.T) {
	rig := newStaffRig(t, newFakeAkuvoxMachine(akuvoxUser{UserID: "9", Name: "Mahdi A."}))
	sp := rig.person("Mahdi Ahmad", "9", nil)

	if res := rig.sync(); res.Adopted != 1 || rig.device.writeCount() != 0 {
		t.Fatalf("result %+v writes %d", res, rig.device.writeCount())
	}
	if u, _, _ := rig.device.byUserID("9"); u.Name != "Mahdi A." {
		t.Fatalf("renamed on adopt: %+v", u)
	}
	rig.exec(`UPDATE salespersons SET full_name = 'Mahdi Hussein' WHERE id = ?`, sp.ID)
	if res := rig.sync(); res.Written != 1 {
		t.Fatalf("rename result %+v", res)
	}
	if u, _, n := rig.device.byUserID("9"); u.Name != "Mahdi Hussein" || n != 1 {
		t.Fatalf("after rename: %+v (%d)", u, n)
	}
}

// Changing the attendance ID in kashi moves the same machine user to the new
// ID; it doesn't add a second one.
func TestAttendanceStaff_ChangedIDMovesSameUser(t *testing.T) {
	rig := newStaffRig(t, newFakeAkuvoxMachine())
	sp := rig.person("Lara H.", "14", testFace)
	rig.sync()
	before, _, _ := rig.device.byUserID("14")

	rig.exec(`UPDATE salespersons SET attendance_user_id = '41' WHERE id = ?`, sp.ID)
	if res := rig.sync(); res.Written != 1 {
		t.Fatalf("result %+v", res)
	}
	after, face, n := rig.device.byUserID("41")
	if n != 1 || after.ID != before.ID || !bytes.Equal(face, testFace) {
		t.Fatalf("moved: %+v face %q (%d)", after, face, n)
	}
	if _, _, n := rig.device.byUserID("14"); n != 0 {
		t.Fatal("old ID still on the machine")
	}
}

// An ID someone else uses on the machine is refused, not overwritten. The
// same attempt waits before retrying; a fix in kashi is tried at once.
func TestAttendanceStaff_IDTakenOnMachine(t *testing.T) {
	rig := newStaffRig(t, newFakeAkuvoxMachine(akuvoxUser{UserID: "5", Name: "Youssef Moussawi"}))
	sp := rig.person("Aya Hasan", "5", nil)
	rig.exec(`INSERT INTO attendance_machine_staff (salesperson_id, pushed, device_user_id) VALUES (?, 'x', '28')`, sp.ID)
	rig.device.users = append(rig.device.users, akuvoxUser{ID: "99", UserID: "28", Name: "Aya Hasan"})

	if res := rig.sync(); res.Failed != 1 {
		t.Fatalf("result %+v", res)
	}
	if !strings.Contains(rig.failure(sp), "already used on the attendance machine by Youssef Moussawi") {
		t.Fatalf("error %q", rig.failure(sp))
	}
	if u, _, _ := rig.device.byUserID("5"); u.Name != "Youssef Moussawi" || rig.device.writeCount() != 0 {
		t.Fatal("the other person was overwritten")
	}
	if res := rig.sync(); res != (attendanceStaffResult{}) {
		t.Fatalf("retried at once: %+v", res)
	}
	rig.now = rig.now.Add(attendanceStaffRetryAfter + time.Second)
	if res := rig.sync(); res.Failed != 1 {
		t.Fatalf("not retried after the pause: %+v", res)
	}
	rig.exec(`UPDATE salespersons SET attendance_user_id = '30' WHERE id = ?`, sp.ID)
	if res := rig.sync(); res.Written != 1 || rig.failure(sp) != "" {
		t.Fatalf("fix not tried at once: %+v %q", res, rig.failure(sp))
	}
	if u, _, n := rig.device.byUserID("30"); n != 1 || u.ID != "99" {
		t.Fatalf("moved wrong user: %+v", u)
	}
}

// A face the machine refuses is reported; the person is still on the
// machine, and the photo is tried again later.
func TestAttendanceStaff_FaceRefused(t *testing.T) {
	device := newFakeAkuvoxMachine()
	device.refuseAll = true
	rig := newStaffRig(t, device)
	sp := rig.person("Sidra A.", "13", []byte("a picture of a cat"))

	if res := rig.sync(); res.Failed != 1 {
		t.Fatalf("result %+v", res)
	}
	if rig.failure(sp) != errAttendanceFaceRefused.Error() {
		t.Fatalf("error %q", rig.failure(sp))
	}
	if _, _, n := rig.device.byUserID("13"); n != 1 {
		t.Fatal("the person should be on the machine without the face")
	}
	device.mu.Lock()
	device.refuseAll = false
	device.mu.Unlock()
	rig.now = rig.now.Add(attendanceStaffRetryAfter + time.Second)
	if res := rig.sync(); res.Written != 1 {
		t.Fatalf("retry %+v", res)
	}
	if _, face, n := rig.device.byUserID("13"); n != 1 || len(face) == 0 {
		t.Fatal("face not sent on retry")
	}
}

// A new photo is sent again; removing the photo in kashi leaves the face on
// the machine and writes nothing.
func TestAttendanceStaff_PhotoReplacedAndRemoved(t *testing.T) {
	rig := newStaffRig(t, newFakeAkuvoxMachine())
	sp := rig.person("Roya R.", "11", testFace)
	rig.sync()
	newFace := []byte("\xff\xd8 a newer face")
	rig.setPhoto(sp, newFace, "newsha")
	if res := rig.sync(); res.Written != 1 {
		t.Fatalf("result %+v", res)
	}
	if _, face, _ := rig.device.byUserID("11"); !bytes.Equal(face, newFace) {
		t.Fatalf("face %q", face)
	}
	writes := rig.device.writeCount()
	rig.setPhoto(sp, nil, "")
	if res := rig.sync(); res.Written != 1 || rig.device.writeCount() != writes {
		t.Fatalf("removal touched the machine: %+v", res)
	}
	if _, face, _ := rig.device.byUserID("11"); !bytes.Equal(face, newFace) {
		t.Fatal("face wiped")
	}
}

// Bad IDs, inactive staff, staff without an ID and a switched-off machine
// are never written.
func TestAttendanceStaff_Skips(t *testing.T) {
	rig := newStaffRig(t, newFakeAkuvoxMachine())
	bad := rig.person("Bad ID", "A12", nil)
	long := rig.person("Long ID", "123456789012", nil)
	gone := rig.person("Gone", "40", nil)
	rig.exec(`UPDATE salespersons SET is_active = 0 WHERE id = ?`, gone.ID)
	rig.person("No ID", "", testFace)

	res := rig.sync()
	if res.Failed != 2 || res.Written != 0 || rig.device.writeCount() != 0 {
		t.Fatalf("result %+v writes %d", res, rig.device.writeCount())
	}
	for _, sp := range []db.Salesperson{bad, long} {
		if !strings.Contains(rig.failure(sp), "not a number of 1 to 11 digits") {
			t.Fatalf("%s: %q", sp.FullName, rig.failure(sp))
		}
	}

	rig.exec(`UPDATE salespersons SET attendance_user_id = '50' WHERE id = ?`, bad.ID)
	if err := rig.app.UpdateAttendanceConfig("", "", "", false); err != nil {
		t.Fatal(err)
	}
	if res := rig.sync(); res != (attendanceStaffResult{}) || rig.device.writeCount() != 0 {
		t.Fatalf("wrote while off: %+v", res)
	}
}

// The photo link answers only the machine, only with a live token.
func TestAttendanceFaceHandler(t *testing.T) {
	app, _ := setUpTestAttendanceApp(t, "")
	if err := app.UpdateAttendanceConfig("192.168.0.110", "", "", true); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	token := app.attendanceFaces.put(testFace, "image/jpeg", now)
	get := func(remote, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		app.handleAttendanceFace(rec, req)
		return rec
	}
	if rec := get("192.168.0.110:5555", "/attendance/face/"+token+".jpg"); rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), testFace) {
		t.Fatalf("machine: %d", rec.Code)
	}
	if rec := get("192.168.0.50:5555", "/attendance/face/"+token+".jpg"); rec.Code != http.StatusForbidden {
		t.Fatalf("other host: %d", rec.Code)
	}
	if rec := get("192.168.0.110:5555", "/attendance/face/nope.jpg"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown token: %d", rec.Code)
	}
	app.attendanceFaces.mu.Lock()
	f := app.attendanceFaces.items[token]
	f.expires = now.Add(-time.Second)
	app.attendanceFaces.items[token] = f
	app.attendanceFaces.mu.Unlock()
	if rec := get("192.168.0.110:5555", "/attendance/face/"+token+".jpg"); rec.Code != http.StatusNotFound {
		t.Fatalf("expired token: %d", rec.Code)
	}
}

func TestAttendanceMachineName(t *testing.T) {
	if got := attendanceMachineName("  Rama   Saad "); got != "Rama Saad" {
		t.Fatalf("%q", got)
	}
	long := strings.Repeat("ع", 70)
	if got := attendanceMachineName(long); len([]rune(got)) != attendanceNameMaxRunes {
		t.Fatalf("not cut to %d runes: %d", attendanceNameMaxRunes, len([]rune(got)))
	}
}

// photo_sha from kashi's salespersons feed is stored; an older kashi that
// doesn't send it leaves the till's value.
func TestApplySyncedSalesperson_PhotoSha(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "")
	ctx := context.Background()
	sha := "aedcab7cdfb38864"
	if err := applySyncedSalesperson(ctx, store.Queries, syncedSalesperson{ID: 7, Name: "Rama", IsActive: true, PhotoSha: &sha}); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		var got string
		if err := app.conn.QueryRow(`SELECT photo_sha FROM salespersons WHERE remote_id = 7`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if read() != sha {
		t.Fatalf("got %q", read())
	}
	if err := applySyncedSalesperson(ctx, store.Queries, syncedSalesperson{ID: 7, Name: "Rama", IsActive: true}); err != nil {
		t.Fatal(err)
	}
	if read() != sha {
		t.Fatal("an older central cleared the photo")
	}
	empty := ""
	if err := applySyncedSalesperson(ctx, store.Queries, syncedSalesperson{ID: 7, Name: "Rama", IsActive: true, PhotoSha: &empty}); err != nil {
		t.Fatal(err)
	}
	if read() != "" {
		t.Fatal("removal not applied")
	}
}

// Hundreds of random edits (new people, renames, ID swaps, photos, people
// leaving). After every pass the machine holds each active person once under
// their ID with their name (or the name it already had, for an adopted
// person never edited since), staff kashi doesn't know stay untouched, and
// no ID is on the machine twice.
func TestAttendanceStaff_RandomEditsKeepMachineConsistent(t *testing.T) {
	rnd := rand.New(rand.NewSource(42))
	outsiders := []akuvoxUser{{UserID: "900", Name: "Guard"}, {UserID: "901", Name: "Cleaner"}}
	rig := newStaffRig(t, newFakeAkuvoxMachine(outsiders...))
	type person struct {
		sp      db.Salesperson
		id      string
		name    string
		active  bool
		edited  bool
		photo   []byte
		adopted bool
	}
	var people []*person
	usedIDs := map[string]bool{"900": true, "901": true}
	freeID := func() string {
		for {
			id := strconv.Itoa(1 + rnd.Intn(200))
			if !usedIDs[id] {
				usedIDs[id] = true
				return id
			}
		}
	}
	// Two people already on the machine before kashi knew them.
	for _, pre := range []struct{ id, deviceName, kashiName string }{{"1", "H. Ramadan", "Hussein Ramadan"}, {"2", "Rajo", "Rajo Ali"}} {
		rig.device.users = append(rig.device.users, akuvoxUser{ID: strconv.Itoa(500 + len(rig.device.users)), UserID: pre.id, Name: pre.deviceName})
		usedIDs[pre.id] = true
		p := &person{id: pre.id, name: pre.deviceName, active: true, adopted: true}
		p.sp = rig.person(pre.kashiName, pre.id, nil)
		people = append(people, p)
	}
	for round := 0; round < 300; round++ {
		switch op := rnd.Intn(6); {
		case op == 0 || len(people) < 3:
			p := &person{id: freeID(), name: fmt.Sprintf("Staff %d", round), active: true, edited: true}
			if rnd.Intn(2) == 0 {
				p.photo = []byte(fmt.Sprintf("face-%d", round))
			}
			p.sp = rig.person(p.name, p.id, p.photo)
			people = append(people, p)
		case op == 1:
			p := people[rnd.Intn(len(people))]
			p.name = fmt.Sprintf("Renamed %d", round)
			p.edited = true
			rig.exec(`UPDATE salespersons SET full_name = ? WHERE id = ?`, p.name, p.sp.ID)
		case op == 2:
			p := people[rnd.Intn(len(people))]
			if !p.active {
				break
			}
			delete(usedIDs, p.id)
			p.id = freeID()
			rig.exec(`UPDATE salespersons SET attendance_user_id = ? WHERE id = ?`, p.id, p.sp.ID)
			if p.adopted && !p.edited {
				// Moving the ID writes the user, with kashi's name.
				p.edited = true
				rig.exec(`SELECT 1`)
				var kashiName string
				_ = rig.app.conn.QueryRow(`SELECT full_name FROM salespersons WHERE id = ?`, p.sp.ID).Scan(&kashiName)
				p.name = kashiName
			}
		case op == 3:
			p := people[rnd.Intn(len(people))]
			p.photo = []byte(fmt.Sprintf("face-%d", round))
			rig.setPhoto(p.sp, p.photo, fmt.Sprintf("sha-%d", round))
			if p.adopted && !p.edited {
				p.edited = true
				var kashiName string
				_ = rig.app.conn.QueryRow(`SELECT full_name FROM salespersons WHERE id = ?`, p.sp.ID).Scan(&kashiName)
				p.name = kashiName
			}
		case op == 4:
			p := people[rnd.Intn(len(people))]
			p.active = !p.active
			rig.exec(`UPDATE salespersons SET is_active = ? WHERE id = ?`, boolInt(p.active), p.sp.ID)
		}
		if res := rig.sync(); res.Failed != 0 {
			t.Fatalf("round %d: %+v", round, res)
		}
		for _, p := range people {
			if !p.active {
				continue
			}
			u, face, n := rig.device.byUserID(p.id)
			if n != 1 {
				t.Fatalf("round %d: ID %s on the machine %d times", round, p.id, n)
			}
			if u.Name != p.name {
				t.Fatalf("round %d: ID %s named %q, want %q", round, p.id, u.Name, p.name)
			}
			if p.photo != nil && !bytes.Equal(face, p.photo) {
				t.Fatalf("round %d: ID %s face %q, want %q", round, p.id, face, p.photo)
			}
		}
		for _, o := range outsiders {
			if u, _, n := rig.device.byUserID(o.UserID); n != 1 || u.Name != o.Name {
				t.Fatalf("round %d: outsider %s changed", round, o.UserID)
			}
		}
		seen := map[string]bool{}
		for _, u := range rig.device.users {
			if seen[u.UserID] {
				t.Fatalf("round %d: ID %s twice", round, u.UserID)
			}
			seen[u.UserID] = true
		}
	}
}

// A photo kashi took from a punch never reaches the machine: the till keeps
// no photo for that person, so it neither fetches nor sends one, while the
// name and ID still go on the machine.
func TestApplySyncedSalesperson_PunchPhotoIsNotForTheMachine(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "")
	ctx := context.Background()
	sha := "aedcab7cdfb38864"
	read := func() string {
		var got string
		if err := app.conn.QueryRow(`SELECT photo_sha FROM salespersons WHERE remote_id = 7`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	for _, tc := range []struct {
		source, want string
	}{{"punch", ""}, {"upload", sha}, {"", sha}, {"punch", ""}} {
		if err := applySyncedSalesperson(ctx, store.Queries, syncedSalesperson{ID: 7, Name: "Rama", IsActive: true, PhotoSha: &sha, PhotoSource: tc.source}); err != nil {
			t.Fatal(err)
		}
		if got := read(); got != tc.want {
			t.Fatalf("source %q: photo_sha %q, want %q", tc.source, got, tc.want)
		}
	}
	// kashi's real salespersons row decodes with its source.
	var row syncedSalesperson
	if err := json.Unmarshal([]byte(`{"id":7,"name":"Rama","photo_sha":"aedcab7cdfb38864","photo_source":"punch"}`), &row); err != nil || row.PhotoSource != "punch" {
		t.Fatalf("decoded %+v (%v)", row, err)
	}
}

func (f *fakeAkuvoxMachine) servePanel(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(code int, data any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"retcode": code, "message": "ok", "data": data})
	}
	if f.panelTokens == nil {
		f.panelTokens = map[string]bool{}
	}
	if f.faceIDs == nil {
		f.faceIDs = map[string]int{}
	}
	if r.URL.Path == "/web" {
		var body struct {
			Action, Session string
			Data            map[string]string
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body.Action {
		case "set":
			reply(0, map[string]string{"encrypt": "enc:" + body.Data["password"]})
		case "login":
			if f.panelPassword == "" || body.Data["password"] != "enc:"+akuvoxPanelPasswordPrefix+f.panelPassword {
				reply(-1, map[string]string{})
				return
			}
			token := fmt.Sprintf("pt%d", len(f.panelTokens)+1)
			f.panelTokens[token] = true
			reply(0, map[string]string{"token": token})
		case "logout":
			delete(f.panelTokens, body.Session)
			reply(0, map[string]string{})
		}
		return
	}
	q := r.URL.Query()
	if !f.panelTokens[q.Get("session")] || q.Get("web") != "1" {
		reply(-1, nil)
		return
	}
	switch r.URL.Path {
	case "/web/user/get":
		page, _ := strconv.Atoi(q.Get("page"))
		rows := []map[string]any{}
		for i := (page - 1) * 10; i < page*10 && i < len(f.users); i++ {
			u := f.users[i]
			id, _ := strconv.Atoi(u.ID)
			rows = append(rows, map[string]any{"sources": 0, "id": id, "userID": u.UserID, "name": u.Name, "privatePIN": "",
				"card": "", "Schedule": "1001-1", "Schedule_SRelay": "", "Floor": "0", "webRelay": 0, "faceID": f.faceIDs[u.ID],
				"Phone": "", "Group": "", "Priority": 0, "DialAccount": 0, "relay": "1", "SRelay": ""})
		}
		reply(0, map[string]any{"userList": rows})
	case "/web/user/edit":
		f.panelEdits = append(f.panelEdits, q)
		file, _, err := r.FormFile("file")
		if err != nil || q.Get("faceupload") != "1" {
			reply(-1, nil)
			return
		}
		data, _ := io.ReadAll(file)
		for i := range f.users {
			if f.users[i].ID == q.Get("id") && f.users[i].UserID == q.Get("UserID") {
				f.writes++
				if !f.panelNoFace && !f.refuseAll {
					f.nextFaceID++
					f.faceIDs[f.users[i].ID] = f.nextFaceID
					f.faces[f.users[i].ID] = data
				}
				reply(0, map[string]any{})
				return
			}
		}
		reply(2, nil)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}
