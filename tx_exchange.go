package main

import (
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	db "kashi-pos/db/sqlc"
	"kashi-pos/internal/money"
)

type exchangePolicy struct {
	allowLate       bool
	allowLowerTotal bool
	returnOnly      bool
	// cancellation makes this full return a cancel of its sale (CancelInvoice):
	// both invoices get cancelled_at and central is told so.
	cancellation bool
	// unknownSessionRef is the picture session of the "Unknown item"
	// replacements, sent to central with the exchange (see unknown_items.go).
	unknownSessionRef string
	// receipt is whether this return or exchange prints its receipt (always
	// only with receipts on in Settings); see returnReceiptChoice.
	receipt receiptChoice
	// exactPayments: the payments came from central's admin, entered against
	// an estimate; they must add up to the till's own total exactly.
	exactPayments bool
}

// receiptChoice is one return's "Print receipt": asked for, refused, or left
// to the till's "Print return receipts" setting (print_return_receipts).
// A return that didn't print can be reprinted from Invoices, or by central's
// Print on till.
type receiptChoice int

const (
	receiptAsSettings receiptChoice = iota
	receiptPrint
	receiptSkip
)

// printReturnReceipt prints a return or exchange; tests swap it to count
// prints without a printer.
var printReturnReceipt = (*App).printInvoiceReceipt

// receiptChoiceOf is a yes/no from central or the screen; nil leaves it to the
// setting.
func receiptChoiceOf(print *bool) receiptChoice {
	switch {
	case print == nil:
		return receiptAsSettings
	case *print:
		return receiptPrint
	default:
		return receiptSkip
	}
}

// printsReturnReceipt says whether a return or exchange prints: receipts on,
// and either this one asked to or the till prints return receipts.
func (a *App) printsReturnReceipt(receiptsOn bool, choice receiptChoice) bool {
	if !receiptsOn {
		return false
	}
	switch choice {
	case receiptPrint:
		return true
	case receiptSkip:
		return false
	default:
		return a.returnReceiptsOn()
	}
}

var posExchangePolicy = exchangePolicy{}
var adminReturnExchangePolicy = exchangePolicy{allowLate: true, allowLowerTotal: true}

// CheckoutExchangeInvoice records one returned line and one or more
// replacement lines. Only the positive difference is paid by the customer.
// printReceipt is what the screen sends: this till's "Print return and
// exchange receipts" (set from central); false, the receipt isn't printed even
// with receipts on.
func (a *App) CheckoutExchangeInvoice(itemsJSON, paymentsJSON string, originalInvoiceID, _ int64, salespersonID int64, notes string, printReceipt bool) (map[string]any, error) {
	defer a.beginSale()()
	// Only replacements are sold, so only they need pictures (a returned
	// unknown item has qty < 0 and is skipped by unknownUnitCount).
	unknownRef, err := a.verifyUnknownPictures(itemsJSON)
	if err != nil {
		return nil, fmt.Errorf("exchange failed: %w", err)
	}
	policy := posExchangePolicy
	policy.unknownSessionRef = unknownRef
	policy.receipt = receiptChoiceOf(&printReceipt)
	result, err := a.checkoutReturnExchangeInvoice(itemsJSON, paymentsJSON, originalInvoiceID, salespersonID, notes, 0, policy)
	if err != nil {
		return nil, err
	}
	a.clearUnknownSession(unknownRef)
	return result, nil
}

func (a *App) checkoutReturnExchangeInvoice(itemsJSON, paymentsJSON string, originalInvoiceID, salespersonID int64, notes string, settlementAccountID int64, policy exchangePolicy) (map[string]any, error) {
	if a.store == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if salespersonID <= 0 {
		return nil, fmt.Errorf("salesman is required")
	}
	if _, err := a.store.GetSalespersonByID(a.ctx, salespersonID); err != nil {
		return nil, fmt.Errorf("salesman: %w", err)
	}
	request, err := parseExchangeRequest(itemsJSON, policy.returnOnly)
	if err != nil {
		return nil, err
	}
	payments, err := optionalPayments(paymentsJSON)
	if err != nil {
		return nil, err
	}
	settings, err := a.store.GetSettings(a.ctx)
	if err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}
	if settings.TaxRate < 0 || settings.TaxRate > 1 {
		return nil, fmt.Errorf("invalid tax rate")
	}
	roundingMode, err := money.NormalizeRoundingMode(settings.RoundingMode)
	if err != nil {
		return nil, err
	}
	shift, err := a.store.GetOpenShift(a.ctx)
	if err != nil {
		return nil, fmt.Errorf("no open shift: %w", err)
	}
	inventoryID, err := a.salesInventoryID(settings.SalesInventoryID)
	if err != nil {
		return nil, err
	}
	customPricingEnabled, perUnitPricingEnabled := a.customPricingFlags()

	var result map[string]any
	var exchangeInvoiceID int64
	err = a.checkoutTx(func(q *db.Queries) error {
		source, err := q.GetSalesInvoiceByID(a.ctx, originalInvoiceID)
		if err != nil {
			return fmt.Errorf("source invoice: %w", err)
		}
		// A cancelled sale has already been returned in full.
		if source.CancelledAt.Valid {
			return fmt.Errorf("this sale was cancelled")
		}
		// A cancel returns everything at once; after a partial return it would
		// refund lines that already came back, so the remainder is a return.
		if policy.cancellation {
			returns, err := q.CountReturnsForSale(a.ctx, source.ID)
			if err != nil {
				return fmt.Errorf("count returns: %w", err)
			}
			if returns > 0 {
				return fmt.Errorf("this sale already has a return or exchange -- return the remaining items instead of cancelling")
			}
		}
		if !policy.allowLate {
			if err := validateExchangeWindow(source.CreatedAt, time.Now(), exchangeWindowDuration(settings.ExchangeWindowHours)); err != nil {
				return err
			}
		}
		listPricing, err := loadActivePricing(a.ctx, q)
		if err != nil {
			return fmt.Errorf("load active price/discount lists: %w", err)
		}
		priced, err := a.validateAndPriceExchange(q, source.ID, request, roundingMode, customPricingEnabled, perUnitPricingEnabled, listPricing)
		if err != nil {
			return err
		}
		// What was paid for the returned units, not their swap credit: a free
		// unit's credit may go unused (deal_exchange.go).
		if !policy.allowLowerTotal && priced.replacementTotal < priced.requiredReplacement {
			return fmt.Errorf("combined replacement total must equal or exceed the returned item")
		}
		totals, err := computeExchangeTotals(a.ctx, q, source, priced, settings, roundingMode)
		if err != nil {
			return err
		}
		total := totals.total
		roundingCurrency, err := resolveCurrency(a.ctx, q, settings.RoundingCurrency)
		if err != nil {
			return fmt.Errorf("rounding currency: %w", err)
		}
		// Build the admin settlement from the rounded total so it matches
		// what validatePayments checks against.
		if policy.allowLate && strings.TrimSpace(paymentsJSON) == "" && total != 0 {
			if settlementAccountID <= 0 {
				return fmt.Errorf("settlement account is required for a non-zero admin adjustment")
			}
			entryType := "payment"
			if total < 0 {
				entryType = "change"
			}
			payments = []checkoutPayment{{AccountID: settlementAccountID, AmountCents: total, EntryType: entryType}}
		}
		if policy.exactPayments && len(payments) > 0 {
			if err := checkExactPayments(payments, total); err != nil {
				return err
			}
		}
		// A sale still owed On Account: the refund comes off the debt first, and
		// only the rest is checked against what the cashier entered.
		payments, onAccountPart, err := settleRefundOnAccount(a.ctx, q, source.ID, total, payments)
		if err != nil {
			return err
		}
		if len(payments) > 0 || onAccountPart.rest != 0 {
			if _, err := normalizeCashRoundedPayments(a.ctx, q, payments, roundingMode); err != nil {
				return err
			}
			if err := validatePayments(a.ctx, q, payments, onAccountPart.rest, settings.MaxOverpaymentCents, roundingCurrency, roundingMode); err != nil {
				return err
			}
		}
		if onAccountPart.entry != nil {
			payments = append([]checkoutPayment{*onAccountPart.entry}, payments...)
		}
		cashbox, err := exchangeCashbox(a, q, payments)
		if err != nil {
			return err
		}
		// What the exchange did to the sale's deals is printed with the notes.
		if dealNotes := dealAdjustmentNotes(priced.dealAdjustments); dealNotes != "" {
			notes = strings.TrimSpace(strings.TrimSpace(notes) + "\n" + dealNotes)
		}
		invoice, err := createExchangeInvoice(
			a, q, cashbox, shift, source, inventoryID, salespersonID, total, settings.BranchCode, notes, policy.returnOnly,
		)
		if err != nil {
			return err
		}
		if err := recordExchangeProducts(a, q, invoice.ID, inventoryID, priced); err != nil {
			return err
		}
		if err := recordExchangeDealAdjustments(a.ctx, q, invoice.ID, source.ID, priced.dealAdjustments); err != nil {
			return err
		}
		if err := recordExchangePayments(a, q, invoice.ID, shift.ID, payments); err != nil {
			return err
		}
		if policy.cancellation {
			for _, id := range []int64{invoice.ID, source.ID} {
				if err := q.MarkInvoiceCancelled(a.ctx, id); err != nil {
					return fmt.Errorf("mark cancelled: %w", err)
				}
			}
			// A referral reward the sale used is the customer's again;
			// central gives it back too once the cancel arrives.
			if err := q.ReleaseReferralRewardsOfInvoice(a.ctx, sql.NullInt64{Int64: source.ID, Valid: true}); err != nil {
				return fmt.Errorf("release referral reward: %w", err)
			}
		}

		if settings.CentralApiUrl != "" {
			if err := queueBranchClientSyncForPurchase(a.ctx, q, settings.CentralApiUrl, source.ClientID); err != nil {
				return fmt.Errorf("queue client sync: %w", err)
			}
			clientRef, err := getOrCreateInvoiceClientRef(a.ctx, q, invoice.ID)
			if err != nil {
				return fmt.Errorf("resolve invoice client ref: %w", err)
			}
			relatedRef, err := getOrCreateInvoiceClientRef(a.ctx, q, source.ID)
			if err != nil {
				return fmt.Errorf("resolve original invoice client ref: %w", err)
			}

			// Signed exactly like recordExchangeProducts writes them locally:
			// returned lines negative, replacement lines positive, on one
			// invoice. kashi-pos doesn't distinguish "pure return" from
			// "exchange" at the storage level either (both are a
			// return_invoices row), so both map to kind "return" here.
			payloadItems := make([]branchInvoicePayloadItem, 0, len(priced.returned)+len(priced.replacements))
			for _, returned := range priced.returned {
				payloadItems = append(payloadItems, branchInvoicePayloadItem{
					BranchProductID: returned.product.ID,
					Barcode:         returned.product.Barcode,
					ProductUID:      returned.product.Uid.String,
					UnitPrice:       returned.line.UnitPrice,
					LineTotal:       -returned.lineTotal,
					Discount:        int16(returned.line.Discount),
					Quantity:        -returned.qty,
					Deal:            dealNameOf(source.ID, returned.deal.dealUID, q, a),
					DealDiscount:    -returned.deal.unitDeal * returned.qty,
					SaleOption:      returned.line.SaleOption,
					InvoiceDiscount: -returned.invoiceDiscount,
					ChargedBack:     returned.chargedBack,
					SwapCredit:      returned.swapCredit,
				})
			}
			for _, replacement := range priced.replacements {
				payloadItems = append(payloadItems, branchInvoicePayloadItem{
					BranchProductID: replacement.product.ID,
					Barcode:         replacement.product.Barcode,
					ProductUID:      replacement.product.Uid.String,
					UnitPrice:       replacement.unitPrice,
					LineTotal:       replacement.lineTotal,
					Discount:        int16(replacement.discount),
					Quantity:        replacement.qty,
					SaleOption:      replacement.saleOption,
				})
			}

			var salespersonName string
			if person, err := q.GetSalespersonByID(a.ctx, salespersonID); err == nil {
				salespersonName = person.FullName
			}
			payloadPayments, err := buildBranchInvoicePayments(a.ctx, q, invoice.ID)
			if err != nil {
				return err
			}
			lbpTotal, lbpRate, err := stampInvoiceLBPTotal(a.ctx, q, invoice.ID, total, roundingMode)
			if err != nil {
				return fmt.Errorf("record LBP total: %w", err)
			}

			// checkoutReturnExchangeInvoice doesn't touch loyalty points at
			// all today (unlike salesInvoiceTx) — report that faithfully as
			// zero rather than inventing a delta kashi-pos doesn't actually
			// apply.
			if err := queueBranchInvoiceSync(a.ctx, q, settings.CentralApiUrl, "return_invoice", branchInvoicePayload{
				ClientRef:              clientRef,
				RelatedClientRef:       relatedRef,
				BranchInvoiceCode:      invoice.InvoiceCode,
				BranchCashboxAccountID: cashbox.ID,
				BranchShiftID:          shift.ID,
				BranchInventoryID:      inventoryID,
				BranchClientID:         source.ClientID,
				ClientUID:              clientUIDForSync(a.ctx, q, source.ClientID),
				GrandTotal:             total,
				Subtotal:               total,
				DiscountedTotal:        total,
				LoyaltyPointsDelta:     0,
				OccurredAt:             time.Now().UTC(),
				SalespersonName:        salespersonName,
				SalespersonID:          salespersonRemoteID(a.ctx, q, salespersonID),
				LbpTotal:               lbpTotal,
				LbpRate:                lbpRate,
				Payments:               payloadPayments,
				Items:                  payloadItems,
				Cancellation:           policy.cancellation,
				UnknownSessionRef:      policy.unknownSessionRef,
			}); err != nil {
				return fmt.Errorf("queue branch invoice sync: %w", err)
			}
		}

		exchangeInvoiceID = invoice.ID
		result = map[string]any{
			"invoiceCode":    invoice.InvoiceCode,
			"difference":     float64(total) / 100,
			"receiptPrinted": false,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if settings.CentralApiUrl != "" {
		a.kickSyncWorker()
	}
	if a.printsReturnReceipt(settings.ReceiptEnabled != 0, policy.receipt) {
		if err := printReturnReceipt(a, exchangeInvoiceID, payments); err != nil {
			result["receiptError"] = err.Error()
		} else {
			result["receiptPrinted"] = true
		}
	}
	return result, err
}

func signedAdjustmentTax(netDifference int64, taxRate float64, roundingMode string) (int64, error) {
	if netDifference == 0 || taxRate == 0 {
		return 0, nil
	}
	tax, err := money.RoundFloatToCents(math.Abs(float64(netDifference))/100*taxRate, roundingMode)
	if err != nil {
		return 0, err
	}
	if netDifference < 0 {
		return -tax, nil
	}
	return tax, nil
}

func (a *App) checkoutAdminReturnInvoice(itemsJSON string, originalInvoiceID, salespersonID, settlementAccountID int64, notes string, receipt receiptChoice) (map[string]any, error) {
	return a.checkoutReturnExchangeInvoice(itemsJSON, "", originalInvoiceID, salespersonID, notes, settlementAccountID, exchangePolicy{allowLate: true, allowLowerTotal: true, returnOnly: true, receipt: receipt})
}

func optionalPayments(raw string) ([]checkoutPayment, error) {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "[]" {
		return nil, nil
	}
	return parsePayments(raw)
}

func exchangeCashbox(a *App, q *db.Queries, payments []checkoutPayment) (db.CashboxAccount, error) {
	if len(payments) > 0 {
		account, err := q.GetCashboxAccountByID(a.ctx, payments[0].AccountID)
		if err != nil {
			return db.CashboxAccount{}, fmt.Errorf("payment account: %w", err)
		}
		return account, nil
	}
	accounts, err := q.ListCashboxAccounts(a.ctx)
	if err != nil || len(accounts) == 0 {
		return db.CashboxAccount{}, fmt.Errorf("no payment account configured")
	}
	return accounts[0], nil
}

func createExchangeInvoice(a *App, q *db.Queries, cashbox db.CashboxAccount, shift db.Shift, source db.Invoice, inventoryID, salespersonID, total int64, branchCode, notes string, returnOnlyFlag ...bool) (db.Invoice, error) {
	returnOnly := len(returnOnlyFlag) > 0 && returnOnlyFlag[0]
	year := int64(time.Now().Year())
	invoiceCode, index, err := a.allocateInvoiceCode(
		q, invoiceTypeForAdjustment(returnOnly), branchCode, year,
	)
	if err != nil {
		return db.Invoice{}, err
	}
	invoice, err := q.CreateInvoice(a.ctx, db.CreateInvoiceParams{
		CashboxID: cashbox.ID, ShiftID: shift.ID,
		InvoiceCode:  invoiceCode,
		InvoiceIndex: index, Year: year, ClientID: source.ClientID,
		InventoryID: inventoryID, Discount: 0,
		Subtotal: total, DiscountedTotal: total, GrandTotal: total,
		SalespersonID: salespersonID,
		Notes:         strings.TrimSpace(notes),
	})
	if err != nil {
		return db.Invoice{}, err
	}
	if err := q.CreateReturnInvoice(a.ctx, db.CreateReturnInvoiceParams{
		InvoiceID: invoice.ID, SalesInvoiceID: source.ID,
	}); err != nil {
		return db.Invoice{}, err
	}
	return invoice, nil
}

func recordExchangeProducts(a *App, q *db.Queries, invoiceID, inventoryID int64, priced pricedExchange) error {
	for _, returned := range priced.returned {
		if err := q.CreateInvoiceProduct(a.ctx, db.CreateInvoiceProductParams{
			InvoiceID: invoiceID, ProductID: returned.product.ID,
			UnitPrice: returned.line.UnitPrice, LineTotal: -returned.lineTotal,
			Discount: returned.line.Discount, Quantity: -returned.qty,
			SalespersonID: returned.salespersonID, Note: returned.note,
			// Signed like the quantity, so a unit's deal discount reads the
			// same on the sold line and the returned one.
			DealUid: returned.deal.dealUID, DealDiscount: -returned.deal.unitDeal * returned.qty,
			DealFallbackPercent: returned.line.DealFallbackPercent,
			SaleOption:          returned.line.SaleOption,
		}); err != nil {
			return err
		}
	}
	// Inventory mutation is temporarily disabled during checkout.
	// Stock will be reconciled by the inventory workflow separately.
	// if err := q.AddInventoryProductQuantity(a.ctx, db.AddInventoryProductQuantityParams{
	// 	InventoryID: inventoryID, ProductID: priced.returnedProduct.ID, Quantity: 1,
	// }); err != nil {
	// 	return err
	// }
	for _, replacement := range priced.replacements {
		if err := q.CreateInvoiceProduct(a.ctx, db.CreateInvoiceProductParams{
			InvoiceID: invoiceID, ProductID: replacement.product.ID,
			UnitPrice: replacement.unitPrice, LineTotal: replacement.lineTotal,
			Discount: replacement.discount, Quantity: replacement.qty,
			SalespersonID: replacement.salespersonID, Note: replacement.note,
			SaleOption: replacement.saleOption,
			// Set only on a replacement standing in for a returned paid unit
			// of the sale's deal (deal_exchange.go).
			DealUid:             replacement.dealUID,
			DealFallbackPercent: replacementDealFallback(replacement),
		}); err != nil {
			return err
		}
		// updated, err := q.DecreaseInventoryProductQuantity(a.ctx, db.DecreaseInventoryProductQuantityParams{
		// 	Quantity: replacement.qty, InventoryID: inventoryID,
		// 	ProductID: replacement.product.ID, Quantity_2: replacement.qty,
		// })
		// if err != nil {
		// 	return err
		// }
		// if count, err := updated.RowsAffected(); err != nil || count != 1 {
		// 	return fmt.Errorf("insufficient stock for replacement product %s", replacement.product.Code)
		// }
	}
	return nil
}

func invoiceTypeForAdjustment(returnOnly bool) string {
	if returnOnly {
		return "return"
	}
	return "exchange"
}

func recordExchangePayments(a *App, q *db.Queries, invoiceID, shiftID int64, payments []checkoutPayment) error {
	netByAccount := netPaymentsByAccount(payments)
	for _, payment := range payments {
		if err := q.CreateInvoicePaymentEntry(a.ctx, db.CreateInvoicePaymentEntryParams{
			InvoiceID: invoiceID, CashboxID: payment.AccountID,
			Amount: payment.AmountCents, EntryType: payment.EntryType,
		}); err != nil {
			return err
		}
	}
	for accountID, amount := range netByAccount {
		if amount == 0 {
			continue
		}
		if err := q.CreateInvoicePayment(a.ctx, db.CreateInvoicePaymentParams{
			InvoiceID: invoiceID, CashboxID: accountID, Amount: amount,
		}); err != nil {
			return err
		}
		if _, err := q.AddCashboxAccountBalance(a.ctx, db.AddCashboxAccountBalanceParams{
			AccountID: accountID, ShiftID: shiftID, Balance: amount,
		}); err != nil {
			return err
		}
	}
	return nil
}

// replacementDealFallback is what a replacement counting towards the sale's
// deal gets outside a set there: its own fallback, as for any unit on the deal.
func replacementDealFallback(p pricedInvoiceProduct) sql.NullInt64 {
	if p.dealUID == "" {
		return sql.NullInt64{}
	}
	return p.dealFallback
}
