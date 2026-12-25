package main

import (
	"database/sql"
	"fmt"
	"strings"

	db "kashi-pos/db/sqlc"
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
// What is left is always the whole shift's: what closing expects to count.
//
// An account that was only spent from gets a row of its own, holding its
// opening cash or zero, so its negative isn't missing from the list.
func (a *App) addSpendToAccountRows(shiftID int64, rows []map[string]any, totalKey string) ([]map[string]any, error) {
	spends, err := a.shiftSpendByAccount(shiftID)
	if err != nil || len(spends) == 0 {
		return rows, err
	}
	settings, err := a.store.GetSettings(a.ctx)
	if err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}

	shift, err := a.store.GetShiftByID(a.ctx, shiftID)
	if err != nil {
		return nil, fmt.Errorf("shift: %w", err)
	}
	cameIn, float, err := a.shiftMoneyIn(shift, spends)
	if err != nil {
		return nil, err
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
				totalKey: float[account.ID], "currencyCode": account.CurrencyCode, "color": account.Color,
				"isOnAccount": false, "isOnCoupon": false, "isCollected": true, "isAutoCounted": false,
			}
			rows = append(rows, row)
		}

		// The whole shift's money, whatever days the rows are for: after
		// midnight the Balance page lists today's sales only, and taking the
		// shift's spending off those said "Left −$20" beside $230 in the drawer.
		total := cameIn[spend.accountID]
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

// shiftMoneyIn is what each account holds of a shift before its spending, in
// USD cents: everything it took in, and the opening cash. That goes to the
// first cash account of its currency with income, as on the lists, and before
// any sale to the first one spent from. The second map is the opening cash alone.
func (a *App) shiftMoneyIn(shift db.Shift, spends []accountSpend) (cameIn, float map[int64]int64, err error) {
	rows, err := a.incomeAccountTotals(shift.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("shift income: %w", err)
	}
	usd, lbp, err := a.openingFloatCentsForShift(shift)
	if err != nil {
		return nil, nil, err
	}
	cameIn, float = make(map[int64]int64, len(rows)), make(map[int64]int64, 2)
	left := map[string]int64{"USD": usd, "LBP": lbp}
	give := func(id int64, name, currency string) {
		code := strings.ToUpper(strings.TrimSpace(currency))
		if left[code] == 0 || !isCashAccount(name, currency) {
			return
		}
		cameIn[id] += left[code]
		float[id] = left[code]
		left[code] = 0
	}
	for _, row := range rows {
		cameIn[row.ID] += databaseInt64(row.Total)
		if !isNonCollectedIncomeAccount(row.Name) {
			give(row.ID, row.Name, row.CurrencyCode)
		}
	}
	for _, spend := range spends {
		account, err := a.store.GetCashboxAccountByID(a.ctx, spend.accountID)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("spend account %d: %w", spend.accountID, err)
		}
		give(account.ID, account.Name, account.CurrencyCode)
	}
	return cameIn, float, nil
}
