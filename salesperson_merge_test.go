package main

import (
	"encoding/json"
	"testing"
)

// mergeRig is a till with a sale to hang a salesperson on.
type mergeRig struct {
	t    *testing.T
	app  *App
	sp   map[string]int64
	sale func() int64
}

func newMergeRig(t *testing.T) *mergeRig {
	t.Helper()
	app, cashbox, _, database := setupQuoteTestApp(t, 0, "half_up", "USD")
	t.Cleanup(func() { database.Close() })
	if app.conn == nil {
		app.conn = database
	}
	items := cartJSON(1)
	quote, err := app.QuoteInvoiceTotal(items, 0)
	if err != nil {
		t.Fatal(err)
	}
	payments, _ := json.Marshal([]checkoutPayment{{AccountID: cashbox.ID, AmountCents: quote.GrandTotalCents}})
	r := &mergeRig{t: t, app: app, sp: map[string]int64{}}
	r.sale = func() int64 {
		t.Helper()
		res, err := app.salesInvoiceTx(SalesInvoiceParams{ItemsJSON: items, PaymentsJSON: string(payments)})
		if err != nil {
			t.Fatal(err)
		}
		return res.InvoiceID
	}
	return r
}

// person adds a staff record; remoteID 0 is one the till made itself.
func (r *mergeRig) person(key, name, attendanceID string, remoteID int64) int64 {
	r.t.Helper()
	var remote any
	if remoteID > 0 {
		remote = remoteID
	}
	res, err := r.app.conn.Exec(`INSERT INTO salespersons (full_name, attendance_user_id, remote_id, is_active) VALUES (?, ?, ?, 1)`, name, attendanceID, remote)
	if err != nil {
		r.t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	r.sp[key] = id
	return id
}

func (r *mergeRig) punch(salespersonID int64, name, attendanceID, eventID, date, at string) {
	r.t.Helper()
	if _, err := r.app.conn.Exec(`INSERT INTO salesperson_attendance_events
		(device_id, event_id, salesperson_id, attendance_user_id, salesperson_name, event_date, event_time, event_at, type, status)
		VALUES ('192.168.0.110', ?, ?, ?, ?, ?, ?, ?, 'Face', 'Success')`, eventID, salespersonID, attendanceID, name, date, at, date+" "+at); err != nil {
		r.t.Fatal(err)
	}
}

func (r *mergeRig) count(query string, args ...any) int {
	r.t.Helper()
	var n int
	if err := r.app.conn.QueryRow(query, args...).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func (r *mergeRig) merge() int {
	r.t.Helper()
	n, err := r.app.mergeDuplicateSalespersons(r.app.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	return n
}

// The Centro case: kashi's "Lama D." and the till's own "Lama D", both
// attendance ID 111, showed as two people on the Attendance page.
func TestMergeDuplicateSalespersonLamaShowsOnce(t *testing.T) {
	r := newMergeRig(t)
	kept := r.person("kept", "Lama D.", "111", 11)
	local := r.person("local", "Lama D", "111", 0)
	other := r.person("other", "Roula Khalefe", "205", 40)

	r.punch(kept, "Lama D.", "111", "16872", "2026-12-11", "13:23:48")
	r.punch(local, "Lama D", "111", "manual-53", "2026-12-11", "13:11:00")
	r.punch(other, "Roula Khalefe", "205", "16880", "2026-12-11", "14:00:00")
	if _, err := r.app.conn.Exec(`INSERT INTO attendance_change_requests (salesperson_id, attendance_date, requested_time, note, status, created_at)
		VALUES (?, '2026-12-11', '13:11', 'forgot', 'approved', '2026-12-11T13:50:00Z')`, local); err != nil {
		t.Fatal(err)
	}
	sale := r.sale()
	if _, err := r.app.conn.Exec(`UPDATE invoices SET salesperson_id = ? WHERE id = ?`, local, sale); err != nil {
		t.Fatal(err)
	}
	if _, err := r.app.conn.Exec(`UPDATE invoice_products SET salesperson_id = ? WHERE invoice_id = ?`, local, sale); err != nil {
		t.Fatal(err)
	}
	if _, err := r.app.conn.Exec(`INSERT INTO attendance_machine_staff (salesperson_id, pushed) VALUES (?, '111|Lama D|')`, local); err != nil {
		t.Fatal(err)
	}

	if n := r.merge(); n != 1 {
		t.Fatalf("merged %d, want 1", n)
	}

	events, err := r.app.ListAttendance("2026-12-11")
	if err != nil {
		t.Fatal(err)
	}
	people := map[any]int{}
	for _, e := range events {
		people[e["employeeId"]]++
		if e["userId"] == "111" && (e["employeeId"] != kept || e["employeeName"] != "Lama D.") {
			t.Fatalf("Lama's punch not on kashi's record: %v", e)
		}
	}
	if len(events) != 3 || people[kept] != 2 || people[other] != 1 || len(people) != 2 {
		t.Fatalf("punches by person = %v (%d events)", people, len(events))
	}
	if r.count(`SELECT COUNT(*) FROM attendance_change_requests WHERE salesperson_id = ?`, kept) != 1 {
		t.Fatal("the approved request did not move")
	}
	if r.count(`SELECT COUNT(*) FROM invoices WHERE id = ? AND salesperson_id = ?`, sale, kept) != 1 {
		t.Fatal("the sale's salesperson did not move")
	}
	if r.count(`SELECT COUNT(*) FROM invoice_products WHERE invoice_id = ? AND salesperson_id <> ?`, sale, kept) != 0 {
		t.Fatal("a sale line still points at the duplicate")
	}
	if r.count(`SELECT COUNT(*) FROM attendance_machine_staff WHERE salesperson_id = ?`, local) != 0 {
		t.Fatal("the duplicate is still pushed to the machine")
	}
	// Kept, switched off, no attendance ID: nothing deleted.
	if r.count(`SELECT COUNT(*) FROM salespersons WHERE id = ? AND is_active = 0 AND attendance_user_id = ''`, local) != 1 {
		t.Fatal("the duplicate record should stay, off and without an attendance ID")
	}
	if r.count(`SELECT COUNT(*) FROM salespersons WHERE id IN (?, ?) AND is_active = 1`, kept, other) != 2 {
		t.Fatal("a real record was switched off")
	}
	// A second run finds nothing more to do.
	if n := r.merge(); n != 0 {
		t.Fatalf("second run merged %d", n)
	}
}

// What must not be merged: two kashi records on one ID (no telling which is
// right), a till-only record with no ID or an ID kashi doesn't have, and
// two till-only records with no kashi record.
func TestMergeDuplicateSalespersonLeavesTheRestAlone(t *testing.T) {
	r := newMergeRig(t)
	a := r.person("a", "Ahmad Robai", "101", 21)
	b := r.person("b", "Ahmad Robaie", "101", 22)
	local101 := r.person("l101", "Ahmad", "101", 0)
	noID := r.person("noid", "Helper", "", 0)
	onlyLocal := r.person("onlylocal", "New Girl", "300", 0)
	onlyLocal2 := r.person("onlylocal2", "New Girl 2", "300", 0)
	r.punch(local101, "Ahmad", "101", "1", "2026-12-11", "09:00:00")

	if n := r.merge(); n != 0 {
		t.Fatalf("merged %d, want 0", n)
	}
	for _, id := range []int64{a, b, local101, noID, onlyLocal, onlyLocal2} {
		if r.count(`SELECT COUNT(*) FROM salespersons WHERE id = ? AND is_active = 1`, id) != 1 {
			t.Fatalf("record %d was changed", id)
		}
	}
	if r.count(`SELECT COUNT(*) FROM salesperson_attendance_events WHERE salesperson_id = ?`, local101) != 1 {
		t.Fatal("a punch moved on an ambiguous ID")
	}
}

// Several people at once, each folded into their own kashi record.
func TestMergeDuplicateSalespersonManyPeople(t *testing.T) {
	r := newMergeRig(t)
	pairs := map[string][2]string{"103": {"Fatima D.", "Fatima Dor"}, "106": {"Elena Abboud", "Elena Aboud"}, "204": {"Mariam", "Mariam Maatouk"}}
	keptIDs := map[string]int64{}
	i := int64(1)
	for id, names := range pairs {
		keptIDs[id] = r.person("k"+id, names[0], id, 100+i)
		local := r.person("l"+id, names[1], id, 0)
		for j := 0; j < 3; j++ {
			r.punch(local, names[1], id, id+"-"+string(rune('a'+j)), "2026-12-10", "10:0"+string(rune('0'+j))+":00")
		}
		i++
	}
	if n := r.merge(); n != 3 {
		t.Fatalf("merged %d, want 3", n)
	}
	for id, kept := range keptIDs {
		if r.count(`SELECT COUNT(*) FROM salesperson_attendance_events WHERE attendance_user_id = ? AND salesperson_id = ? AND salesperson_name = ?`, id, kept, pairs[id][0]) != 3 {
			t.Fatalf("ID %s: punches not all on %s", id, pairs[id][0])
		}
	}
	if r.count(`SELECT COUNT(*) FROM salespersons WHERE remote_id IS NULL AND is_active = 1`) != 0 {
		t.Fatal("a duplicate stayed active")
	}
}
