package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	db "kashi-pos/db/sqlc"
	"kashi-pos/internal/money"
	"kashi-pos/internal/receipt"
)

func (a *App) ListInventories() ([]map[string]any, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	list, err := a.store.ListInventories(a.ctx)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, len(list))
	for i, inv := range list {
		result[i] = map[string]any{"id": inv.ID, "name": inv.Name}
	}
	return result, nil
}

func (a *App) ListTransfers() ([]map[string]any, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	list, err := a.store.ListTransfers(a.ctx)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, len(list))
	for i, t := range list {
		result[i] = map[string]any{
			"id":        t.ID,
			"fromId":    t.FromInventoryID,
			"toId":      t.ToInventoryID,
			"type":      t.Type,
			"createdAt": t.CreatedAt,
		}
	}
	return result, nil
}

// ClientCursorPage is a count-free, keyset-paginated slice of clients. Fetching
// one extra record makes infinite scrolling independent of the table size.
type ClientCursorPage struct {
	Items      []map[string]any `json:"items"`
	NextCursor int64            `json:"nextCursor"`
	HasMore    bool             `json:"hasMore"`
}

func (a *App) ListClientsCursor(afterID int64, limit int, search string) (ClientCursorPage, error) {
	if a.store == nil {
		return ClientCursorPage{}, fmt.Errorf("database not initialized")
	}
	if afterID < 0 {
		afterID = 0
	}
	if limit < 1 {
		limit = 20
	} else if limit > 100 {
		limit = 100
	}
	search = strings.TrimSpace(search)
	if len(search) > 80 {
		search = search[:80]
	}

	queryLimit := int64(limit + 1)
	var rows []db.ListClientsAfterRow
	var err error
	if search == "" {
		unfiltered, queryErr := a.store.ListClientsAfterUnfiltered(a.ctx, db.ListClientsAfterUnfilteredParams{
			AfterID: afterID,
			Limit:   queryLimit,
		})
		err = queryErr
		rows = make([]db.ListClientsAfterRow, len(unfiltered))
		for i, row := range unfiltered {
			rows[i] = db.ListClientsAfterRow(row)
		}
	} else {
		rows, err = a.store.ListClientsAfter(a.ctx, db.ListClientsAfterParams{
			AfterID: afterID,
			Search:  sql.NullString{String: search, Valid: true},
			Limit:   queryLimit,
		})
	}
	if err != nil {
		return ClientCursorPage{}, err
	}

	// The seeded "Walk-in" pseudo-client backs anonymous sales; it is not a real
	// customer and must never surface in the customer list.
	filtered := rows[:0]
	for _, row := range rows {
		if isWalkInPhone(row.Phone) {
			continue
		}
		filtered = append(filtered, row)
	}
	rows = filtered

	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	items := make([]map[string]any, len(rows))
	for i, row := range rows {
		items[i] = map[string]any{
			"id": row.ID, "name": row.Name, "phone": row.Phone,
			"totalLoyaltyPoints": row.TotalLoyaltyPoints,
			"validLoyaltyPoints": row.ValidLoyaltyPoints,
			"createdAt":          row.CreatedAt,
			"accountBalance":     row.AccountBalance,
			"isActive":           row.IsActive != 0,
		}
	}
	nextCursor := afterID
	if len(rows) > 0 {
		nextCursor = rows[len(rows)-1].ID
	}
	return ClientCursorPage{Items: items, NextCursor: nextCursor, HasMore: hasMore}, nil
}

// openingFloatCentsForShift converts a specific shift's own opening float
// (frozen at whatever it was when that shift ran, never the current
// settings default) into cents, for crediting the physical-cash row(s) in
// a live or historical per-account balance listing.
//
// Returns 0/0 when count_opening_cash_on_close is off: the cashier then
// counts only the shift's own cash, so the float must stay out of the live
// balance / current-shift-income displays exactly as it stays out of the
// close-shift reconciliation (see computeExpectedShiftTotals).
func (a *App) openingFloatCentsForShift(shift db.Shift) (usdCents, lbpCents int64, err error) {
	if !a.countOpeningCashOnClose() {
		return 0, 0, nil
	}
	usdCents = shift.OpeningFloatUsd
	if shift.OpeningFloatLbp == 0 {
		return usdCents, 0, nil
	}
	lbpCurrency, err := resolveCurrency(a.ctx, a.store.Queries, "LBP")
	if err != nil {
		return 0, 0, fmt.Errorf("LBP currency: %w", err)
	}
	settings, err := a.store.GetSettings(a.ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("settings: %w", err)
	}
	lbpCents, err = money.RoundCentsFromCurrencyUnits(shift.OpeningFloatLbp, lbpCurrency.UnitsPerUsdMicros, settings.RoundingMode)
	if err != nil {
		return 0, 0, fmt.Errorf("opening float LBP: %w", err)
	}
	return usdCents, lbpCents, nil
}

func (a *App) ListShiftBalances(shiftID int64) ([]map[string]any, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	rows, err := a.incomeAccountTotals(shiftID)
	if err != nil {
		return nil, err
	}

	// Credit the physical-cash row(s) with this specific shift's own opening
	// float, so the live/expanded balance list matches what closing
	// reconciliation will show (openingFloat + net transactions) instead of
	// looking like a shortage all day. Reading shift.OpeningFloatUsd/Lbp
	// (not the current settings default) keeps this correct for closed
	// shifts too - each shift's float is frozen at whatever it was when
	// that shift ran, never the current default.
	shift, err := a.store.GetShiftByID(a.ctx, shiftID)
	if err != nil {
		return nil, fmt.Errorf("shift: %w", err)
	}
	usdFloatCents, lbpFloatCents, err := a.openingFloatCentsForShift(shift)
	if err != nil {
		return nil, err
	}

	// Each invoice_payments/client_account_payments/shift_balance_replacements
	// row summed here is already a canonical, exact-cents amount (LBP cash
	// payments were normalized to their rounded-cash-equivalent at checkout
	// time; every other row is validated checkout-exact cents). Summing
	// already-canonical amounts needs no further currency rounding - doing
	// so was redundant at best and, since rounding a sum of parts can land
	// on a different multiple than summing the parts directly, a real
	// source of "balance page total doesn't match invoice total" drift.
	usdFloatApplied := false
	lbpFloatApplied := false
	result := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		onAccount := isNonCollectedIncomeAccount(row.Name)
		onCoupon := strings.EqualFold(strings.TrimSpace(row.Name), "On Coupon")
		balance := databaseInt64(row.Total)
		if !onAccount && isCashAccount(row.Name, row.CurrencyCode) {
			switch {
			case !usdFloatApplied && usdFloatCents != 0 && strings.EqualFold(row.CurrencyCode, "USD"):
				balance += usdFloatCents
				usdFloatApplied = true
			case !lbpFloatApplied && lbpFloatCents != 0 && strings.EqualFold(row.CurrencyCode, "LBP"):
				balance += lbpFloatCents
				lbpFloatApplied = true
			}
		}
		result = append(result, map[string]any{
			"accountId": row.ID, "accountName": row.Name,
			"balance": balance, "currencyCode": row.CurrencyCode, "color": row.Color,
			"isOnAccount": onAccount, "isOnCoupon": onCoupon,
			"isCollected": !onAccount, "isAutoCounted": onCoupon,
		})
	}
	return a.addSpendToAccountRows(shiftID, result, "balance")
}

// ReplaceShiftBalance moves part of a shift's recorded balance from one
// cashbox to another without changing the original invoice payments.
// amountCents is always in the accounting currency (USD cents), including
// when the source or destination cashbox is denominated in LBP.
//
// allowNegative picks between the two ways of moving value:
//   - false (a swap): moves part or all of the source's balance, keeping its
//     sign, and can never take the source past zero.
//   - true (a transfer): takes amountCents out of the source and adds it to
//     the destination whatever the source holds, so the source may go (or
//     go further) negative - e.g. LBP cash handed out as change that was
//     really settled by a Whish transfer.
//
// Only an admin may leave the source negative this way; central's remote
// command goes through replaceShiftBalance, since central checks its own
// user's permission before queuing it.
func (a *App) ReplaceShiftBalance(shiftID, fromCashboxID, toCashboxID, amountCents int64, allowNegative bool) error {
	return a.replaceShiftBalanceAs(a.cashierCaller(), shiftID, fromCashboxID, toCashboxID, amountCents, allowNegative)
}

// replaceShiftBalanceAs is ReplaceShiftBalance for a given caller: the cashier's till screen, or the
// separate screen's own sign-in (live_virtual_call.go).
func (a *App) replaceShiftBalanceAs(c caller, shiftID, fromCashboxID, toCashboxID, amountCents int64, allowNegative bool) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	check, err := a.checkShiftBalanceReplacement(shiftID, fromCashboxID, toCashboxID, amountCents, allowNegative)
	if err != nil {
		return err
	}
	if err := a.checkNegativeTransferAllowed(c, check); err != nil {
		return err
	}
	return a.writeShiftBalanceReplacement(shiftID, fromCashboxID, toCashboxID, check)
}

// replaceShiftBalance is ReplaceShiftBalance without the admin check, for
// central's remote replace_shift_balance command.
func (a *App) replaceShiftBalance(shiftID, fromCashboxID, toCashboxID, amountCents int64, allowNegative bool) error {
	check, err := a.checkShiftBalanceReplacement(shiftID, fromCashboxID, toCashboxID, amountCents, allowNegative)
	if err != nil {
		return err
	}
	return a.writeShiftBalanceReplacement(shiftID, fromCashboxID, toCashboxID, check)
}

// checkNegativeTransferAllowed refuses a non-admin a transfer that leaves
// the source balance below zero. A transfer that keeps the source at or
// above zero is no different from an ordinary swap, so anyone may do it.
func (a *App) checkNegativeTransferAllowed(c caller, check shiftBalanceReplacementCheck) error {
	if check.SourceRemainingCents < 0 && !c.admin {
		return fmt.Errorf("only an admin can take a balance below zero")
	}
	return nil
}

func (a *App) writeShiftBalanceReplacement(shiftID, fromCashboxID, toCashboxID int64, check shiftBalanceReplacementCheck) error {
	return a.store.ExecTx(a.ctx, func(q *db.Queries) error {
		return q.CreateShiftBalanceReplacement(a.ctx, db.CreateShiftBalanceReplacementParams{
			ShiftID: shiftID, FromCashboxID: fromCashboxID, ToCashboxID: toCashboxID, Amount: check.SignedAmount,
		})
	})
}

// ShiftBalanceReplacementPreview is what the balance-swap dialog shows
// before the user confirms - computed with the exact same validation
// ReplaceShiftBalance itself applies, so the preview can never diverge
// from what a submit would actually do.
type ShiftBalanceReplacementPreview struct {
	Valid  bool   `json:"valid"`
	Reason string `json:"reason"`
	// SourceRemainingCents is the magnitude left in the source after a swap,
	// or the source's signed balance after a transfer (it can be negative).
	SourceRemainingCents     int64 `json:"sourceRemainingCents"`
	DestinationReceivesCents int64 `json:"destinationReceivesCents"`
}

// PreviewShiftBalanceReplacement validates a proposed balance swap without
// applying it. A validation failure is returned as Valid=false with a
// Reason, not a Go error, so the frontend can show it inline.
func (a *App) PreviewShiftBalanceReplacement(shiftID, fromCashboxID, toCashboxID, amountCents int64, allowNegative bool) (ShiftBalanceReplacementPreview, error) {
	return a.previewShiftBalanceReplacementAs(a.cashierCaller(), shiftID, fromCashboxID, toCashboxID, amountCents, allowNegative)
}

// previewShiftBalanceReplacementAs is PreviewShiftBalanceReplacement for a given caller: the cashier's till screen, or the
// separate screen's own sign-in (live_virtual_call.go).
func (a *App) previewShiftBalanceReplacementAs(c caller, shiftID, fromCashboxID, toCashboxID, amountCents int64, allowNegative bool) (ShiftBalanceReplacementPreview, error) {
	if a.store == nil {
		return ShiftBalanceReplacementPreview{}, fmt.Errorf("database not initialized")
	}
	check, err := a.checkShiftBalanceReplacement(shiftID, fromCashboxID, toCashboxID, amountCents, allowNegative)
	if err == nil {
		err = a.checkNegativeTransferAllowed(c, check)
	}
	if err != nil {
		return ShiftBalanceReplacementPreview{Reason: err.Error()}, nil
	}
	return ShiftBalanceReplacementPreview{
		Valid:                    true,
		SourceRemainingCents:     check.SourceRemainingCents,
		DestinationReceivesCents: check.DestinationReceivesCents,
	}, nil
}

type shiftBalanceReplacementCheck struct {
	SourceRemainingCents     int64
	DestinationReceivesCents int64
	SignedAmount             int64
}

func (a *App) checkShiftBalanceReplacement(shiftID, fromCashboxID, toCashboxID, amountCents int64, allowNegative bool) (shiftBalanceReplacementCheck, error) {
	var check shiftBalanceReplacementCheck
	if shiftID <= 0 || fromCashboxID <= 0 || toCashboxID <= 0 || fromCashboxID == toCashboxID {
		return check, fmt.Errorf("choose different balance accounts")
	}
	if amountCents <= 0 {
		return check, fmt.Errorf("enter a positive amount")
	}
	shift, err := a.store.GetShiftByID(a.ctx, shiftID)
	if err != nil {
		return check, fmt.Errorf("shift not found")
	}
	from, err := a.store.GetCashboxAccountByID(a.ctx, fromCashboxID)
	if err != nil {
		return check, fmt.Errorf("source balance account not found")
	}
	to, err := a.store.GetCashboxAccountByID(a.ctx, toCashboxID)
	if err != nil {
		return check, fmt.Errorf("destination balance account not found")
	}
	if isNonCashBalanceAccount(from.Name) || isNonCashBalanceAccount(to.Name) {
		return check, fmt.Errorf("on-account and coupon balances cannot be replaced")
	}
	balances, err := a.incomeAccountTotals(shiftID)
	if err != nil {
		return check, err
	}
	var sourceTotal int64
	for _, balance := range balances {
		if balance.ID == fromCashboxID {
			sourceTotal = databaseInt64(balance.Total)
			break
		}
	}
	// Credit the source with this shift's opening float when it's the
	// physical-cash account for that float's currency, matching what
	// ListShiftBalances/GetCurrentShiftIncomeByAccount display - otherwise
	// the balance shown (and autofilled) on screen can exceed what this
	// check allows swapping out.
	if isCashAccount(from.Name, from.CurrencyCode) {
		usdFloatCents, lbpFloatCents, floatErr := a.openingFloatCentsForShift(shift)
		if floatErr != nil {
			return check, floatErr
		}
		if strings.EqualFold(from.CurrencyCode, "USD") {
			sourceTotal += usdFloatCents
		} else if strings.EqualFold(from.CurrencyCode, "LBP") {
			sourceTotal += lbpFloatCents
		}
	}
	if allowNegative {
		// A transfer moves exactly what was asked, out of the source and into
		// the destination, with no cap: the source keeps whatever is left,
		// negative included.
		check.SourceRemainingCents = sourceTotal - amountCents
		check.DestinationReceivesCents = amountCents
		check.SignedAmount = amountCents
		return check, nil
	}
	sourceMagnitude := money.AbsInt64(sourceTotal)
	// The swap dialog autofills the amount by rounding the source balance to
	// the source currency's physical cash unit (e.g. nearest 10,000 LBP) and
	// converting that back to cents, which can land one cash step above the
	// exact source magnitude. Treat an overshoot within a single cash-rounding
	// unit as "move the whole balance" and clamp it, so emptying a rounded
	// cash account - common when it only holds a return, i.e. a negative
	// balance - isn't rejected outright. Anything past that slack is a real
	// overdraw. Currencies with no physical rounding (USD) get zero slack, so
	// the strict check is unchanged for them.
	if amountCents > sourceMagnitude {
		tolerance, tolErr := a.sourceCashRoundingToleranceCents(from.CurrencyCode)
		if tolErr != nil {
			return check, tolErr
		}
		if amountCents-sourceMagnitude > tolerance {
			return check, fmt.Errorf("replacement amount exceeds the source balance")
		}
		amountCents = sourceMagnitude
	}
	// A negative balance (for example, a return) must keep its sign when it is
	// moved. The totals query subtracts this value from the source and adds it
	// to the destination, so a signed amount clears the source in either case.
	signedAmount := amountCents
	if sourceTotal < 0 {
		signedAmount = -signedAmount
	}
	check.SourceRemainingCents = sourceMagnitude - amountCents
	check.DestinationReceivesCents = signedAmount
	check.SignedAmount = signedAmount
	return check, nil
}

// sourceCashRoundingToleranceCents is one physical cash-rounding unit of the
// given currency expressed in accounting cents (0 for currencies with no
// physical rounding, such as USD). It's the slack
// checkShiftBalanceReplacement allows when an entered amount slightly exceeds
// the source balance purely because the dialog rounded it to that cash unit.
func (a *App) sourceCashRoundingToleranceCents(currencyCode string) (int64, error) {
	currency, err := resolveCurrency(a.ctx, a.store.Queries, currencyCode)
	if err != nil {
		return 0, fmt.Errorf("source currency: %w", err)
	}
	if currency.CashRoundingUnit <= 1 {
		return 0, nil
	}
	settings, err := a.store.GetSettings(a.ctx)
	if err != nil {
		return 0, fmt.Errorf("settings: %w", err)
	}
	return money.RoundCentsFromCurrencyUnits(currency.CashRoundingUnit, currency.UnitsPerUsdMicros, settings.RoundingMode)
}

func isNonCashBalanceAccount(name string) bool {
	name = strings.TrimSpace(name)
	return strings.EqualFold(name, "On Account") || strings.EqualFold(name, "On Coupon")
}

type InvoicePage struct {
	Items []map[string]any `json:"items"`
	Total int64            `json:"total"`
}

type InvoiceFilters struct {
	InvoiceCode string `json:"invoiceCode"`
	Customer    string `json:"customer"`
	Salesperson string `json:"salesperson"`
	PaidTo      string `json:"paidTo"`
	Date        string `json:"date"`
	Total       string `json:"total"`
}

type SalespersonProductSale struct {
	SalespersonID   int64  `json:"salespersonId"`
	SalespersonName string `json:"salespersonName"`
	ProductID       int64  `json:"productId"`
	Barcode         string `json:"barcode"`
	Code            string `json:"code"`
	Name            string `json:"name"`
	Color           string `json:"color"`
	Size            string `json:"size"`
	CurrencyCode    string `json:"currencyCode"`
	Quantity        int64  `json:"quantity"`
	Revenue         int64  `json:"revenue"`
}

// ListSalespersonProductSales attributes each sale line to its optional line
// salesperson, falling back to the invoice salesperson when no override was
// selected. Passing the first and last day of a month produces the month-end
// salesperson/product report.
func (a *App) ListSalespersonProductSales(from, to string) ([]SalespersonProductSale, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	fromDate, err := time.Parse("2006-01-02", strings.TrimSpace(from))
	if err != nil {
		return nil, fmt.Errorf("invalid from date %q; use YYYY-MM-DD", from)
	}
	toDate, err := time.Parse("2006-01-02", strings.TrimSpace(to))
	if err != nil {
		return nil, fmt.Errorf("invalid to date %q; use YYYY-MM-DD", to)
	}
	if fromDate.After(toDate) {
		return nil, fmt.Errorf("from date must not be after to date")
	}
	rows, err := a.store.ListSalespersonProductSales(a.ctx, db.ListSalespersonProductSalesParams{
		ReportFrom: fromDate.Format("2006-01-02"),
		ReportTo:   toDate.Format("2006-01-02"),
	})
	if err != nil {
		return nil, err
	}
	result := make([]SalespersonProductSale, 0, len(rows))
	for _, row := range rows {
		result = append(result, SalespersonProductSale{
			SalespersonID: row.SalespersonID, SalespersonName: row.SalespersonName,
			ProductID: row.ProductID, Barcode: row.Barcode, Code: row.Code, Name: row.Name,
			Color: row.Color, Size: row.Size, CurrencyCode: row.CurrencyCode,
			Quantity: row.Quantity, Revenue: row.Revenue,
		})
	}
	return result, nil
}

type SalespersonSalesSummary struct {
	SalespersonID   int64  `json:"salespersonId"`
	SalespersonName string `json:"salespersonName"`
	InvoiceCount    int64  `json:"invoiceCount"`
	ItemsSold       int64  `json:"itemsSold"`
	GrossAmount     int64  `json:"grossAmount"`
	ReturnAmount    int64  `json:"returnAmount"`
	NetAmount       int64  `json:"netAmount"`
	DiscountAmount  int64  `json:"discountAmount"`
	SubtotalAmount  int64  `json:"subtotalAmount"`
}

// ListSalespersonSalesSummary reports each salesperson's performance for the
// given date range: net sales after returns/exchanges, invoice count, items
// sold, and the totals needed to compute a return rate and discount rate.
// Attribution follows the same line-then-invoice salesperson fallback as
// ListSalespersonProductSales.
func (a *App) ListSalespersonSalesSummary(from, to string) ([]SalespersonSalesSummary, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	fromDate, err := time.Parse("2006-01-02", strings.TrimSpace(from))
	if err != nil {
		return nil, fmt.Errorf("invalid from date %q; use YYYY-MM-DD", from)
	}
	toDate, err := time.Parse("2006-01-02", strings.TrimSpace(to))
	if err != nil {
		return nil, fmt.Errorf("invalid to date %q; use YYYY-MM-DD", to)
	}
	if fromDate.After(toDate) {
		return nil, fmt.Errorf("from date must not be after to date")
	}
	reportFrom := fromDate.Format("2006-01-02")
	reportTo := toDate.Format("2006-01-02")

	salesRows, err := a.store.ListSalespersonSalesSummary(a.ctx, db.ListSalespersonSalesSummaryParams{
		ReportFrom: reportFrom, ReportTo: reportTo,
	})
	if err != nil {
		return nil, err
	}
	returnRows, err := a.store.ListSalespersonReturnSummary(a.ctx, db.ListSalespersonReturnSummaryParams{
		ReportFrom: reportFrom, ReportTo: reportTo,
	})
	if err != nil {
		return nil, err
	}
	discountRows, err := a.store.ListSalespersonDiscountSummary(a.ctx, db.ListSalespersonDiscountSummaryParams{
		ReportFrom: reportFrom, ReportTo: reportTo,
	})
	if err != nil {
		return nil, err
	}

	returnBySalesperson := make(map[int64]db.ListSalespersonReturnSummaryRow, len(returnRows))
	for _, row := range returnRows {
		returnBySalesperson[row.SalespersonID] = row
	}
	discountBySalesperson := make(map[int64]db.ListSalespersonDiscountSummaryRow, len(discountRows))
	for _, row := range discountRows {
		discountBySalesperson[row.SalespersonID] = row
	}

	result := make([]SalespersonSalesSummary, 0, len(salesRows))
	for _, row := range salesRows {
		ret := returnBySalesperson[row.SalespersonID]
		disc := discountBySalesperson[row.SalespersonID]
		result = append(result, SalespersonSalesSummary{
			SalespersonID:   row.SalespersonID,
			SalespersonName: row.SalespersonName,
			InvoiceCount:    row.InvoiceCount,
			ItemsSold:       row.ItemsSold,
			GrossAmount:     row.GrossAmount,
			ReturnAmount:    ret.ReturnAmount,
			NetAmount:       row.GrossAmount + ret.AdjustmentAmount,
			DiscountAmount:  disc.DiscountAmount,
			SubtotalAmount:  disc.SubtotalTotal,
		})
	}
	return result, nil
}

// ListInvoicesPage returns one keyset page of invoices. cursorID is the id
// of the last row the caller already has; pass 0 (or a negative value) for
// the first page. Total is only computed for the first page - subsequent
// pages return Total = -1 ("unchanged") so infinite scroll never re-runs
// COUNT(*) over the whole filtered set on every fetch.
func (a *App) ListInvoicesPage(cursorID int64, itemsPerPage int) (InvoicePage, error) {
	return a.listInvoicesPage(cursorID, itemsPerPage, InvoiceFilters{})
}

func (a *App) ListInvoicesFilteredPage(cursorID int64, itemsPerPage int, filtersJSON string) (InvoicePage, error) {
	filters := InvoiceFilters{}
	if strings.TrimSpace(filtersJSON) != "" {
		if err := json.Unmarshal([]byte(filtersJSON), &filters); err != nil {
			return InvoicePage{}, fmt.Errorf("invalid invoice filters: %w", err)
		}
	}
	return a.listInvoicesPage(cursorID, itemsPerPage, filters)
}

func (a *App) listInvoicesPage(cursorID int64, itemsPerPage int, filters InvoiceFilters) (InvoicePage, error) {
	if a.store == nil {
		return InvoicePage{}, fmt.Errorf("database not initialized")
	}
	if itemsPerPage < 1 {
		itemsPerPage = 10
	}
	if itemsPerPage > 100 {
		itemsPerPage = 100
	}
	firstPage := cursorID <= 0
	cursor := cursorID
	if firstPage {
		cursor = math.MaxInt64
	}

	invoices, err := a.store.ListInvoicesPage(a.ctx, db.ListInvoicesPageParams{
		Cursor:            cursor,
		InvoiceFilter:     strings.TrimSpace(filters.InvoiceCode),
		CustomerFilter:    strings.TrimSpace(filters.Customer),
		SalespersonFilter: strings.TrimSpace(filters.Salesperson),
		PaidToFilter:      strings.TrimSpace(filters.PaidTo),
		DateFilter:        strings.TrimSpace(filters.Date),
		TotalFilter:       strings.TrimSpace(filters.Total),
		Limit:             int64(itemsPerPage),
	})
	if err != nil {
		return InvoicePage{}, err
	}
	total := int64(-1)
	if firstPage {
		total, err = a.store.CountFilteredInvoices(a.ctx, db.CountFilteredInvoicesParams{
			InvoiceFilter:     strings.TrimSpace(filters.InvoiceCode),
			CustomerFilter:    strings.TrimSpace(filters.Customer),
			SalespersonFilter: strings.TrimSpace(filters.Salesperson),
			PaidToFilter:      strings.TrimSpace(filters.PaidTo),
			DateFilter:        strings.TrimSpace(filters.Date),
			TotalFilter:       strings.TrimSpace(filters.Total),
		})
		if err != nil {
			return InvoicePage{}, err
		}
	}

	// Batch-fetch everything the page needs in a handful of queries instead
	// of a client lookup, a payments lookup, and a cashbox lookup per
	// payment for every row - previously up to ~3x itemsPerPage round trips
	// for one page load.
	clientIDSet := make(map[int64]struct{}, len(invoices))
	invoiceIDs := make([]int64, len(invoices))
	for i, inv := range invoices {
		invoiceIDs[i] = inv.ID
		if inv.ClientID > 0 {
			clientIDSet[inv.ClientID] = struct{}{}
		}
	}
	clientIDs := make([]int64, 0, len(clientIDSet))
	for id := range clientIDSet {
		clientIDs = append(clientIDs, id)
	}
	clientNames := make(map[int64]string, len(clientIDs))
	walkInClientIDs := make(map[int64]bool, 1)
	if len(clientIDs) > 0 {
		clientRows, err := a.store.ListClientNamesByIDs(a.ctx, clientIDs)
		if err != nil {
			return InvoicePage{}, fmt.Errorf("invoice page clients: %w", err)
		}
		for _, row := range clientRows {
			clientNames[row.ID] = clientDisplayName(db.Client{Name: row.Name, Phone: row.Phone})
			walkInClientIDs[row.ID] = isWalkInPhone(row.Phone)
		}
	}
	accounts, err := a.store.ListCashboxAccounts(a.ctx)
	if err != nil {
		return InvoicePage{}, fmt.Errorf("invoice page cashbox accounts: %w", err)
	}
	accountsByID := make(map[int64]db.CashboxAccount, len(accounts))
	for _, account := range accounts {
		accountsByID[account.ID] = account
	}
	paymentsByInvoice := make(map[int64][]db.InvoicePayment, len(invoices))
	if len(invoiceIDs) > 0 {
		payments, err := a.store.ListInvoicePaymentsByInvoiceIDs(a.ctx, invoiceIDs)
		if err != nil {
			return InvoicePage{}, fmt.Errorf("invoice page payments: %w", err)
		}
		for _, payment := range payments {
			paymentsByInvoice[payment.InvoiceID] = append(paymentsByInvoice[payment.InvoiceID], payment)
		}
	}

	syncByInvoice, err := a.invoiceSyncStates(invoiceIDs)
	if err != nil {
		return InvoicePage{}, fmt.Errorf("invoice page sync state: %w", err)
	}

	result := make([]map[string]any, len(invoices))
	for i, inv := range invoices {
		clientName := receipt.AnonymousClientLabel
		if inv.ClientID > 0 {
			if name, ok := clientNames[inv.ClientID]; ok {
				clientName = name
			}
		}
		settlementAccounts := make([]string, 0, len(paymentsByInvoice[inv.ID]))
		for _, payment := range paymentsByInvoice[inv.ID] {
			if payment.Amount <= 0 {
				continue
			}
			if account, ok := accountsByID[payment.CashboxID]; ok {
				settlementAccounts = append(settlementAccounts, settlementAccountLabel(account.Name, account.CurrencyCode))
			}
		}
		if len(settlementAccounts) == 0 {
			if account, ok := accountsByID[inv.CashboxID]; ok {
				settlementAccounts = append(settlementAccounts, settlementAccountLabel(account.Name, account.CurrencyCode))
			}
		}
		result[i] = map[string]any{
			"id": inv.ID, "cashboxId": inv.CashboxID, "invoiceCode": inv.InvoiceCode,
			"clientId": inv.ClientID, "clientName": clientName, "clientIsWalkIn": inv.ClientID <= 0 || walkInClientIDs[inv.ClientID], "subtotal": inv.Subtotal,
			"discountedTotal": inv.DiscountedTotal, "grandTotal": inv.GrandTotal,
			"createdAt": inv.CreatedAt, "salespersonId": inv.SalespersonID, "salespersonName": inv.SalespersonName,
			"settlementAccounts": settlementAccounts,
			"syncState":          syncByInvoice[inv.ID].State,
			"syncError":          syncByInvoice[inv.ID].Error,
			"isSale":             inv.IsSale,
			"cancelled":          inv.CancelledAt.Valid,
		}
	}
	return InvoicePage{Items: result, Total: total}, nil
}

func settlementAccountLabel(name, _ string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Cash"
	}
	return name
}

func (a *App) GetDailyIncomeByMonth(yearMonth string) ([]map[string]any, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if _, err := time.Parse("2006-01", yearMonth); err != nil {
		return nil, fmt.Errorf("invalid month %q; use YYYY-MM", yearMonth)
	}
	rows, err := a.store.ListDailyInvoiceIncomeByMonth(a.ctx, yearMonth)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		total := databaseInt64(row.Total)
		if total == 0 {
			continue
		}
		result = append(result, map[string]any{"day": databaseString(row.Day), "total": float64(total)})
	}
	return result, nil
}

// MonthSales is the shifts page's monthly total, counted the way central's
// reports count net sales, so the two agree: every sale by the day it was
// rung up, returns netted, cancelled sales left out, coupons counted. The
// coupon and on-account parts of it are given apart, since neither is
// money in the drawer yet. Amounts are cents.
type MonthSales struct {
	Days            []DaySales `json:"days"`
	Total           int64      `json:"total"`
	DeferredCoupons int64      `json:"deferredCoupons"`
	OnAccount       int64      `json:"onAccount"`
}

type DaySales struct {
	Day   string `json:"day"` // YYYY-MM-DD, local
	Total int64  `json:"total"`
}

func (a *App) GetMonthSales(yearMonth string) (MonthSales, error) {
	var out MonthSales
	if a.store == nil {
		return out, fmt.Errorf("database not initialized")
	}
	if _, err := time.Parse("2006-01", yearMonth); err != nil {
		return out, fmt.Errorf("invalid month %q; use YYYY-MM", yearMonth)
	}
	summary, err := a.store.GetMonthSalesSummary(a.ctx, yearMonth)
	if err != nil {
		return out, err
	}
	days, err := a.store.ListDailySalesByMonth(a.ctx, yearMonth)
	if err != nil {
		return out, err
	}
	out.Total = databaseInt64(summary.Total)
	out.DeferredCoupons = databaseInt64(summary.DeferredCoupons)
	out.OnAccount = summary.OnAccount
	out.Days = make([]DaySales, 0, len(days))
	for _, d := range days {
		out.Days = append(out.Days, DaySales{Day: databaseString(d.Day), Total: databaseInt64(d.Total)})
	}
	return out, nil
}

func (a *App) GetTodayIncomeByAccount() ([]map[string]any, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	rows, err := a.store.ListInvoiceIncomeAccountTotalsByDate(a.ctx, time.Now().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	// See the comment in ListShiftBalances: these are already-canonical
	// exact cents, summed - no re-rounding, to stay consistent with every
	// other income aggregation endpoint.
	result := make([]map[string]any, len(rows))
	for i, r := range rows {
		onAccount := isNonCollectedIncomeAccount(r.Name)
		total := databaseInt64(r.Total)
		result[i] = map[string]any{
			"accountId": r.ID, "accountName": r.Name, "currencyCode": r.CurrencyCode, "total": float64(total),
			"isOnAccount": onAccount, "isCollected": !onAccount,
		}
	}
	return result, nil
}

func (a *App) GetCurrentShiftIncomeByAccount() ([]map[string]any, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	shift, err := a.store.GetOpenShift(a.ctx)
	if err == sql.ErrNoRows {
		return []map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	// Date-scoped, not just shift-scoped: a shift left open across a day
	// boundary (or for days) must not drag prior days' activity - including
	// on-account entries - into what's displayed as "today's" balance.
	rows, err := a.store.ListInvoiceIncomeAccountTotalsByShiftAndDate(a.ctx, db.ListInvoiceIncomeAccountTotalsByShiftAndDateParams{
		InvoiceIncomeShiftID: shift.ID, IncomeReferenceDate: time.Now().Format("2006-01-02"),
	})
	if err != nil {
		return nil, err
	}
	usdFloatCents, lbpFloatCents, err := a.openingFloatCentsForShift(shift)
	if err != nil {
		return nil, err
	}
	usdFloatApplied := false
	lbpFloatApplied := false
	result := make([]map[string]any, len(rows))
	for i, row := range rows {
		onAccount := isNonCollectedIncomeAccount(row.Name)
		total := databaseInt64(row.Total)
		if !onAccount && isCashAccount(row.Name, row.CurrencyCode) {
			switch {
			case !usdFloatApplied && usdFloatCents != 0 && strings.EqualFold(row.CurrencyCode, "USD"):
				total += usdFloatCents
				usdFloatApplied = true
			case !lbpFloatApplied && lbpFloatCents != 0 && strings.EqualFold(row.CurrencyCode, "LBP"):
				total += lbpFloatCents
				lbpFloatApplied = true
			}
		}
		result[i] = map[string]any{
			"accountId": row.ID, "accountName": row.Name, "currencyCode": row.CurrencyCode, "color": row.Color, "total": float64(total),
			"isOnAccount": onAccount, "isCollected": !onAccount,
		}
	}
	return a.addSpendToAccountRows(shift.ID, result, "total")
}

func (a *App) GetCurrentMonth() string {
	now := time.Now()
	return now.Format("2006-01")
}

// GetShiftTotals returns shifts and their totals for the current calendar
// month only - the monthly shift table never displays more than one month
// at a time, so there's no reason to load every shift the shop has ever
// had (which used to grow unbounded as history accumulated).
func (a *App) GetShiftTotals(yearMonth string) ([]map[string]any, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if yearMonth == "" {
		yearMonth = time.Now().Format("2006-01")
	}
	rows, err := a.store.GetShiftTotals(a.ctx, yearMonth)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, len(rows))
	for i, r := range rows {
		total := databaseInt64(r.Total)
		result[i] = map[string]any{
			"id":                  r.ID,
			"isClosed":            r.IsClosed,
			"createdAt":           r.CreatedAt,
			"closedAt":            r.ClosedAt,
			"total":               float64(total),
			"priceDeduction":      databaseInt64(r.PriceDeductions),
			"countedUsd":          r.CountedUsd,
			"countedLbp":          r.CountedLbp,
			"countedVisa":         r.CountedVisa,
			"countedWhish":        r.CountedWhish,
			"expectedUsd":         r.ExpectedUsd,
			"expectedLbp":         r.ExpectedLbp,
			"expectedVisa":        r.ExpectedVisa,
			"expectedWhish":       r.ExpectedWhish,
			"closedBySalesperson": r.ClosedBySalespersonName,
		}
	}
	return result, nil
}

// GetDeferredCouponTotalByMonth returns the total "calculate on checkout"
// coupon amount excluded from GetShiftTotals for the given month, so the
// balance page can show the cashier why the total is lower than a raw sum
// of invoices instead of the number just changing silently.
func (a *App) GetDeferredCouponTotalByMonth(yearMonth string) (float64, error) {
	if a.store == nil {
		return 0, fmt.Errorf("database not initialized")
	}
	if yearMonth == "" {
		yearMonth = time.Now().Format("2006-01")
	}
	total, err := a.store.GetDeferredCouponTotalByMonth(a.ctx, yearMonth)
	if err != nil {
		return 0, err
	}
	return float64(databaseInt64(total)), nil
}

// incomeAccountTotals returns each cashbox account's total for a shift,
// with the "On Account" row's total already excluding any on-account
// entry that wasn't recorded today - so a shift left open across a day
// boundary (or for days) doesn't drag prior days' on-account activity into
// what should be "today's" balance.
func (a *App) incomeAccountTotals(shiftID int64) ([]db.ListIncomeAccountTotalsRow, error) {
	rows, err := a.store.ListIncomeAccountTotals(a.ctx, shiftID)
	if err != nil {
		return nil, err
	}
	today := time.Now().Format("2006-01-02")
	stale, err := a.store.StaleOnAccountTotalForShift(a.ctx, db.StaleOnAccountTotalForShiftParams{
		StaleShiftID: shiftID, StaleReferenceDate: today,
	})
	if err != nil {
		return nil, fmt.Errorf("stale on-account total: %w", err)
	}
	staleCents := databaseInt64(stale)
	if staleCents == 0 {
		return rows, nil
	}
	for i := range rows {
		if isNonCollectedIncomeAccount(rows[i].Name) {
			rows[i].Total = databaseInt64(rows[i].Total) - staleCents
		}
	}
	return rows, nil
}

func isNonCollectedIncomeAccount(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), "On Account")
}

// InvoiceSyncState drives the per-invoice sync column (shown to every
// user). State is "synced" only when the current central server confirmed it;
// "pending" while queued, retrying, or confirmed by a *different* server
// we're no longer pointed at (the list shows a spinner); "failed" when central
// rejected it outright; "" when it was never queued. Error is the last push
// error, if any -- e.g. why a pending invoice is still waiting.
type InvoiceSyncState struct {
	InvoiceID int64  `json:"invoiceId"`
	State     string `json:"state"`
	Error     string `json:"error"`
}

func (a *App) invoiceSyncStates(invoiceIDs []int64) (map[int64]InvoiceSyncState, error) {
	states := make(map[int64]InvoiceSyncState, len(invoiceIDs))
	if len(invoiceIDs) == 0 {
		return states, nil
	}
	settings, _ := a.store.GetSettings(a.ctx)
	target := strings.TrimRight(settings.CentralApiUrl, "/")
	rows, err := a.store.SyncStateForInvoices(a.ctx, invoiceIDs)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if !r.Status.Valid {
			continue
		}
		var state string
		switch r.Status.String {
		case "synced":
			if target != "" && r.SyncedTo.Valid && strings.TrimRight(r.SyncedTo.String, "/") == target {
				state = "synced"
			} else {
				state = "pending"
			}
		case "failed":
			state = "failed"
		case "pending":
			state = "pending"
		default:
			continue
		}
		s := InvoiceSyncState{InvoiceID: r.InvoiceID, State: state}
		if state != "synced" {
			s.Error = r.LastError.String
		}
		states[r.InvoiceID] = s
	}
	return states, nil
}

// GetInvoiceSyncStates lets an open invoice list refresh just its sync
// column when the outbox moves (sync_state_changed), so a spinner turns into
// a dot as soon as the upload lands -- without re-running the whole page
// query and resetting the table under the cashier. Invoices that were never
// queued are left out.
func (a *App) GetInvoiceSyncStates(invoiceIDs []int64) ([]InvoiceSyncState, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	byID, err := a.invoiceSyncStates(invoiceIDs)
	if err != nil {
		return nil, err
	}
	states := make([]InvoiceSyncState, 0, len(byID))
	for _, s := range byID {
		states = append(states, s)
	}
	return states, nil
}
