package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func mergeCommand(t *testing.T, app *App, localID, salespersonID int64) error {
	t.Helper()
	payload, _ := json.Marshal(mergeSalespersonPayload{LocalID: localID, SalespersonID: salespersonID})
	return app.executeCommand(app.ctx, branchCommand{Type: "merge_salesperson", Payload: payload})
}

// The TB case: the till's own "Ahmad Robaie" (no attendance ID, so the
// automatic merge can't pair it) is merged from kashi into "Ahmad Manager".
func TestMergeSalespersonCommandFoldsTillOnlyRecordIntoKashis(t *testing.T) {
	r := newMergeRig(t)
	kept := r.person("kept", "Ahmad Manager", "101", 7)
	local := r.person("local", "Ahmad Robaie", "", 0)
	other := r.person("other", "Elena Aboud", "", 0)

	sales := []int64{r.sale(), r.sale()}
	otherSale := r.sale()
	for _, s := range sales {
		if _, err := r.app.conn.Exec(`UPDATE invoices SET salesperson_id = ? WHERE id = ?`, local, s); err != nil {
			t.Fatal(err)
		}
		if _, err := r.app.conn.Exec(`UPDATE invoice_products SET salesperson_id = ? WHERE invoice_id = ?`, local, s); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.app.conn.Exec(`UPDATE invoices SET salesperson_id = ? WHERE id = ?`, other, otherSale); err != nil {
		t.Fatal(err)
	}
	r.punch(local, "Ahmad Robaie", "", "manual-1", "2026-12-11", "09:00:00")
	if _, err := r.app.conn.Exec(`INSERT INTO attendance_change_requests (salesperson_id, attendance_date, requested_time, note, status, created_at)
		VALUES (?, '2026-12-11', '09:00', 'late', 'pending', '2026-12-11T09:10:00Z')`, local); err != nil {
		t.Fatal(err)
	}
	if _, err := r.app.conn.Exec(`UPDATE shifts SET closed_by_salesperson_id = ?`, local); err != nil {
		t.Fatal(err)
	}
	if _, err := r.app.conn.Exec(`UPDATE settings SET salesperson_ids_reported_at = '2026-12-01T00:00:00Z'`); err != nil {
		t.Fatal(err)
	}

	// The report lists both till-only records with their sales.
	report := r.app.tillOnlyStaffForReport(r.app.ctx)
	if len(report) != 2 || report[0].Name != "Ahmad Robaie" || report[0].Sales != 2 || report[1].Name != "Elena Aboud" || report[1].Sales != 1 {
		t.Fatalf("till-only report = %+v", report)
	}

	if err := mergeCommand(t, r.app, local, 7); err != nil {
		t.Fatal(err)
	}
	if r.count(`SELECT COUNT(*) FROM invoices WHERE salesperson_id = ?`, kept) != 2 {
		t.Fatal("the sales did not move to Ahmad Manager")
	}
	if r.count(`SELECT COUNT(*) FROM invoice_products WHERE salesperson_id = ?`, local) != 0 {
		t.Fatal("a sale line still points at Ahmad Robaie")
	}
	if r.count(`SELECT COUNT(*) FROM invoices WHERE id = ? AND salesperson_id = ?`, otherSale, other) != 1 {
		t.Fatal("another person's sale moved")
	}
	if r.count(`SELECT COUNT(*) FROM salesperson_attendance_events WHERE salesperson_id = ? AND salesperson_name = 'Ahmad Manager'`, kept) != 1 {
		t.Fatal("the punch did not move")
	}
	if r.count(`SELECT COUNT(*) FROM attendance_change_requests WHERE salesperson_id = ?`, kept) != 1 {
		t.Fatal("the request did not move")
	}
	if r.count(`SELECT COUNT(*) FROM shifts WHERE closed_by_salesperson_id = ?`, local) != 0 {
		t.Fatal("a shift is still closed by Ahmad Robaie")
	}
	if r.count(`SELECT COUNT(*) FROM salespersons WHERE id = ?`, local) != 0 {
		t.Fatal("Ahmad Robaie is still listed")
	}
	if r.count(`SELECT COUNT(*) FROM settings WHERE salesperson_ids_reported_at IS NULL`) != 1 {
		t.Fatal("past sales' salesperson ids won't be reported to kashi again")
	}
	report = r.app.tillOnlyStaffForReport(r.app.ctx)
	if len(report) != 1 || report[0].ID != other {
		t.Fatalf("after the merge the report = %+v", report)
	}

	// Sent twice (kashi retries): a clear answer, nothing changes.
	if err := mergeCommand(t, r.app, local, 7); err == nil || !strings.Contains(err.Error(), "already merged") {
		t.Fatalf("second merge: %v", err)
	}
	if r.count(`SELECT COUNT(*) FROM invoices WHERE salesperson_id = ?`, kept) != 2 {
		t.Fatal("the second merge changed the sales")
	}
}

func TestMergeSalespersonCommandRefusals(t *testing.T) {
	r := newMergeRig(t)
	kashiOne := r.person("k1", "Ahmad Manager", "101", 7)
	r.person("k2", "Hawraa Yassine", "6", 8)
	local := r.person("local", "Lama D", "", 0)
	sale := r.sale()
	if _, err := r.app.conn.Exec(`UPDATE invoices SET salesperson_id = ? WHERE id = ?`, local, sale); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name          string
		local, remote int64
		want          string
	}{
		{"kashi's own record can't be folded away", kashiOne, 8, "comes from kashi"},
		{"a kashi id the till doesn't have yet", local, 99, "hasn't reached this till"},
		{"no such till record", 9999, 7, "already merged"},
		{"missing ids", 0, 7, "needs local_id"},
		{"missing target", local, 0, "needs local_id"},
	}
	for _, c := range cases {
		err := mergeCommand(t, r.app, c.local, c.remote)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	if r.count(`SELECT COUNT(*) FROM invoices WHERE id = ? AND salesperson_id = ?`, sale, local) != 1 {
		t.Fatal("a refused merge moved the sale")
	}
	if r.count(`SELECT COUNT(*) FROM salespersons`) != 3 {
		t.Fatal("a refused merge removed someone")
	}
}
