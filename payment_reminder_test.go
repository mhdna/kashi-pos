package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kashi-pos/db/migrations"
	db "kashi-pos/db/sqlc"

	_ "modernc.org/sqlite"
)

func paymentReminderTestApp(t *testing.T) (*App, *db.Store) {
	t.Helper()
	ctx := context.Background()
	database, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "reminder.db")+"?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := migrations.ApplyMigrations(ctx, database, "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO settings (branch_name, api_key, printer_id, printer_size, receipt_printer, screen_port, receipt_width, receipt_height, theme, tax_rate, rounding_mode, rounding_currency, receipt_enabled, sales_inventory_id, receipt_font, receipt_body_font)
		VALUES ('Test', '', '', '80mm', '', '', 80, 297, 'system', 0, 'half_up', 'USD', 0, 0, '', '')`); err != nil {
		t.Fatal(err)
	}
	store := db.NewStore(database)
	return &App{ctx: ctx, store: store, conn: database}, store
}

func sendPaymentReminder(t *testing.T, app *App, raw string) error {
	t.Helper()
	payload, _ := json.Marshal(updateSettingsCommandPayload{PaymentReminder: &raw})
	return app.executeUpdateSettingsCommand(context.Background(), payload)
}

// The user's own case: kashi turns the card on for a branch with its text and
// logo, the till keeps it, shows it in its settings, and kashi turns it off.
func TestPaymentReminderOnAndOffFromCentral(t *testing.T) {
	app, store := paymentReminderTestApp(t)
	if app.paymentReminder().Enabled {
		t.Fatal("a fresh till has the reminder on")
	}
	err := sendPaymentReminder(t, app, `{"enabled":true,"logo":"data:image/png;base64,AAAA","badge":" CANCELLATION WARNING ","title":"VPS hosting","subtitle":"2 months unpaid: $80","message":"Past due since 01/11/2026","lock_seconds":15,"print_delay_seconds":5,"stop_date":"2026-12-20","amount_due_cents":4148}`)
	if err != nil {
		t.Fatal(err)
	}
	got := app.paymentReminder()
	want := PaymentReminder{Enabled: true, Logo: "data:image/png;base64,AAAA", Badge: "CANCELLATION WARNING", Title: "VPS hosting", Subtitle: "2 months unpaid: $80", Message: "Past due since 01/11/2026", LockSeconds: 15, PrintDelaySeconds: 5, StopDate: "2026-12-20", AmountDueCents: 4148}
	if got != want {
		t.Fatalf("stored = %+v", got)
	}
	settings, err := app.GetAppSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings["paymentReminder"] != want {
		t.Fatalf("GetAppSettings paymentReminder = %+v", settings["paymentReminder"])
	}

	// A command that doesn't carry it leaves it on.
	name := "Shop"
	raw, _ := json.Marshal(updateSettingsCommandPayload{MarketName: &name})
	if err := app.executeUpdateSettingsCommand(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	if !app.paymentReminder().Enabled {
		t.Fatal("an unrelated update turned the reminder off")
	}

	// Off, either way kashi says it.
	for _, off := range []string{`{"enabled":false,"title":"VPS hosting"}`, ""} {
		if err := sendPaymentReminder(t, app, `{"enabled":true}`); err != nil {
			t.Fatal(err)
		}
		if err := sendPaymentReminder(t, app, off); err != nil {
			t.Fatal(err)
		}
		if app.paymentReminder().Enabled {
			t.Fatalf("%q left it on", off)
		}
		s, _ := store.GetSettings(context.Background())
		if s.PaymentReminder != "" {
			t.Fatalf("%q stored %q", off, s.PaymentReminder)
		}
	}
}

func TestPaymentReminderRefusesBadInput(t *testing.T) {
	app, _ := paymentReminderTestApp(t)
	if err := sendPaymentReminder(t, app, "not json"); err == nil {
		t.Fatal("bad JSON was taken")
	}
	big := `{"enabled":true,"logo":"data:image/png;base64,` + strings.Repeat("A", paymentReminderMaxLogoBytes) + `"}`
	if err := sendPaymentReminder(t, app, big); err == nil {
		t.Fatal("a huge logo was taken")
	}
	if app.paymentReminder().Enabled {
		t.Fatal("a refused card was stored")
	}
}

func TestNormalizePaymentReminderDefaultsAndLimits(t *testing.T) {
	cases := []struct {
		in         PaymentReminder
		lock, wait int64
	}{
		{PaymentReminder{Enabled: true}, paymentReminderDefaultLock, 0},
		{PaymentReminder{Enabled: true, LockSeconds: -3, PrintDelaySeconds: -1}, paymentReminderDefaultLock, 0},
		{PaymentReminder{Enabled: true, LockSeconds: 1, PrintDelaySeconds: 1}, paymentReminderDefaultLock, 1},
		{PaymentReminder{Enabled: true, LockSeconds: 5}, 13, 0},
		{PaymentReminder{Enabled: true, LockSeconds: 10}, 13, 0},
		{PaymentReminder{Enabled: true, LockSeconds: 15}, 15, 0},
		{PaymentReminder{Enabled: true, AmountDueCents: -100}, paymentReminderDefaultLock, 0},
		{PaymentReminder{Enabled: true, LockSeconds: 999, PrintDelaySeconds: 999}, paymentReminderMaxLock, paymentReminderMaxDelay},
	}
	for _, c := range cases {
		got := normalizePaymentReminder(c.in)
		if got.LockSeconds != c.lock || got.PrintDelaySeconds != c.wait {
			t.Errorf("%+v -> lock %d delay %d, want %d %d", c.in, got.LockSeconds, got.PrintDelaySeconds, c.lock, c.wait)
		}
		if got.AmountDueCents < 0 {
			t.Errorf("%+v kept a negative amount due", c.in)
		}
		if got.Badge == "" || got.Title == "" || got.Message == "" {
			t.Errorf("%+v left a blank text: %+v", c.in, got)
		}
	}
	if parsePaymentReminder(`{"enabled":true}garbage`).Enabled {
		t.Fatal("unreadable stored JSON counts as on")
	}
}

// The receipt waits the card's delay while it is on, and not at all otherwise.
func TestPaymentReminderHoldsTheReceipt(t *testing.T) {
	app, _ := paymentReminderTestApp(t)
	var slept []time.Duration
	old := paymentReminderSleep
	paymentReminderSleep = func(d time.Duration) { slept = append(slept, d) }
	t.Cleanup(func() { paymentReminderSleep = old })

	app.holdReceiptForPaymentReminder()
	if len(slept) != 0 {
		t.Fatalf("off, but slept %v", slept)
	}
	if err := sendPaymentReminder(t, app, `{"enabled":true,"print_delay_seconds":7}`); err != nil {
		t.Fatal(err)
	}
	app.holdReceiptForPaymentReminder()
	if len(slept) != 1 || slept[0] != 7*time.Second {
		t.Fatalf("slept %v, want [7s]", slept)
	}
	if err := sendPaymentReminder(t, app, `{"enabled":true}`); err != nil {
		t.Fatal(err)
	}
	app.holdReceiptForPaymentReminder()
	if len(slept) != 1 {
		t.Fatalf("no delay set, but slept %v", slept)
	}
}

// An unpaid-since date the till can't read is dropped, so the card falls
// back to kashi's subtitle.
func TestPaymentReminderUnpaidSince(t *testing.T) {
	for in, want := range map[string]string{
		"2026-11-02": "2026-11-02", " 2026-11-02 ": "2026-11-02",
		"02/11/2026": "", "2026-02-30": "", "soon": "", "": "",
	} {
		if got := normalizePaymentReminder(PaymentReminder{Enabled: true, UnpaidSince: in}).UnpaidSince; got != want {
			t.Errorf("unpaid since %q -> %q, want %q", in, got, want)
		}
	}
	app, _ := paymentReminderTestApp(t)
	if err := sendPaymentReminder(t, app, `{"enabled":true,"title":"VPS","unpaid_since":"2026-11-02"}`); err != nil {
		t.Fatal(err)
	}
	if got := app.paymentReminder().UnpaidSince; got != "2026-11-02" {
		t.Fatalf("stored unpaid_since = %q", got)
	}
}

// A stop date the till can't read is dropped rather than shown wrong.
func TestPaymentReminderStopDate(t *testing.T) {
	for in, want := range map[string]string{
		"2027-01-15": "2027-01-15", " 2027-01-15 ": "2027-01-15",
		"15/01/2027": "", "2027-13-01": "", "soon": "", "": "",
	} {
		if got := normalizePaymentReminder(PaymentReminder{Enabled: true, StopDate: in}).StopDate; got != want {
			t.Errorf("stop date %q -> %q, want %q", in, got, want)
		}
	}
}
