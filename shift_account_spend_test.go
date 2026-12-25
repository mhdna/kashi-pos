package main

import (
	"encoding/json"
	"math/rand"
	"os"
	"testing"

	db "kashi-pos/db/sqlc"
)

// spendShop is a shift with the accounts a till has, each opened with the
// income given (USD cents).
type spendShop struct {
	balanceSwapFixture
	t     *testing.T
	ids   map[string]int64
	codes map[string]string
}

func newSpendShop(t *testing.T, cash int64) *spendShop {
	t.Helper()
	fixture := newBalanceSwapFixture(t, cash)
	shop := &spendShop{balanceSwapFixture: fixture, t: t, ids: map[string]int64{"Cash": fixture.sourceID}, codes: map[string]string{"Cash": "USD"}}
	for _, account := range []struct{ name, code string }{{"Cash LL", "LBP"}, {"Visa", "USD"}, {"Whish", "USD"}} {
		created, err := fixture.app.store.CreateCashboxAccount(fixture.app.ctx, db.CreateCashboxAccountParams{Name: account.name, CurrencyCode: account.code})
		if err != nil {
			t.Fatal(err)
		}
		shop.ids[account.name] = created.ID
		shop.codes[account.name] = account.code
	}
	return shop
}

// income books cents into an account through an invoice payment.
func (s *spendShop) income(account string, cents int64) {
	s.t.Helper()
	if _, err := s.database.Exec(`INSERT INTO invoice_payments (invoice_id, cashbox_id, amount) SELECT id, ?, ? FROM invoices WHERE true LIMIT 1 ON CONFLICT (invoice_id, cashbox_id) DO UPDATE SET amount = amount + excluded.amount`, s.ids[account], cents); err != nil {
		s.t.Fatal(err)
	}
}

// noSales leaves the shift with no income at all.
func (s *spendShop) noSales() {
	s.t.Helper()
	for _, q := range []string{`DELETE FROM invoice_payments`, `UPDATE invoices SET grand_total = 0, shift_id = shift_id + 1000`} {
		if _, err := s.database.Exec(`PRAGMA foreign_keys = OFF; ` + q); err != nil {
			s.t.Fatal(err)
		}
	}
}

func (s *spendShop) openWith(usdCents, lbp int64) {
	s.t.Helper()
	if _, err := s.database.Exec(`UPDATE shifts SET opening_float_usd = ?, opening_float_lbp = ? WHERE id = ?`, usdCents, lbp, s.shiftID); err != nil {
		s.t.Fatal(err)
	}
}

// leftIsExpected: on both lists, what an account says is left is what closing
// expects to count in it.
func (s *spendShop) leftIsExpected() {
	s.t.Helper()
	usd, lbp, visa, whish, err := s.app.computeExpectedShiftTotals(s.shiftID)
	if err != nil {
		s.t.Fatal(err)
	}
	balances, err := s.app.ListShiftBalances(s.shiftID)
	if err != nil {
		s.t.Fatal(err)
	}
	income, err := s.app.GetCurrentShiftIncomeByAccount()
	if err != nil {
		s.t.Fatal(err)
	}
	for account, want := range map[string]int64{"Cash": usd, "Cash LL": lbp * 100, "Visa": visa, "Whish": whish} {
		for list, rows := range map[string][]map[string]any{"close": balances, "Balance": income} {
			row := findAccountRow(rows, s.ids[account])
			if row == nil || row["leftAmount"] == nil {
				continue
			}
			if got := databaseInt64(row["leftAmount"]); got != want {
				s.t.Fatalf("%s: %s left %d, closing expects %d", list, account, got, want)
			}
		}
	}
}

func (s *spendShop) expense(account string, amount int64) map[string]any {
	s.t.Helper()
	e, err := s.app.CreateExpense("Tape", "", amount, s.codes[account], s.ids[account], false)
	if err != nil {
		s.t.Fatal(err)
	}
	return e
}

func (s *spendShop) loan(account string, amount int64) {
	s.t.Helper()
	if _, err := s.app.CreateLoan("Advance", "Staff", amount, s.codes[account], s.ids[account]); err != nil {
		s.t.Fatal(err)
	}
}

func (s *spendShop) row(account string) map[string]any {
	s.t.Helper()
	rows, err := s.app.ListShiftBalances(s.shiftID)
	if err != nil {
		s.t.Fatal(err)
	}
	return findAccountRow(rows, s.ids[account])
}

func findAccountRow(rows []map[string]any, id int64) map[string]any {
	for _, row := range rows {
		if row["accountId"] == id {
			return row
		}
	}
	return nil
}

func (s *spendShop) want(account string, balance, spentCents, spentAmount, leftAmount int64) {
	s.t.Helper()
	row := s.row(account)
	if row == nil {
		s.t.Fatalf("%s: no row", account)
	}
	got := [4]int64{databaseInt64(row["balance"]), databaseInt64(row["spentCents"]), databaseInt64(row["spentAmount"]), databaseInt64(row["leftAmount"])}
	if got != [4]int64{balance, spentCents, spentAmount, leftAmount} {
		s.t.Fatalf("%s = balance, spent cents, spent, left %v, want %v", account, got, [4]int64{balance, spentCents, spentAmount, leftAmount})
	}
}

// The reported case: $250 in Cash, $20 spent from it. The account says $230
// is left, on both lists, and it is what closing expects to count.
func TestAccountShowsWhatWasSpentFromIt(t *testing.T) {
	shop := newSpendShop(t, 25000)
	shop.expense("Cash", 2000)
	shop.want("Cash", 25000, 2000, 2000, 23000)

	income, err := shop.app.GetCurrentShiftIncomeByAccount()
	if err != nil {
		t.Fatal(err)
	}
	row := findAccountRow(income, shop.ids["Cash"])
	if databaseInt64(row["total"]) != 25000 || databaseInt64(row["leftAmount"]) != 23000 {
		t.Fatalf("income row = %v, want 25000 in and 23000 left", row)
	}
	expected, _, _, _, err := shop.app.computeExpectedShiftTotals(shop.shiftID)
	if err != nil {
		t.Fatal(err)
	}
	if expected != 23000 {
		t.Fatalf("expected USD = %d, want 23000 (taken off once)", expected)
	}
}

func TestAccountSpendEdges(t *testing.T) {
	t.Run("nothing spent leaves the row as it was", func(t *testing.T) {
		shop := newSpendShop(t, 25000)
		for _, key := range []string{"spentCents", "spentAmount", "leftAmount"} {
			if _, ok := shop.row("Cash")[key]; ok {
				t.Fatalf("%s set with nothing spent", key)
			}
		}
	})
	t.Run("expenses and loans add up, each on its own account", func(t *testing.T) {
		shop := newSpendShop(t, 25000)
		shop.income("Whish", 10000)
		shop.expense("Cash", 2000)
		shop.loan("Cash", 550)
		shop.loan("Whish", 4000)
		shop.want("Cash", 25000, 2550, 2550, 22450)
		shop.want("Whish", 10000, 4000, 4000, 6000)
	})
	t.Run("an account only spent from still shows, below zero", func(t *testing.T) {
		shop := newSpendShop(t, 25000)
		shop.expense("Whish", 1500)
		shop.want("Whish", 0, 1500, 1500, -1500)
		if shop.row("Whish")["accountName"] != "Whish" {
			t.Fatalf("row = %v", shop.row("Whish"))
		}
	})
	t.Run("LL comes off in LL, with no conversion error", func(t *testing.T) {
		shop := newSpendShop(t, 25000)
		shop.income("Cash LL", 1117)
		in := databaseInt64(shop.row("Cash LL")["balance"])
		shop.expense("Cash LL", 200_000_00)
		row := shop.row("Cash LL")
		_, expectedLBP, _, _, err := shop.app.computeExpectedShiftTotals(shop.shiftID)
		if err != nil {
			t.Fatal(err)
		}
		if databaseInt64(row["balance"]) != in || databaseInt64(row["spentAmount"]) != 200_000_00 || databaseInt64(row["leftAmount"]) != expectedLBP*100 {
			t.Fatalf("Cash LL = %v, want %d LL left like closing expects", row, expectedLBP)
		}
	})
	t.Run("cancelled and paid by central don't count", func(t *testing.T) {
		shop := newSpendShop(t, 25000)
		cancelled := shop.expense("Cash", 2000)
		if _, err := shop.database.Exec(`UPDATE expenses SET cancelled_at = '2026-12-22 10:00:00' WHERE id = ?`, cancelled["id"]); err != nil {
			t.Fatal(err)
		}
		if _, err := shop.app.CreateExpense("Rent", "", 9000, "USD", shop.ids["Cash"], true); err != nil {
			t.Fatal(err)
		}
		if _, ok := shop.row("Cash")["spentCents"]; ok {
			t.Fatalf("row = %v, want nothing spent", shop.row("Cash"))
		}
	})
	t.Run("the opening cash is in what is left", func(t *testing.T) {
		shop := newSpendShop(t, 25000)
		if _, err := shop.database.Exec(`UPDATE shifts SET opening_float_usd = 5000 WHERE id = ?`, shop.shiftID); err != nil {
			t.Fatal(err)
		}
		shop.expense("Cash", 2000)
		shop.want("Cash", 30000, 2000, 2000, 28000)
	})
	t.Run("the opening cash counts before the first sale", func(t *testing.T) {
		shop := newSpendShop(t, 25000)
		shop.noSales()
		shop.openWith(10000, 900_000)
		shop.expense("Cash", 500)
		shop.expense("Cash LL", 100_000_00)
		shop.want("Cash", 10000, 500, 500, 9500)
		shop.leftIsExpected()
		if got := databaseInt64(shop.row("Cash LL")["leftAmount"]); got != 800_000_00 {
			t.Fatalf("Cash LL left = %d, want LL 800,000", got)
		}
	})
	t.Run("the opening cash is given once, and only to cash", func(t *testing.T) {
		shop := newSpendShop(t, 25000)
		shop.openWith(10000, 0)
		shop.expense("Whish", 700)
		shop.expense("Cash", 500)
		shop.want("Whish", 0, 700, 700, -700)
		shop.want("Cash", 35000, 500, 500, 34500)
		shop.leftIsExpected()
	})
	t.Run("opening cash that isn't counted at close stays out", func(t *testing.T) {
		shop := newSpendShop(t, 25000)
		shop.noSales()
		shop.openWith(10000, 0)
		if err := shop.app.store.SetFeatureFlag(shop.app.ctx, db.SetFeatureFlagParams{Key: countOpeningCashOnCloseFlag, Enabled: 0}); err != nil {
			t.Fatal(err)
		}
		shop.expense("Cash", 500)
		shop.want("Cash", 0, 500, 500, -500)
		shop.leftIsExpected()
	})
	t.Run("after midnight, left is still what is in the drawer", func(t *testing.T) {
		shop := newSpendShop(t, 25000)
		shop.openWith(10000, 0)
		shop.expense("Cash", 2000)
		if _, err := shop.database.Exec(`UPDATE invoices SET created_at = datetime(created_at, '-1 day')`); err != nil {
			t.Fatal(err)
		}
		rows, err := shop.app.GetCurrentShiftIncomeByAccount()
		if err != nil {
			t.Fatal(err)
		}
		row := findAccountRow(rows, shop.ids["Cash"])
		if databaseInt64(row["leftAmount"]) != 33000 || databaseInt64(row["total"]) != 10000 {
			t.Fatalf("Cash after midnight = %v, want $330 left and none of yesterday's sales in today's", row)
		}
		shop.leftIsExpected()
	})
	t.Run("a swap still moves what came in", func(t *testing.T) {
		shop := newSpendShop(t, 25000)
		shop.expense("Cash", 2000)
		if err := shop.app.ReplaceShiftBalance(shop.shiftID, shop.ids["Cash"], shop.ids["Whish"], 10000, false); err != nil {
			t.Fatal(err)
		}
		shop.want("Cash", 15000, 2000, 2000, 13000)
	})
}

// Whatever came in and went out, on any account: what each account says is
// left is what closing expects for it, on both lists, and in minus spent is
// left in USD too.
func TestAccountSpendMatchesCloseExpectedRandomized(t *testing.T) {
	rng := rand.New(rand.NewSource(20))
	names := []string{"Cash", "Cash LL", "Visa", "Whish"}
	for run := 0; run < 12; run++ {
		shop := newSpendShop(t, 1+rng.Int63n(90000))
		if run%2 == 1 {
			shop.openWith(rng.Int63n(20000), rng.Int63n(200)*5_000)
		}
		for step := 0; step < 25; step++ {
			name := names[rng.Intn(len(names))]
			amount := 1 + rng.Int63n(20000)
			if shop.codes[name] == "LBP" {
				amount = (1 + rng.Int63n(300)) * 5_000 * 100
			}
			switch rng.Intn(4) {
			case 0:
				shop.income(name, rng.Int63n(40000)-8000)
			case 1:
				shop.loan(name, amount)
			default:
				shop.expense(name, amount)
			}
			if step%5 != 4 {
				continue
			}
			usd, lbp, visa, whish, err := shop.app.computeExpectedShiftTotals(shop.shiftID)
			if err != nil {
				t.Fatal(err)
			}
			balances, err := shop.app.ListShiftBalances(shop.shiftID)
			if err != nil {
				t.Fatal(err)
			}
			income, err := shop.app.GetCurrentShiftIncomeByAccount()
			if err != nil {
				t.Fatal(err)
			}
			for account, want := range map[string]int64{"Cash": usd, "Cash LL": lbp * 100, "Visa": visa, "Whish": whish} {
				for list, rows := range map[string][]map[string]any{"balance": balances, "total": income} {
					row := findAccountRow(rows, shop.ids[account])
					if row == nil {
						if want != 0 {
							t.Fatalf("run %d: no %s row, want %d", run, account, want)
						}
						continue
					}
					left, spent := row["leftAmount"], row["spentCents"]
					if left == nil {
						continue // nothing spent from it yet
					}
					if databaseInt64(left) != want {
						t.Fatalf("run %d: %s left = %v (%s), closing expects %d", run, account, left, list, want)
					}
					if shop.codes[account] == "USD" && databaseInt64(row[list])-databaseInt64(spent) != want {
						t.Fatalf("run %d: %s %v - %v is not %d", run, account, row[list], spent, want)
					}
				}
			}
		}
	}
}

const shiftAccountSpendGoldenPath = "frontend/src/lib/testdata/shift_account_spend.json"

// Real rows for the screens' tests (shiftIncome.test.ts), so a renamed field
// or a changed meaning here fails there.
func TestShiftAccountSpendGolden(t *testing.T) {
	shop := newSpendShop(t, 25000)
	shop.income("Cash LL", 1000)
	shop.income("Visa", 4000)
	shop.expense("Cash", 2000)
	shop.expense("Cash LL", 200_000_00)
	shop.loan("Whish", 1500)
	balances, err := shop.app.ListShiftBalances(shop.shiftID)
	if err != nil {
		t.Fatal(err)
	}
	income, err := shop.app.GetCurrentShiftIncomeByAccount()
	if err != nil {
		t.Fatal(err)
	}
	usd, lbp, visa, whish, err := shop.app.computeExpectedShiftTotals(shop.shiftID)
	if err != nil {
		t.Fatal(err)
	}
	lbpCurrency, err := resolveCurrency(shop.app.ctx, shop.app.store.Queries, "LBP")
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(map[string]any{
		"balances": balances, "income": income,
		"expected": map[string]int64{"Cash": usd, "Cash LL": lbp * 100, "Visa": visa, "Whish": whish},
		"lbp":      map[string]any{"unitsPerUsd": float64(lbpCurrency.UnitsPerUsdMicros) / 1e6, "cashRoundingUnit": lbpCurrency.CashRoundingUnit, "symbol": lbpCurrency.Symbol},
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if os.Getenv("KASHI_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(shiftAccountSpendGoldenPath, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(shiftAccountSpendGoldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(got) {
		t.Fatalf("%s is out of date; run with KASHI_UPDATE_GOLDEN=1 and check the screens\n%s", shiftAccountSpendGoldenPath, got)
	}
}
