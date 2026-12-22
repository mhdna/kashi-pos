package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

const managerFeedGoldenPath = "frontend/src/lib/testdata/manager_feed.json"

// What kashi answers, in its own words: snake_case, microseconds, a zone.
var managerFeedReplies = map[string]string{
	"commands": `{"entries":[
		{"id":42,"at":"2026-12-14T09:30:00.123456+02:00","kind":"command","subject":"update_settings","detail":"","status":"success","register_code":"CT1","user_name":"Alex Smith","user_color":"#7e57c2","repeat":1},
		{"id":41,"at":"2026-12-14T09:29:00Z","kind":"command","subject":"restart","detail":"","status":"pending","register_code":"CT2","user_name":"","user_color":"","repeat":1}],"has_more":true}`,
	"unknown": `{"entries":[
		{"id":20,"at":"2026-12-13T18:00:00Z","kind":"resolved","subject":"Blue shirt","detail":"SA/CT1/12","status":"","register_code":"","user_name":"","user_color":"","repeat":1},
		{"id":19,"at":"2026-12-13T17:00:00Z","kind":"waived","subject":"Unknown item 1","detail":"SA/CT1/11","status":"","register_code":"","user_name":"alex","user_color":"","repeat":1},
		{"id":18,"at":"2026-12-13T16:00:00Z","kind":"auto_resolved","subject":"Black belt","detail":"","status":"","register_code":"","user_name":"","user_color":"","repeat":1}],"has_more":false}`,
	"other": `{"entries":[
		{"id":7,"at":"2026-12-12T08:00:00Z","kind":"settings","subject":"updated quick access of Hara","detail":"","status":"","register_code":"","user_name":"Alex Smith","user_color":"#7e57c2","repeat":3}],"has_more":false}`,
}

type managerFeedRig struct {
	app    *App
	kashi  *httptest.Server
	asked  []url.Values
	status int // answered instead of a page, when set
	body   string
}

func newManagerFeedRig(t *testing.T) *managerFeedRig {
	t.Helper()
	rig := &managerFeedRig{}
	rig.kashi = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/branch/manager_feed" || r.Method != http.MethodGet || r.Header.Get("X-Branch-Code") != "CT" || r.Header.Get("X-Branch-Key") != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		rig.asked = append(rig.asked, r.URL.Query())
		if rig.status != 0 {
			w.WriteHeader(rig.status)
			return
		}
		body := rig.body
		if body == "" {
			body = managerFeedReplies[r.URL.Query().Get("list")]
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(rig.kashi.Close)
	rig.app, _ = setUpTestAttendanceApp(t, rig.kashi.URL)
	for _, q := range []string{
		`UPDATE settings SET branch_code = 'CT', api_key = 'key'`,
		`UPDATE attendance_config SET approver_password_hash = '` + hashPassword("boss") + `' WHERE id = 1`,
	} {
		if _, err := rig.app.conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return rig
}

// Without the manager password nothing is shown, and kashi isn't even asked.
// It is checked on every page, not only the first.
func TestManagerFeed_NeedsTheManagerPassword(t *testing.T) {
	rig := newManagerFeedRig(t)
	for _, password := range []string{"", "wrong", "Boss", "boss "} {
		page, err := rig.app.GetManagerFeed("commands", "2026-12-14T09:29:00Z", 41, password)
		if err == nil || !strings.Contains(err.Error(), "password") || page != nil {
			t.Fatalf("password %q: page %v, err %v", password, page, err)
		}
	}
	if len(rig.asked) != 0 {
		t.Fatalf("kashi was asked %d times without the password", len(rig.asked))
	}
	if page, err := rig.app.GetManagerFeed("commands", "", 0, "boss"); err != nil || page.State != managerFeedOK {
		t.Fatalf("page %+v, err %v", page, err)
	}

	// No manager password set on the till: an empty one must not open it.
	if _, err := rig.app.conn.Exec(`UPDATE attendance_config SET approver_password_hash = '' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.app.GetManagerFeed("commands", "", 0, ""); err == nil {
		t.Fatal("opened with no manager password set")
	}
	// An admin needs none.
	if _, err := rig.app.getManagerFeedAs(caller{admin: true}, "commands", "", 0, ""); err != nil {
		t.Fatal(err)
	}
}

// The next page starts at the last entry's exact timestamp text and id.
func TestManagerFeed_Pages(t *testing.T) {
	rig := newManagerFeedRig(t)
	first, err := rig.app.GetManagerFeed("commands", "", 0, "boss")
	if err != nil {
		t.Fatal(err)
	}
	if !first.HasMore || len(first.Entries) != 2 {
		t.Fatalf("first page: %+v", first)
	}
	last := first.Entries[0]
	if _, err := rig.app.GetManagerFeed("commands", last.At, last.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if q := rig.asked[0]; q.Get("list") != "commands" || q.Get("page_size") != "30" || q.Has("before_at") || q.Has("before_id") {
		t.Fatalf("first page asked %v", q)
	}
	if q := rig.asked[1]; q.Get("before_at") != "2026-12-14T09:30:00.123456+02:00" || q.Get("before_id") != "42" {
		t.Fatalf("next page asked %v", q)
	}
}

// A till that can't get the feed says why in a state, never in an error.
func TestManagerFeed_CalmWhenKashiCantAnswer(t *testing.T) {
	want := func(rig *managerFeedRig, state string) {
		t.Helper()
		page, err := rig.app.GetManagerFeed("other", "", 0, "boss")
		if err != nil {
			t.Fatalf("%s: %v", state, err)
		}
		if page.State != state || page.Entries == nil || len(page.Entries) != 0 || page.HasMore {
			t.Fatalf("want %s, got %+v", state, page)
		}
	}
	rig := newManagerFeedRig(t)
	rig.status = http.StatusNotFound
	want(rig, managerFeedKashiTooOld)
	rig.status = http.StatusInternalServerError
	want(rig, managerFeedOffline)
	rig.status, rig.body = 0, "<html>a proxy's page</html>"
	want(rig, managerFeedOffline)
	rig.kashi.Close()
	want(rig, managerFeedOffline)

	if _, err := rig.app.conn.Exec(`UPDATE settings SET api_key = ''`); err != nil {
		t.Fatal(err)
	}
	want(rig, managerFeedNotConnected)
}

func TestManagerFeed_UnknownList(t *testing.T) {
	rig := newManagerFeedRig(t)
	for _, list := range []string{"", "users", "commands&branch_id=2"} {
		if _, err := rig.app.GetManagerFeed(list, "", 0, "boss"); err == nil {
			t.Fatalf("list %q accepted", list)
		}
	}
	if len(rig.asked) != 0 {
		t.Fatal("kashi asked for a list that doesn't exist")
	}
}

// The pages the screen's tests read (lib/managerFeed.test.ts).
// Rewrite with KASHI_UPDATE_GOLDEN=1 go test -run TestManagerFeedGolden .
func TestManagerFeedGolden(t *testing.T) {
	rig := newManagerFeedRig(t)
	golden := map[string]*ManagerFeedPage{}
	for list := range managerFeedReplies {
		page, err := rig.app.GetManagerFeed(list, "", 0, "boss")
		if err != nil {
			t.Fatal(err)
		}
		golden[list] = page
	}
	got, err := json.MarshalIndent(golden, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if os.Getenv("KASHI_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(managerFeedGoldenPath, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(managerFeedGoldenPath)
	if err != nil {
		t.Fatalf("%v (write it with KASHI_UPDATE_GOLDEN=1)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("the feed's shape changed; check the Manager page and rewrite %s with KASHI_UPDATE_GOLDEN=1:\n%s", managerFeedGoldenPath, got)
	}
}
