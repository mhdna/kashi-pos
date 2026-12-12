package main

import (
	"fmt"
	"math/rand"
	"sort"
	"testing"

	db "kashi-pos/db/sqlc"
)

func checkoutCouponNames(t *testing.T, app *App) []string {
	t.Helper()
	types, err := app.ListCheckoutCouponTypes()
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(types))
	for i, ct := range types {
		names[i] = ct["name"].(string)
	}
	return names
}

func createLocalCouponType(t *testing.T, app *App, name string, active int64) {
	t.Helper()
	if _, err := app.store.CreateCouponType(app.ctx, db.CreateCouponTypeParams{
		Name: name, ValueCents: 5000, CurrencyCode: "USD", IsActive: active,
	}); err != nil {
		t.Fatal(err)
	}
}

func applyCentralCouponType(t *testing.T, app *App, ct syncedCouponType) {
	t.Helper()
	if err := applySyncedCouponType(app.ctx, app.store.Queries, ct); err != nil {
		t.Fatal(err)
	}
}

// The user's case: the till has its own coupon types (Imded 50$, ...) but
// central has none, so the Coupon dialog must find nothing.
func TestCheckoutCouponTypesSkipTillMadeTypes(t *testing.T) {
	app, database := newProductTestApp(t)
	defer database.Close()

	if got := checkoutCouponNames(t, app); len(got) != 0 {
		t.Fatalf("empty till offers %v", got)
	}
	for _, name := range []string{"Imded 50$", "Imded 60$", "Summer 100$+"} {
		createLocalCouponType(t, app, name, 1)
	}
	if got := checkoutCouponNames(t, app); len(got) != 0 {
		t.Fatalf("till-made types offered at checkout: %v", got)
	}
	// Settings still lists them, so nothing is lost.
	all, err := app.ListCouponTypes()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("settings lists %d types, want 3", len(all))
	}
}

func TestCheckoutCouponTypesFollowCentral(t *testing.T) {
	app, database := newProductTestApp(t)
	defer database.Close()

	createLocalCouponType(t, app, "Local", 1)
	gift := syncedCouponType{ID: 7, Name: "Gift 50", ValueCents: 5000, CurrencyCode: "USD", IsActive: true}
	applyCentralCouponType(t, app, gift)
	if got := checkoutCouponNames(t, app); fmt.Sprint(got) != "[Gift 50]" {
		t.Fatalf("got %v, want [Gift 50]", got)
	}

	// kashi turns it off: the next pull makes the dialog empty.
	gift.IsActive = false
	applyCentralCouponType(t, app, gift)
	if got := checkoutCouponNames(t, app); len(got) != 0 {
		t.Fatalf("inactive central type still offered: %v", got)
	}
	// Pulling the same thing again changes nothing.
	applyCentralCouponType(t, app, gift)
	if got := checkoutCouponNames(t, app); len(got) != 0 {
		t.Fatalf("repeat pull offers %v", got)
	}
	// And back on.
	gift.IsActive = true
	applyCentralCouponType(t, app, gift)
	if got := checkoutCouponNames(t, app); fmt.Sprint(got) != "[Gift 50]" {
		t.Fatalf("got %v after turning back on", got)
	}
}

// Any mix of till-made and central, active and inactive types: the dialog
// offers exactly the active central ones, sorted by name.
func TestCheckoutCouponTypesRandomMix(t *testing.T) {
	app, database := newProductTestApp(t)
	defer database.Close()
	rng := rand.New(rand.NewSource(42))
	for run := 0; run < 300; run++ {
		if _, err := database.Exec("DELETE FROM coupon_types"); err != nil {
			t.Fatal(err)
		}
		var want []string
		n := rng.Intn(8)
		for i := 0; i < n; i++ {
			name := fmt.Sprintf("T%d-%d", run, rng.Intn(1_000_000)*10+i)
			active := rng.Intn(2) == 1
			if rng.Intn(2) == 0 {
				createLocalCouponType(t, app, name, boolToInt64(active))
				continue
			}
			applyCentralCouponType(t, app, syncedCouponType{ID: int64(i + 1), Name: name, ValueCents: 1000, CurrencyCode: "USD", IsActive: active})
			if active {
				want = append(want, name)
			}
		}
		sort.Strings(want)
		got := checkoutCouponNames(t, app)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("run %d: got %v, want %v", run, got, want)
		}
	}
}
