package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
)

// A till that made its own staff record before kashi sent the same person
// (Centro's "Lama D" next to kashi's "Lama D.") kept both: kashi's record is
// adopted only by exact name. Both carry the person's machine number, so
// punches land on one and approved requests on the other, and the Attendance
// page shows the person twice.
//
// mergeDuplicateSalespersons folds every till-only record (no remote_id) into
// the one kashi record with the same attendance ID: its punches, requests,
// audit rows, sales and shift closings move over, its machine bookkeeping is
// dropped, and the record itself is kept but switched off with no attendance
// ID, so nothing is deleted. An attendance ID that two kashi records share is
// left alone: there is no telling which one is right.
//
// It returns how many records were folded.
func (a *App) mergeDuplicateSalespersons(ctx context.Context) (int, error) {
	if a.conn == nil {
		return 0, nil
	}
	tx, err := a.conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `
		SELECT local.id, kept.id, kept.full_name
		FROM salespersons local
		JOIN salespersons kept
		  ON kept.attendance_user_id = local.attendance_user_id AND kept.remote_id IS NOT NULL
		WHERE local.remote_id IS NULL
		  AND TRIM(local.attendance_user_id) <> ''
		  AND (SELECT COUNT(*) FROM salespersons k2
		       WHERE k2.attendance_user_id = local.attendance_user_id AND k2.remote_id IS NOT NULL) = 1
		ORDER BY local.id`)
	if err != nil {
		return 0, err
	}
	type pair struct {
		from, to int64
		name     string
	}
	var pairs []pair
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.from, &p.to, &p.name); err != nil {
			rows.Close()
			return 0, err
		}
		pairs = append(pairs, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	for _, p := range pairs {
		if err := moveSalespersonRecords(ctx, tx, p.from, p.to, p.name); err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE salespersons SET is_active = 0, attendance_user_id = '' WHERE id = ?`, p.from); err != nil {
			return 0, fmt.Errorf("merge salesperson %d into %d: %w", p.from, p.to, err)
		}
		log.Printf("staff: merged till-only record %d into %s (%d), same attendance ID", p.from, p.name, p.to)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(pairs), nil
}

// moveSalespersonRecords hands everything that points at salesperson from
// (punches, requests, audit rows, sales, shift closings) to salesperson to,
// and drops from's machine bookkeeping.
func moveSalespersonRecords(ctx context.Context, tx *sql.Tx, from, to int64, toName string) error {
	moves := []string{
		`UPDATE salesperson_attendance_events SET salesperson_id = ?2, salesperson_name = ?3 WHERE salesperson_id = ?1`,
		`UPDATE attendance_change_requests SET salesperson_id = ?2 WHERE salesperson_id = ?1`,
		`UPDATE attendance_event_audit SET salesperson_id = ?2 WHERE salesperson_id = ?1`,
		`UPDATE invoices SET salesperson_id = ?2 WHERE salesperson_id = ?1`,
		`UPDATE invoice_products SET salesperson_id = ?2 WHERE salesperson_id = ?1`,
		`UPDATE shifts SET closed_by_salesperson_id = ?2 WHERE closed_by_salesperson_id = ?1`,
		`DELETE FROM attendance_machine_staff WHERE salesperson_id = ?1`,
	}
	for _, m := range moves {
		if _, err := tx.ExecContext(ctx, m, from, to, toName); err != nil {
			return fmt.Errorf("merge salesperson %d into %d: %w", from, to, err)
		}
	}
	return nil
}

// mergeDuplicateSalespersonsLogged runs the merge where a failure must not
// stop anything else (startup, a staff pull).
func (a *App) mergeDuplicateSalespersonsLogged(ctx context.Context) int {
	n, err := a.mergeDuplicateSalespersons(ctx)
	if err != nil && err != sql.ErrNoRows {
		log.Printf("staff: merge duplicates: %v", err)
	}
	return n
}
