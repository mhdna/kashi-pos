package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"kashi-pos/db/migrations"
	db "kashi-pos/db/sqlc"

	_ "modernc.org/sqlite"
)

// setUpTestAttendanceApp builds an App with both a.conn and a.store wired
// (unlike setUpTestInvoiceApp, which leaves a.conn nil) plus a settings row,
// since every attendance mutation talks to a.conn directly.
func setUpTestAttendanceApp(t *testing.T, centralAPIURL string) (*App, *db.Store) {
	t.Helper()
	ctx := context.Background()
	database, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "attendance.db")+"?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := migrations.ApplyMigrations(ctx, database, "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO settings (branch_name, api_key, printer_id, printer_size, receipt_printer, screen_port, receipt_width, receipt_height, theme, tax_rate, rounding_mode, receipt_enabled, sales_inventory_id) VALUES ('Test', '', '', '80mm', '', '', 80, 297, 'system', 0, 'half_up', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	store := db.NewStore(database)
	if err := store.UpdateCentralAPIURL(ctx, centralAPIURL); err != nil {
		t.Fatal(err)
	}
	return &App{ctx: ctx, store: store, conn: database}, store
}

func makeSalesperson(t *testing.T, app *App, store *db.Store, name, attendanceUserID string) db.Salesperson {
	t.Helper()
	sp, err := store.CreateSalesperson(app.ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.conn.ExecContext(app.ctx, `UPDATE salespersons SET attendance_user_id = ? WHERE id = ?`, attendanceUserID, sp.ID); err != nil {
		t.Fatal(err)
	}
	sp.AttendanceUserID = attendanceUserID
	return sp
}

func insertAttendanceEvent(t *testing.T, app *App, sp db.Salesperson, date, tm string) int64 {
	t.Helper()
	res, err := app.conn.ExecContext(app.ctx, `INSERT INTO salesperson_attendance_events
		(device_id, event_id, salesperson_id, attendance_user_id, salesperson_name, event_date, event_time, event_at, type, status)
		VALUES ('dev', ?, ?, ?, ?, ?, ?, ?, 'IN', 'Success')`,
		"evt-"+date+"-"+tm, sp.ID, sp.AttendanceUserID, sp.FullName, date, tm, date+"T"+tm+"Z")
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func decodeAttendanceChange(t *testing.T, entry db.SyncOutbox) branchAttendanceChangePayload {
	t.Helper()
	var payload branchAttendanceChangePayload
	if err := json.Unmarshal([]byte(entry.PayloadJson), &payload); err != nil {
		t.Fatalf("decode attendance_change payload: %v", err)
	}
	return payload
}

// fakeAkuvox stands in for the attendance device: it answers
// /api/doorlog/get with the given items and returns its host:port so it can
// be dropped straight into attendance_config.akuvox_ip.
func fakeAkuvox(t *testing.T, items []map[string]string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := map[string]any{"retcode": 0, "message": "ok", "data": map[string]any{"item": items}}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(server.Close)
	return strings.TrimPrefix(server.URL, "http://")
}

func TestSyncAttendanceQueuesBatchedEventsSync(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "http://localhost:9999")
	sp := makeSalesperson(t, app, store, "Ava", "U1")
	host := fakeAkuvox(t, []map[string]string{
		{"ID": "d1", "UserID": "U1", "Name": "Ava", "Date": "2026-08-20", "Time": "09:00:00", "Type": "IN", "Status": "Success"},
		{"ID": "d2", "UserID": "U1", "Name": "Ava", "Date": "2026-08-20", "Time": "18:00:00", "Type": "OUT", "Status": "Success"},
	})
	if err := app.UpdateAttendanceConfig(host, "", "", true); err != nil {
		t.Fatal(err)
	}

	if _, err := app.SyncAttendance("2026-08-20"); err != nil {
		t.Fatal(err)
	}

	entries := outboxByType(t, app, store, "attendance_events")
	if len(entries) != 1 {
		t.Fatalf("expected exactly 1 batched attendance_events entry, got %d", len(entries))
	}
	var payload branchAttendanceEventsPayload
	if err := json.Unmarshal([]byte(entries[0].PayloadJson), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Events) != 2 {
		t.Fatalf("expected 2 events in the batch, got %d", len(payload.Events))
	}
	if payload.Events[0].Ref != host+"|d1" || payload.Events[1].Ref != host+"|d2" {
		t.Fatalf("event refs = %q,%q, want %q,%q", payload.Events[0].Ref, payload.Events[1].Ref, host+"|d1", host+"|d2")
	}
	if payload.Events[0].SalespersonName != "Ava" || payload.Events[0].Type != "IN" {
		t.Fatalf("first event = %+v, want Ava/IN", payload.Events[0])
	}
	_ = sp
}

func TestSyncAttendanceQueuesNothingWhenNoNewEvents(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "http://localhost:9999")
	makeSalesperson(t, app, store, "Ava", "U1")
	host := fakeAkuvox(t, []map[string]string{
		{"ID": "d1", "UserID": "U1", "Name": "Ava", "Date": "2026-08-20", "Time": "09:00:00", "Type": "IN", "Status": "Success"},
	})
	if err := app.UpdateAttendanceConfig(host, "", "", true); err != nil {
		t.Fatal(err)
	}

	if _, err := app.SyncAttendance("2026-08-20"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SyncAttendance("2026-08-20"); err != nil {
		t.Fatal(err)
	}

	entries := outboxByType(t, app, store, "attendance_events")
	if len(entries) != 1 {
		t.Fatalf("second sync imported nothing new, so it must not queue a second batch; got %d entries", len(entries))
	}
}

func TestSyncAttendanceNoQueueWhenNotConfigured(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "")
	makeSalesperson(t, app, store, "Ava", "U1")
	host := fakeAkuvox(t, []map[string]string{
		{"ID": "d1", "UserID": "U1", "Name": "Ava", "Date": "2026-08-20", "Time": "09:00:00", "Type": "IN", "Status": "Success"},
	})
	if err := app.UpdateAttendanceConfig(host, "", "", true); err != nil {
		t.Fatal(err)
	}

	if _, err := app.SyncAttendance("2026-08-20"); err != nil {
		t.Fatal(err)
	}

	count, err := store.CountPendingSyncOutbox(app.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected no outbox entries on an unconfigured install, got %d", count)
	}
}

func TestSubmitAttendanceComplaintQueuesChangeSync(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "http://localhost:9999")
	sp := makeSalesperson(t, app, store, "Ben", "U2")
	eventID := insertAttendanceEvent(t, app, sp, "2026-08-21", "09:15:00")

	if err := app.SubmitAttendanceComplaint(sp.ID, "2026-08-21", eventID, "09:00", "IN", "replace", ""); err != nil {
		t.Fatal(err)
	}

	entries := outboxByType(t, app, store, "attendance_change")
	if len(entries) != 1 {
		t.Fatalf("expected exactly 1 attendance_change entry, got %d", len(entries))
	}
	payload := decodeAttendanceChange(t, entries[0])
	if payload.Kind != "complaint" {
		t.Fatalf("payload kind = %q, want complaint", payload.Kind)
	}
	if payload.Status != "pending" {
		t.Fatalf("payload status = %q, want pending", payload.Status)
	}
	if payload.SalespersonName != "Ben" || payload.RequestedTime != "09:00" || payload.RequestedType != "IN" || payload.Action != "replace" {
		t.Fatalf("payload = %+v, want Ben/09:00/IN/replace", payload)
	}
	if !strings.HasPrefix(payload.Ref, "acr-") || !strings.HasSuffix(payload.Ref, "-complaint") {
		t.Fatalf("payload ref = %q, want acr-<id>-complaint", payload.Ref)
	}
	if entries[0].ClientRef != payload.Ref {
		t.Fatalf("outbox client_ref %q != payload ref %q", entries[0].ClientRef, payload.Ref)
	}
}

func TestApproveAttendanceComplaintQueuesApprovalSync(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "http://localhost:9999")
	if err := app.UpdateAttendanceApproverPassword("secret"); err != nil {
		t.Fatal(err)
	}
	sp := makeSalesperson(t, app, store, "Cara", "U3")
	eventID := insertAttendanceEvent(t, app, sp, "2026-08-22", "09:20:00")
	if err := app.SubmitAttendanceComplaint(sp.ID, "2026-08-22", eventID, "09:00", "IN", "replace", ""); err != nil {
		t.Fatal(err)
	}
	requestID := lastChangeRequestID(t, app)

	if err := app.ApproveAttendanceComplaint(requestID, true, "secret"); err != nil {
		t.Fatal(err)
	}

	entries := outboxByType(t, app, store, "attendance_change")
	// One from the complaint, one from the approval.
	if len(entries) != 2 {
		t.Fatalf("expected 2 attendance_change entries (complaint + approval), got %d", len(entries))
	}
	approval := decodeAttendanceChange(t, entries[1])
	if approval.Kind != "approval" {
		t.Fatalf("approval kind = %q, want approval", approval.Kind)
	}
	if approval.Status != "approved" {
		t.Fatalf("approval status = %q, want approved", approval.Status)
	}
	if approval.Ref != fmt.Sprintf("acr-%d-review", requestID) {
		t.Fatalf("approval ref = %q, want acr-%d-review", approval.Ref, requestID)
	}
	if approval.Actor != "manager approval" {
		t.Fatalf("approval actor = %q, want 'manager approval'", approval.Actor)
	}
}

func TestRejectAttendanceComplaintQueuesRejectedApproval(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "http://localhost:9999")
	if err := app.UpdateAttendanceApproverPassword("secret"); err != nil {
		t.Fatal(err)
	}
	sp := makeSalesperson(t, app, store, "Dan", "U4")
	eventID := insertAttendanceEvent(t, app, sp, "2026-08-23", "09:25:00")
	if err := app.SubmitAttendanceComplaint(sp.ID, "2026-08-23", eventID, "09:00", "IN", "replace", ""); err != nil {
		t.Fatal(err)
	}
	requestID := lastChangeRequestID(t, app)

	if err := app.ApproveAttendanceComplaint(requestID, false, "secret"); err != nil {
		t.Fatal(err)
	}

	entries := outboxByType(t, app, store, "attendance_change")
	if len(entries) != 2 {
		t.Fatalf("expected 2 attendance_change entries, got %d", len(entries))
	}
	approval := decodeAttendanceChange(t, entries[1])
	if approval.Status != "rejected" {
		t.Fatalf("approval status = %q, want rejected", approval.Status)
	}
}

func TestAttendanceChangeNoQueueWhenNotConfigured(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "")
	sp := makeSalesperson(t, app, store, "Eve", "U5")
	eventID := insertAttendanceEvent(t, app, sp, "2026-08-24", "09:30:00")

	if err := app.SubmitAttendanceComplaint(sp.ID, "2026-08-24", eventID, "09:00", "IN", "replace", ""); err != nil {
		t.Fatal(err)
	}

	count, err := store.CountPendingSyncOutbox(app.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected no outbox entries on an unconfigured install, got %d", count)
	}
}

func TestSyncWorkerRoutesAttendanceToItsEndpoints(t *testing.T) {
	var mu sync.Mutex
	paths := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths[r.URL.Path]++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{}`))
	}))
	defer server.Close()

	app, store := setUpTestAttendanceApp(t, server.URL)
	if err := app.UpdateAttendanceApproverPassword("secret"); err != nil {
		t.Fatal(err)
	}
	sp := makeSalesperson(t, app, store, "Fay", "U6")
	host := fakeAkuvox(t, []map[string]string{
		{"ID": "d1", "UserID": "U6", "Name": "Fay", "Date": "2026-08-25", "Time": "09:00:00", "Type": "IN", "Status": "Success"},
	})
	if err := app.UpdateAttendanceConfig(host, "", "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SyncAttendance("2026-08-25"); err != nil {
		t.Fatal(err)
	}
	eventID := insertAttendanceEvent(t, app, sp, "2026-08-25", "09:40:00")
	if err := app.SubmitAttendanceComplaint(sp.ID, "2026-08-25", eventID, "09:00", "IN", "replace", ""); err != nil {
		t.Fatal(err)
	}

	if err := app.runSyncOutboxOnce(app.ctx, newCentralClient(server.URL, "TEST01", "test-key")); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	if paths["/branch/attendance_events"] != 1 {
		t.Fatalf("POSTs to /branch/attendance_events = %d, want 1", paths["/branch/attendance_events"])
	}
	if paths["/branch/attendance_changes"] != 1 {
		t.Fatalf("POSTs to /branch/attendance_changes = %d, want 1", paths["/branch/attendance_changes"])
	}
	count, err := store.CountPendingSyncOutbox(app.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected 0 pending after a successful drain, got %d", count)
	}
}

func lastChangeRequestID(t *testing.T, app *App) int64 {
	t.Helper()
	var id int64
	if err := app.conn.QueryRowContext(app.ctx, `SELECT id FROM attendance_change_requests ORDER BY id DESC LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// A punch the device never recorded is requested with action "add" (no
// original event), approved from central through review_attendance_request,
// and appears as a new punch; the decision goes back to central with central's
// user as the actor, and a second decision on the same request is refused.
func TestKashiApprovesAddedAttendanceRequest(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "http://localhost:9999")
	sp := makeSalesperson(t, app, store, "Dina", "U9")
	if err := app.SubmitAttendanceComplaint(sp.ID, "2026-08-22", 0, "08:55", "IN", "add", ""); err != nil {
		t.Fatal(err)
	}
	requestID := lastChangeRequestID(t, app)

	payload, _ := json.Marshal(reviewAttendanceRequestPayload{
		ClientRef: fmt.Sprintf("acr-%d-complaint", requestID), Approved: true, Actor: "central: admin",
	})
	if err := app.executeCommand(app.ctx, branchCommand{Type: "review_attendance_request", Payload: payload}); err != nil {
		t.Fatalf("review_attendance_request: %v", err)
	}

	var eventTime, eventType string
	if err := app.conn.QueryRowContext(app.ctx, `SELECT event_time, type FROM salesperson_attendance_events
		WHERE salesperson_id = ? AND event_date = '2026-08-22'`, sp.ID).Scan(&eventTime, &eventType); err != nil {
		t.Fatalf("added punch not found: %v", err)
	}
	if eventTime != "08:55" || eventType != "IN" {
		t.Fatalf("added punch = %s %s, want IN 08:55", eventType, eventTime)
	}

	entries := outboxByType(t, app, store, "attendance_change")
	if len(entries) != 2 {
		t.Fatalf("expected complaint + approval in the outbox, got %d", len(entries))
	}
	if approval := decodeAttendanceChange(t, entries[1]); approval.Status != "approved" || approval.Actor != "central: admin" || approval.Action != "add" {
		t.Fatalf("approval sent to central = %+v, want approved by 'central: admin' for an add", approval)
	}

	if err := app.executeCommand(app.ctx, branchCommand{Type: "review_attendance_request", Payload: payload}); err == nil {
		t.Fatal("reviewing an already reviewed request must fail")
	}
}

// Manager approval on the till is on by default: a manager adds a missed
// punch in one step with the password. Turned off, the till's own approve
// and add are refused, while central's review_attendance_request still works.
func TestAttendanceManagerApprovalMode(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "http://localhost:9999")
	if err := app.UpdateAttendanceApproverPassword("secret"); err != nil {
		t.Fatal(err)
	}
	sp := makeSalesperson(t, app, store, "Eli", "U4")
	if !app.GetAttendanceManagerApprovalEnabled() {
		t.Fatal("manager approval must be on by default")
	}
	if err := app.AddAttendanceWithManagerApproval(sp.ID, "2026-08-23", "08:30", "IN", "wrong"); err == nil {
		t.Fatal("a wrong manager password must be refused")
	}
	if err := app.AddAttendanceWithManagerApproval(sp.ID, "2026-08-23", "08:30", "IN", "secret"); err != nil {
		t.Fatalf("manager add: %v", err)
	}
	var punches int
	if err := app.conn.QueryRowContext(app.ctx, `SELECT COUNT(*) FROM salesperson_attendance_events WHERE salesperson_id = ? AND event_date = '2026-08-23'`, sp.ID).Scan(&punches); err != nil {
		t.Fatal(err)
	}
	if punches != 1 {
		t.Fatalf("punches after manager add = %d, want 1", punches)
	}

	if err := app.SetAttendanceManagerApprovalEnabled(false); err != nil {
		t.Fatal(err)
	}
	if err := app.AddAttendanceWithManagerApproval(sp.ID, "2026-08-23", "17:00", "OUT", "secret"); err == nil {
		t.Fatal("manager add must be refused while the mode is off")
	}
	if err := app.SubmitAttendanceComplaint(sp.ID, "2026-08-23", 0, "17:00", "OUT", "add", ""); err != nil {
		t.Fatal(err)
	}
	requestID := lastChangeRequestID(t, app)
	if err := app.ApproveAttendanceComplaint(requestID, true, "secret"); err == nil {
		t.Fatal("approving on the till must be refused while the mode is off")
	}
	payload, _ := json.Marshal(reviewAttendanceRequestPayload{ClientRef: fmt.Sprintf("acr-%d-complaint", requestID), Approved: true, Actor: "central: admin"})
	if err := app.executeCommand(app.ctx, branchCommand{Type: "review_attendance_request", Payload: payload}); err != nil {
		t.Fatalf("central's approval must still work with the mode off: %v", err)
	}
}

// What central gets from an approved replace: the corrected punch, uploaded
// with who approved it and what it replaced, and in the approval the ref of
// the original punch so central takes its copy away.
func TestApprovedReplaceUploadsChangedPunchAndOriginalRef(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "http://localhost:9999")
	sp := makeSalesperson(t, app, store, "Fadi", "U5")
	eventID := insertAttendanceEvent(t, app, sp, "2026-08-24", "09:20:00")
	var deviceID, devEventID string
	if err := app.conn.QueryRowContext(app.ctx, `SELECT device_id, event_id FROM salesperson_attendance_events WHERE id = ?`, eventID).Scan(&deviceID, &devEventID); err != nil {
		t.Fatal(err)
	}
	if err := app.SubmitAttendanceComplaint(sp.ID, "2026-08-24", eventID, "09:00", "IN", "replace", ""); err != nil {
		t.Fatal(err)
	}
	requestID := lastChangeRequestID(t, app)
	payload, _ := json.Marshal(reviewAttendanceRequestPayload{ClientRef: fmt.Sprintf("acr-%d-complaint", requestID), Approved: true, Actor: "central: admin"})
	if err := app.executeCommand(app.ctx, branchCommand{Type: "review_attendance_request", Payload: payload}); err != nil {
		t.Fatal(err)
	}

	changes := outboxByType(t, app, store, "attendance_change")
	approval := decodeAttendanceChange(t, changes[len(changes)-1])
	if approval.OriginalEventRef != deviceID+"|"+devEventID {
		t.Fatalf("approval original_event_ref = %q, want %q", approval.OriginalEventRef, deviceID+"|"+devEventID)
	}

	events := outboxByType(t, app, store, "attendance_events")
	var sent branchAttendanceEventsPayload
	if err := json.Unmarshal([]byte(events[len(events)-1].PayloadJson), &sent); err != nil {
		t.Fatal(err)
	}
	if len(sent.Events) != 1 {
		t.Fatalf("expected the corrected punch to be uploaded, got %d events", len(sent.Events))
	}
	punch := sent.Events[0]
	if punch.EventTime != "09:00" || punch.ChangedBy != "central: admin" || punch.ChangeNote != "Changed from 09:20:00" {
		t.Fatalf("uploaded punch = %+v, want 09:00 changed by 'central: admin' from 09:20:00", punch)
	}
}

// The device keeps every punch it logged, so the next pull after an approved
// delete returns the deleted punch again; it must stay deleted.
func TestSyncAttendanceKeepsDeletedPunchDeleted(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "http://localhost:9999")
	if err := app.UpdateAttendanceApproverPassword("secret"); err != nil {
		t.Fatal(err)
	}
	sp := makeSalesperson(t, app, store, "Dina", "U4")
	host := fakeAkuvox(t, []map[string]string{
		{"ID": "d1", "UserID": "U4", "Name": "Dina", "Date": "2026-08-23", "Time": "09:00:00", "Type": "IN", "Status": "Success"},
	})
	if err := app.UpdateAttendanceConfig(host, "", "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SyncAttendance("2026-08-23"); err != nil {
		t.Fatal(err)
	}
	var eventID int64
	if err := app.conn.QueryRowContext(app.ctx, `SELECT id FROM salesperson_attendance_events WHERE salesperson_id = ?`, sp.ID).Scan(&eventID); err != nil {
		t.Fatal(err)
	}
	if err := app.SubmitAttendanceComplaint(sp.ID, "2026-08-23", eventID, "09:00", "IN", "delete", ""); err != nil {
		t.Fatal(err)
	}
	if err := app.ApproveAttendanceComplaint(lastChangeRequestID(t, app), true, "secret"); err != nil {
		t.Fatal(err)
	}

	result, err := app.SyncAttendance("2026-08-23")
	if err != nil {
		t.Fatal(err)
	}
	if result["events"] != 0 {
		t.Errorf("imported %v events on the second pull, want 0", result["events"])
	}
	var count int
	if err := app.conn.QueryRowContext(app.ctx, `SELECT COUNT(*) FROM salesperson_attendance_events WHERE salesperson_id = ?`, sp.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("deleted punch came back: %d rows, want 0", count)
	}
	if entries := outboxByType(t, app, store, "attendance_events"); len(entries) != 1 {
		t.Errorf("attendance_events outbox entries = %d, want 1 (the first pull only)", len(entries))
	}
}

// A till that already pulled a deleted punch back (before the fix) drops it
// on its next sync.
func TestSyncAttendanceRemovesPunchPulledBackBeforeFix(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "http://localhost:9999")
	sp := makeSalesperson(t, app, store, "Eli", "U5")
	host := fakeAkuvox(t, []map[string]string{
		{"ID": "d1", "UserID": "U5", "Name": "Eli", "Date": "2026-08-24", "Time": "09:00:00", "Type": "IN", "Status": "Success"},
	})
	if err := app.UpdateAttendanceConfig(host, "", "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SyncAttendance("2026-08-24"); err != nil {
		t.Fatal(err)
	}
	var eventID int64
	if err := app.conn.QueryRowContext(app.ctx, `SELECT id FROM salesperson_attendance_events WHERE salesperson_id = ?`, sp.ID).Scan(&eventID); err != nil {
		t.Fatal(err)
	}
	if err := app.SubmitAttendanceComplaint(sp.ID, "2026-08-24", eventID, "09:00", "IN", "delete", ""); err != nil {
		t.Fatal(err)
	}
	// The audit copy an approved delete leaves, with the punch still present
	// as the old import loop left it.
	if _, err := app.conn.ExecContext(app.ctx, `INSERT INTO attendance_event_audit
		(request_id, original_event_id, device_id, event_id, salesperson_id, attendance_user_id, salesperson_name, event_date, event_time, event_at, type, status, action, audited_at, approved_by)
		SELECT ?, id, device_id, event_id, salesperson_id, attendance_user_id, salesperson_name, event_date, event_time, event_at, type, status, 'delete', '2026-08-24 10:00:00', 'manager approval'
		FROM salesperson_attendance_events WHERE salesperson_id = ?`, lastChangeRequestID(t, app), sp.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := app.SyncAttendance("2026-08-24"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := app.conn.QueryRowContext(app.ctx, `SELECT COUNT(*) FROM salesperson_attendance_events WHERE salesperson_id = ?`, sp.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("pulled-back punch still there: %d rows, want 0", count)
	}
}

// A device user linked to nobody (an employee enrolled twice, say) isn't
// imported, but central is told about each such punch once, marked skipped,
// so its reports can show what the device has that attendance doesn't.
func TestSyncAttendanceReportsUnlinkedPunchesOnce(t *testing.T) {
	app, store := setUpTestAttendanceApp(t, "http://localhost:9999")
	makeSalesperson(t, app, store, "Ava", "U1")
	host := fakeAkuvox(t, []map[string]string{
		{"ID": "d1", "UserID": "U1", "Name": "Ava", "Date": "2026-08-20", "Time": "09:00:00", "Type": "Face", "Status": "Success"},
		{"ID": "d2", "UserID": "U7", "Name": "Ava 2", "Date": "2026-08-20", "Time": "18:00:00", "Type": "Face", "Status": "Success"},
	})
	if err := app.UpdateAttendanceConfig(host, "", "", true); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if _, err := app.SyncAttendance("2026-08-20"); err != nil {
			t.Fatal(err)
		}
	}

	var local int
	if err := app.conn.QueryRow(`SELECT COUNT(*) FROM salesperson_attendance_events`).Scan(&local); err != nil {
		t.Fatal(err)
	}
	if local != 1 {
		t.Fatalf("only the linked punch is imported on the till, got %d", local)
	}
	entries := outboxByType(t, app, store, "attendance_events")
	if len(entries) != 1 {
		t.Fatalf("the second pull has nothing new to report, got %d batches", len(entries))
	}
	var payload branchAttendanceEventsPayload
	if err := json.Unmarshal([]byte(entries[0].PayloadJson), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Events) != 2 {
		t.Fatalf("expected the linked punch and the unlinked one, got %+v", payload.Events)
	}
	skipped := payload.Events[1]
	if skipped.Ref != host+"|d2" || skipped.AttendanceUserID != "U7" || skipped.SalespersonName != "Ava 2" || skipped.Status != skippedAttendanceStatus {
		t.Fatalf("skipped punch = %+v", skipped)
	}
}

// Each pull asks the device for the past week, not just the day: a punch
// made while the till was off is fetched by the next pull.
func TestSyncAttendanceAsksForThePastWeek(t *testing.T) {
	app, _ := setUpTestAttendanceApp(t, "")
	var asked map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&asked)
		json.NewEncoder(w).Encode(map[string]any{"retcode": 0, "data": map[string]any{"item": []any{}}})
	}))
	t.Cleanup(server.Close)
	if err := app.UpdateAttendanceConfig(strings.TrimPrefix(server.URL, "http://"), "", "", true); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SyncAttendance("2026-08-20"); err != nil {
		t.Fatal(err)
	}
	data, _ := asked["data"].(map[string]any)
	if data["TimeStart"] != "2026-08-13 00:00:00" || data["TimeEnd"] != "2026-08-20 23:59:59" {
		t.Fatalf("asked for %v .. %v, want the week up to the day", data["TimeStart"], data["TimeEnd"])
	}
}
