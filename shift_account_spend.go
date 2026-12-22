package main

import (
	"database/sql"
	"fmt"
	"strings"

	"kashi-pos/internal/money"
	"kashi-pos/internal/receipt"
)

// accountSpend is what a shift's expenses and loans took out of one account.
type accountSpend struct {
	accountID int64
	// amount is in the account's own currency, x100, like the expenses.
	amount int64
	// cents is the same money in USD cents, like the balances.
	cents int64
}

// shiftSpendByAccount adds up a shift's expenses and loans per account they
// were paid from, in the order the accounts were first used. It reads the same
// rows as shiftSpend: cancelled ones and expenses central paid for are out.
func (a *App) shiftSpendByAccount(shiftID int64) ([]accountSpend, error) {
	shiftRef := sql.NullInt64{Int64: shiftID, Valid: true}
	expenses, err := a.store.ListExpensesForShift(a.ctx, shiftRef)
	if err != nil {
		return nil, fmt.Errorf("shift expenses: %w", err)
	}
	loans, err := a.store.ListLoansForShift(a.ctx, shiftRef)
	if err != nil {
		return nil, fmt.Errorf("shift loans: %w", err)
	}

	var spends []accountSpend
	index := make(map[int64]int)
	add := func(accountID, amount int64) {
		i, ok := index[accountID]
		if !ok {
			i = len(spends)
			index[accountID] = i
			spends = append(spends, accountSpend{accountID: accountID})
		}
		spends[i].amount += amount
	}
	for _, e := range expenses {
		add(e.CashboxAccountID, e.Amount)
	}
	for _, l := range loans {
		add(l.CashboxAccountID, l.Amount)
	}
	return spends, nil
}

// addSpendToAccountRows puts what was spent from each account next to what it
// took in, on the rows the shift screens list (ListShiftBalances and
// GetCurrentShiftIncomeByAccount; totalKey is where each keeps its USD cents).
//
// The row's own total is left alone: it is what came in, and swaps, the
// receipt and central's figures are all built on it. A row money was spent
// from also gets:
//
//	spentCents:  what was spent, in USD cents
//	spentAmount: the same in the account's own currency, x100
//	leftAmount:  what is left in the account, own currency, x100
//
// An account that was only spent from gets a row of its own, with a zero
// total, so its negative isn't missing from the list.
func (a *App) addSpendToAccountRows(shiftID int64, rows []map[string]any, totalKey string) ([]map[string]any, error) {
	spends, err := a.shiftSpendByAccount(shiftID)
	if err != nil || len(spends) == 0 {
		return rows, err
	}
	settings, err := a.store.GetSettings(a.ctx)
	if err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}

	byAccount := make(map[int64]map[string]any, len(rows))
	for _, row := range rows {
		if id, ok := row["accountId"].(int64); ok {
			byAccount[id] = row
		}
	}
	for _, spend := range spends {
		row, ok := byAccount[spend.accountID]
		if !ok {
			account, err := a.store.GetCashboxAccountByID(a.ctx, spend.accountID)
			if err == sql.ErrNoRows {
				continue // no account left to show it under; the net still counts it
			}
			if err != nil {
				return nil, fmt.Errorf("spend account %d: %w", spend.accountID, err)
			}
			row = map[string]any{
				"accountId": account.ID, "accountName": account.Name,
				totalKey: int64(0), "currencyCode": account.CurrencyCode, "color": account.Color,
				"isOnAccount": false, "isOnCoupon": false, "isCollected": true, "isAutoCounted": false,
			}
			rows = append(rows, row)
		}

		total := databaseInt64(row[totalKey])
		totalAmount := total
		spend.cents = spend.amount
		code := strings.ToUpper(strings.TrimSpace(fmt.Sprint(row["currencyCode"])))
		if code != "" && code != "USD" {
			currency, err := resolveCurrency(a.ctx, a.store.Queries, code)
			if err != nil {
				return nil, fmt.Errorf("spend currency %s: %w", code, err)
			}
			// Same order as computeExpectedShiftTotals: what came in is rounded
			// to the currency's cash first, then the payout comes off exactly.
			units, err := money.RoundCurrencyUnitsFromCents(money.AbsInt64(total), currency.UnitsPerUsdMicros, currency.CashRoundingUnit, settings.RoundingMode)
			if err != nil {
				return nil, fmt.Errorf("balance in %s: %w", code, err)
			}
			totalAmount = units * 100
			if total < 0 {
				totalAmount = -totalAmount
			}
			spend.cents, err = a.shiftSpendUSDCents([]receipt.ShiftSpendLine{{Amount: spend.amount, CurrencyCode: code}}, settings.RoundingMode)
			if err != nil {
				return nil, fmt.Errorf("spend in %s: %w", code, err)
			}
		}
		row["spentCents"] = spend.cents
		row["spentAmount"] = spend.amount
		row["leftAmount"] = totalAmount - spend.amount
	}
	return rows, nil
}
