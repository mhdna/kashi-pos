package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
)

// A till that sold before it was linked to kashi has staff records of its own
// (no remote_id), often the same people kashi sends under another spelling
// ("Elena Aboud" next to kashi's "Elena Abboud"). The till reports them to
// kashi (tillOnlyStaffForReport) and an admin merges each one into a kashi
// salesperson from kashi's Staff dialog, which sends merge_salesperson here.

// tillOnlyStaffReport is one till-only staff record, for kashi's merge list.
type tillOnlyStaffReport struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Sales int64  `json:"sales"`
}

// tillOnlyStaffForReport lists the till's own staff records, with how many
// sales each has, for the settings report.
func (a *App) tillOnlyStaffForReport(ctx context.Context) []tillOnlyStaffReport {
	if a.conn == nil {
		return nil
	}
	rows, err := a.conn.QueryContext(ctx, `
		SELECT s.id, s.full_name, (SELECT COUNT(*) FROM invoices i WHERE i.salesperson_id = s.id)
		FROM salespersons s
		WHERE s.remote_id IS NULL
		ORDER BY s.full_name, s.id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []tillOnlyStaffReport
	for rows.Next() {
		var r tillOnlyStaffReport
		if rows.Scan(&r.ID, &r.Name, &r.Sales) == nil {
			out = append(out, r)
		}
	}
	return out
}

type mergeSalespersonPayload struct {
	// The till's own record to fold in (tillOnlyStaffReport.ID).
	LocalID int64 `json:"local_id"`
	// Kashi's salesperson id to fold it into.
	SalespersonID int64 `json:"salesperson_id"`
}

// executeMergeSalespersonCommand moves everything of a till-only staff record
// onto kashi's salesperson and removes the record, in one transaction. It
// then has the till report its past sales' salesperson ids again, so kashi's
// sales reports count those sales under the kashi salesperson too.
func (a *App) executeMergeSalespersonCommand(ctx context.Context, payload json.RawMessage) error {
	if a.store == nil || a.conn == nil {
		return fmt.Errorf("database not initialized")
	}
	var p mergeSalespersonPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("decode merge_salesperson payload: %w", err)
	}
	if p.LocalID <= 0 || p.SalespersonID <= 0 {
		return errors.New("merge_salesperson needs local_id and salesperson_id")
	}
	tx, err := a.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var fromName string
	var fromRemote sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT full_name, remote_id FROM salespersons WHERE id = ?`, p.LocalID).Scan(&fromName, &fromRemote)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("this till has no staff record %d (already merged?)", p.LocalID)
	}
	if err != nil {
		return err
	}
	if fromRemote.Valid {
		return fmt.Errorf("%s comes from kashi; only a till's own staff can be merged", fromName)
	}
	var toID int64
	var toName string
	err = tx.QueryRowContext(ctx, `SELECT id, full_name FROM salespersons WHERE remote_id = ?`, p.SalespersonID).Scan(&toID, &toName)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("kashi's salesperson %d hasn't reached this till yet; try again after it syncs", p.SalespersonID)
	}
	if err != nil {
		return err
	}
	if err := moveSalespersonRecords(ctx, tx, p.LocalID, toID, toName); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM salespersons WHERE id = ?`, p.LocalID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE settings SET salesperson_ids_reported_at = NULL`); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	log.Printf("staff: merged till-only %s (%d) into %s (%d) from kashi", fromName, p.LocalID, toName, toID)
	a.kickSyncWorker()
	return nil
}
