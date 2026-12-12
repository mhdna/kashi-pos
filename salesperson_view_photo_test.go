package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// view_photo_sha from kashi's salespersons feed is stored; an older kashi
// that doesn't send it leaves the till's value; '' removes it. The machine's
// face photo (photo_sha) is untouched either way.
func TestApplySyncedSalesperson_ViewPhotoSha(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "")
	ctx := context.Background()
	face, view := "aedcab7cdfb38864", "0123456789abcdef"
	if err := applySyncedSalesperson(ctx, store.Queries, syncedSalesperson{ID: 7, Name: "Rama", IsActive: true, PhotoSha: &face, PhotoSource: "upload", ViewPhotoSha: &view}); err != nil {
		t.Fatal(err)
	}
	read := func() (string, string) {
		var f, v string
		if err := app.conn.QueryRow(`SELECT photo_sha, view_photo_sha FROM salespersons WHERE remote_id = 7`).Scan(&f, &v); err != nil {
			t.Fatal(err)
		}
		return f, v
	}
	if f, v := read(); f != face || v != view {
		t.Fatalf("got face %q view %q", f, v)
	}
	if err := applySyncedSalesperson(ctx, store.Queries, syncedSalesperson{ID: 7, Name: "Rama", IsActive: true}); err != nil {
		t.Fatal(err)
	}
	if _, v := read(); v != view {
		t.Fatal("an older central cleared the viewing picture")
	}
	empty := ""
	if err := applySyncedSalesperson(ctx, store.Queries, syncedSalesperson{ID: 7, Name: "Rama", IsActive: true, ViewPhotoSha: &empty}); err != nil {
		t.Fatal(err)
	}
	if f, v := read(); v != "" || f != face {
		t.Fatalf("removal: face %q view %q", f, v)
	}
	// A punch face photo is dropped on the till, the viewing picture is not.
	if err := applySyncedSalesperson(ctx, store.Queries, syncedSalesperson{ID: 7, Name: "Rama", IsActive: true, PhotoSha: &face, PhotoSource: "punch", ViewPhotoSha: &view}); err != nil {
		t.Fatal(err)
	}
	if f, v := read(); f != "" || v != view {
		t.Fatalf("punch: face %q view %q", f, v)
	}
}

// kashi's real JSON key.
func TestSyncedSalesperson_ReadsViewPhotoShaKey(t *testing.T) {
	var row syncedSalesperson
	if err := json.Unmarshal([]byte(`{"id":7,"name":"Rama","view_photo_sha":"8899aabbccddeeff"}`), &row); err != nil {
		t.Fatal(err)
	}
	if row.ViewPhotoSha == nil || *row.ViewPhotoSha != "8899aabbccddeeff" {
		t.Fatalf("got %v", row.ViewPhotoSha)
	}
}

func viewPhotoTestApp(t *testing.T, handler http.HandlerFunc) *App {
	t.Helper()
	central := httptest.NewServer(handler)
	t.Cleanup(central.Close)
	app, _ := setUpTestAttendanceApp(t, central.URL)
	app.exec(t, `UPDATE settings SET api_key = 'key', branch_code = 'CN'`)
	cache, err := openPhotoCache(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cache.close() })
	app.photoCache = cache
	app.photoCacheOnce.Do(func() {})
	app.onPhotosChanged = func(string) {}
	return app
}

func (a *App) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := a.conn.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

// The Attendance page gets the picture of a linked person with a sha, asked
// of kashi by remote id with the sha in the path; then from the cache, and
// a new sha fetches the new picture.
func TestGetSalespersonViewPhoto(t *testing.T) {
	var hits atomic.Int32
	pictures := map[string][]byte{"v1": []byte("\xff\xd8\xff first"), "v2": []byte("\xff\xd8\xff second")}
	app := viewPhotoTestApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/branch/salesperson_view_photos/42" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		body, ok := pictures[r.URL.Query().Get("v")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(body)
	})
	sp, err := app.store.CreateSalesperson(app.ctx, "Lama")
	if err != nil {
		t.Fatal(err)
	}
	want := func(body []byte) string { return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(body) }

	// Not linked to kashi, or no picture: nothing, and kashi isn't asked.
	if got, _ := app.GetSalespersonViewPhoto(sp.ID); got != "" {
		t.Fatalf("unlinked: %q", got)
	}
	app.exec(t, `UPDATE salespersons SET remote_id = 42, photo_sha = 'face' WHERE id = ?`, sp.ID)
	if got, _ := app.GetSalespersonViewPhoto(sp.ID); got != "" {
		t.Fatalf("only a face photo: %q", got)
	}
	if hits.Load() != 0 {
		t.Fatalf("asked kashi %d times for nothing", hits.Load())
	}

	app.exec(t, `UPDATE salespersons SET view_photo_sha = 'v1' WHERE id = ?`, sp.ID)
	if got, _ := app.GetSalespersonViewPhoto(sp.ID); got != want(pictures["v1"]) {
		t.Fatalf("v1: %q", got)
	}
	if got, _ := app.GetSalespersonViewPhoto(sp.ID); got != want(pictures["v1"]) || hits.Load() != 1 {
		t.Fatalf("cached: %q after %d hits", got, hits.Load())
	}
	app.exec(t, `UPDATE salespersons SET view_photo_sha = 'v2' WHERE id = ?`, sp.ID)
	if got, _ := app.GetSalespersonViewPhoto(sp.ID); got != want(pictures["v2"]) {
		t.Fatalf("v2: %q", got)
	}
	// kashi has none under that sha: no picture, the page shows initials.
	app.exec(t, `UPDATE salespersons SET view_photo_sha = 'gone' WHERE id = ?`, sp.ID)
	if got, _ := app.GetSalespersonViewPhoto(sp.ID); got != "" {
		t.Fatalf("missing: %q", got)
	}
	if got, _ := app.GetSalespersonViewPhoto(9999); got != "" {
		t.Fatalf("no such person: %q", got)
	}
}

// Offline with nothing saved: no picture, no error.
func TestGetSalespersonViewPhoto_Offline(t *testing.T) {
	app := viewPhotoTestApp(t, func(w http.ResponseWriter, r *http.Request) {})
	app.exec(t, `UPDATE settings SET central_api_url = 'http://127.0.0.1:1'`)
	sp, err := app.store.CreateSalesperson(app.ctx, "Lama")
	if err != nil {
		t.Fatal(err)
	}
	app.exec(t, `UPDATE salespersons SET remote_id = 42, view_photo_sha = 'v1' WHERE id = ?`, sp.ID)
	got, err := app.GetSalespersonViewPhoto(sp.ID)
	if err != nil || got != "" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// ListSalespersons tells the page who has a picture.
func TestListSalespersons_CarriesViewPhotoSha(t *testing.T) {
	app, _ := setUpTestAttendanceApp(t, "")
	sp, err := app.store.CreateSalesperson(app.ctx, "Lama")
	if err != nil {
		t.Fatal(err)
	}
	app.exec(t, `UPDATE salespersons SET view_photo_sha = 'v1' WHERE id = ?`, sp.ID)
	list, err := app.ListSalespersons()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0]["viewPhotoSha"] != "v1" {
		t.Fatalf("got %v", list)
	}
	// The real answer, for the Attendance page's StaffAvatar test.
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("frontend", "src", "lib", "testdata", "salespersons_with_view_photo.json"), append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(viewPhotoPath(42, "a b"), "/branch/salesperson_view_photos/42?v=a+b") {
		t.Fatal(viewPhotoPath(42, "a b"))
	}
}
