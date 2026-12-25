package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	db "kashi-pos/db/sqlc"
)

// runPendingCommandsOnce fetches every command central has queued for this
// branch and not yet acked, runs each in turn, and reports the outcome back.
// One command failing doesn't block the others, and a decode/fetch failure
// here is logged and retried on the next tick or WS push -- central's
// branch_commands table (status='pending') is the only queue. A command whose
// ack was lost is still pending there and comes again: see runCommandOnce.
func (a *App) runPendingCommandsOnce(ctx context.Context, client *centralClient) {
	// The sync tick and the WebSocket push can both land here at once.
	a.commandsMu.Lock()
	defer a.commandsMu.Unlock()

	commands, err := client.FetchPendingCommands(ctx)
	if err != nil {
		log.Printf("sync commands: fetch pending: %v", err)
		return
	}

	for _, cmd := range commands {
		status, execErr := a.runCommandOnce(ctx, client.baseURL, cmd)
		if status == "" {
			log.Printf("sync commands: command %d (%s) not started: %v", cmd.ID, cmd.Type, execErr)
			continue
		}
		if err := client.AckCommand(ctx, cmd.ID, status, execErr); err != nil {
			log.Printf("sync commands: ack command %d: %v", cmd.ID, err)
		}
	}
}

// repeatableCommands only set something to a value, print, or nudge, so one cut
// short by a crash is simply run again. Any other type may have moved money or
// changed a sale before the till stopped, and is never run a second time.
var repeatableCommands = map[string]bool{
	"update_settings":     true,
	"set_branch_user_pin": true,
	"print_shift_report":  true,
	"reprint_invoice":     true,
	"cart_override":       true,
	"sync_now":            true,
}

var errCommandInterrupted = errors.New("the till stopped while running this, so it may or may not have been done: check on the till before sending it again")

// runCommandOnce runs a command the first time central sends it, and answers
// every later time with what happened then. An empty status means it couldn't
// be started, and central should send it again.
func (a *App) runCommandOnce(ctx context.Context, centralURL string, cmd branchCommand) (string, error) {
	if a.store == nil {
		return "", fmt.Errorf("database not initialized")
	}
	started, err := a.store.StartRanCommand(ctx, db.StartRanCommandParams{CentralUrl: centralURL, CommandID: cmd.ID})
	if err != nil {
		return "", fmt.Errorf("record the command: %w", err)
	}
	if started == 0 {
		before, err := a.store.GetRanCommand(ctx, db.GetRanCommandParams{CentralUrl: centralURL, CommandID: cmd.ID})
		if err != nil {
			return "", fmt.Errorf("read the earlier run: %w", err)
		}
		if before.Outcome != "" {
			if before.Error != "" {
				return before.Outcome, errors.New(before.Error)
			}
			return before.Outcome, nil
		}
		if !repeatableCommands[cmd.Type] {
			return a.finishCommand(ctx, centralURL, cmd, errCommandInterrupted)
		}
	}
	return a.finishCommand(ctx, centralURL, cmd, a.executeCommand(ctx, cmd))
}

func (a *App) finishCommand(ctx context.Context, centralURL string, cmd branchCommand, execErr error) (string, error) {
	status, text := "success", ""
	if execErr != nil {
		status, text = "failed", execErr.Error()
		log.Printf("sync commands: command %d (%s) failed: %v", cmd.ID, cmd.Type, execErr)
	}
	if err := a.store.FinishRanCommand(ctx, db.FinishRanCommandParams{Outcome: status, Error: text, CentralUrl: centralURL, CommandID: cmd.ID}); err != nil {
		log.Printf("sync commands: record command %d: %v", cmd.ID, err)
	}
	return status, execErr
}

// executeCommand dispatches by type to a real, validated local function --
// never raw SQL -- the whole point of routing settings edits through this
// channel instead of central writing to the branch's database directly.
func (a *App) executeCommand(ctx context.Context, cmd branchCommand) error {
	switch cmd.Type {
	case "update_settings":
		return a.executeUpdateSettingsCommand(ctx, cmd.Payload)
	case "remote_return_invoice":
		return a.executeRemoteReturnInvoiceCommand(ctx, cmd.Payload)
	case "set_branch_user_pin":
		return a.executeSetBranchUserPinCommand(ctx, cmd.Payload)
	case "print_shift_report":
		return a.executePrintShiftReportCommand(cmd.Payload)
	case "reprint_invoice":
		return a.executeReprintInvoiceCommand(ctx, cmd.Payload)
	case "edit_return_invoice":
		return a.executeEditReturnInvoiceCommand(ctx, cmd.Payload)
	case "cart_override":
		return a.executeCartOverrideCommand(cmd.Payload)
	case "sync_now":
		a.kickSyncWorker()
		return nil
	case "transfer_decision":
		return a.executeTransferDecisionCommand(ctx, cmd.Payload)
	case "cancel_record":
		return a.executeCancelRecordCommand(ctx, cmd.Payload)
	case "set_expense_from_central":
		return a.executeSetExpenseFromCentralCommand(ctx, cmd.Payload)
	case "review_attendance_request":
		return a.executeReviewAttendanceRequestCommand(cmd.Payload)
	case "replace_shift_balance":
		return a.executeReplaceShiftBalanceCommand(ctx, cmd.Payload)
	case "repair_deal_sales":
		return a.executeRepairDealSalesCommand(ctx, cmd.Payload)
	case "change_invoice_settlement":
		return a.executeChangeInvoiceSettlementCommand(ctx, cmd.Payload)
	case "open_invoice_exchange":
		return a.executeOpenInvoiceExchangeCommand(ctx, cmd.Payload)
	case "merge_salesperson":
		return a.executeMergeSalespersonCommand(ctx, cmd.Payload)
	default:
		return fmt.Errorf("unknown command type %q", cmd.Type)
	}
}

// updateSettingsCommandPayload mirrors branchSettingsPayload in
// sync_settings.go / branchSettingsRequest in central's api/branch_settings.go.
// Every field is a pointer so an absent one leaves the local value exactly
// as it is rather than zeroing it: central sends partial payloads (a
// register's own printer fields, the "apply defaults" subset), and older
// queued commands predate later fields.
//
// Still never carried, so never touched: branch_code, api_key, theme,
// counter number, and the POS admin login password.
type updateSettingsCommandPayload struct {
	BranchName       *string  `json:"branch_name"`
	TaxRate          *float64 `json:"tax_rate"`
	RoundingMode     *string  `json:"rounding_mode"`
	RoundingCurrency *string  `json:"rounding_currency"`
	// Pointers: added after the first version, so an older queued command
	// that predates them must leave the local split alone rather than blank
	// the primary currency and force the order back to default.
	SplitPrimaryCurrency *string `json:"split_primary_currency"`
	SplitPrimaryFirst    *bool   `json:"split_primary_first"`
	// The split's own denomination, independent of the primary currency's
	// cash_rounding_unit (see 000100). Nil leaves it as it is; 0 means "fall
	// back to cash_rounding_unit" and is a valid, explicit value.
	SplitPrimaryStep    *int64          `json:"split_primary_step"`
	ExchangeRate        *int64          `json:"exchange_rate"`
	ExchangeWindowHours *int64          `json:"exchange_window_hours"`
	MarketName          *string         `json:"market_name"`
	MarketPhone         *string         `json:"market_phone"`
	MarketDescription   *string         `json:"market_description"`
	ReturnPolicy        *string         `json:"return_policy"`
	Website             *string         `json:"website"`
	Instagram           *string         `json:"instagram"`
	SocialPlatforms     json.RawMessage `json:"social_platforms"`
	SocialHandles       json.RawMessage `json:"social_handles"`
	SearchButtonEnabled *bool           `json:"search_button_enabled"`

	// behaviour feature flags
	CustomItemDiscountsEnabled    *bool `json:"custom_item_discounts_enabled"`
	CustomItemPricesEnabled       *bool `json:"custom_item_prices_enabled"`
	PerUnitItemPricesEnabled      *bool `json:"per_unit_item_prices_enabled"`
	PriceChangeManualOverrideMode *bool `json:"price_change_manual_override_mode"`
	InvoiceKeyboardMode           *bool `json:"invoice_keyboard_mode"`
	ClientRequired                *bool `json:"client_required"`
	SalespersonPerInvoiceRequired *bool `json:"salesperson_per_invoice_required"`
	NonAdminMonthNavEnabled       *bool `json:"non_admin_month_nav_enabled"`
	OpeningFloatEnabled           *bool `json:"opening_float_enabled"`
	ShiftReportSignatures         *bool `json:"shift_report_signatures"`
	ShiftReportUppercaseHeader    *bool `json:"shift_report_uppercase_header"`
	CountOpeningCashOnClose       *bool `json:"count_opening_cash_on_close"`
	OverchangeConfirmation        *bool `json:"overchange_confirmation"`
	CloseShiftRequiresSync        *bool `json:"close_shift_requires_sync"`
	ScanByCodeEnabled             *bool `json:"scan_by_code_enabled"`
	VariantPickRequired           *bool `json:"variant_pick_required"`
	SyncVerbose                   *bool `json:"sync_verbose"`
	ProductSearchCodeOnly         *bool `json:"product_search_code_only"`
	PriceEditRestricted           *bool `json:"price_edit_restricted"`
	DiscountToggle                *bool `json:"discount_toggle"`
	DiscountToggleDefaultOff      *bool `json:"discount_toggle_default_off"`
	DealsStack                    *bool `json:"deals_stack"`
	RememberItemDiscounts         *bool `json:"remember_item_discounts"`
	// TillLanguage: "fr" | "en" (see SetTillLanguage).
	TillLanguage              *string `json:"till_language"`
	DealToggle                *bool   `json:"deal_toggle"`
	InvoiceRatingsEnabled     *bool   `json:"invoice_ratings_enabled"`
	SoundsEnabled             *bool   `json:"sounds_enabled"`
	HidePaymentMethodCurrency *bool   `json:"hide_payment_method_currency"`
	AutoAppendLbpZeros        *bool   `json:"auto_append_lbp_zeros"`
	AutoCloseStaleShifts      *bool   `json:"auto_close_stale_shifts"`
	VisitorCounterEnabled     *bool   `json:"visitor_counter_enabled"`

	// Cash handling. MaxOverpaymentCents caps how much a payment may exceed
	// the total; the default opening float is what a new shift starts with.
	BranchPhone            *string `json:"branch_phone"`
	MaxOverpaymentCents    *int64  `json:"max_overpayment_cents"`
	DefaultOpeningFloatUsd *int64  `json:"default_opening_float_usd"`
	DefaultOpeningFloatLbp *int64  `json:"default_opening_float_lbp"`

	// DisplayPrefs is a partial object of screen prefs (quick access rows,
	// card text size, theme, ...) -- see displayPrefKeys in display_prefs.go.
	DisplayPrefs json.RawMessage `json:"display_prefs"`

	// OversellMode: "allow" | "warn" | "block" (see checkOversell).
	OversellMode *string `json:"oversell_mode"`
	// PriceEditCodes replaces the list of codes editable by hand.
	PriceEditCodes *string `json:"price_edit_codes"`
	// ProductSearchHiddenFields replaces the columns the product search hides.
	ProductSearchHiddenFields *string `json:"product_search_hidden_fields"`
	// UnknownProductBarcode names the product the "Unknown item" button adds
	// ("" = the built-in placeholder).
	UnknownProductBarcode *string `json:"unknown_product_barcode"`

	// ShiftReceiptUploadMode is an enum, not a flag: 0=off, 1=central,
	// 2=hybrid, 3=local (see shiftUploadMode* in shifts.go).
	ShiftReceiptUploadMode *int64 `json:"shift_receipt_upload_mode"`

	// non-admin page-access locks
	PageUnlockClients      *bool `json:"page_unlock_clients"`
	PageUnlockInventory    *bool `json:"page_unlock_inventory"`
	PageUnlockProducts     *bool `json:"page_unlock_products"`
	PageUnlockTransfers    *bool `json:"page_unlock_transfers"`
	PageUnlockAttendance   *bool `json:"page_unlock_attendance"`
	PageUnlockSalespersons *bool `json:"page_unlock_salespersons"`

	// printing
	PrinterSize      *string  `json:"printer_size"`
	ReceiptWidth     *int64   `json:"receipt_width"`
	ReceiptHeight    *int64   `json:"receipt_height"`
	ReceiptEnabled   *bool    `json:"receipt_enabled"`
	ReceiptFont      *string  `json:"receipt_font"`
	ReceiptBodyFont  *string  `json:"receipt_body_font"`
	ReceiptTitleSize *float64 `json:"receipt_title_size"`
	ReceiptBodySize  *float64 `json:"receipt_body_size"`
	ReceiptCutoff    *bool    `json:"receipt_cutoff"`
	// ReceiptTheme / ReceiptLayout pick the printed invoice's look; either
	// alone keeps the other as it is.
	ReceiptTheme  *string `json:"receipt_theme"`
	ReceiptLayout *string `json:"receipt_layout"`
	// ReceiptTexts is the receipt's wording and hidden parts as JSON
	// (receipt_texts.go); "" is every default.
	ReceiptTexts *string `json:"receipt_texts"`
	// PaymentReminder is the after-checkout "please pay" card as JSON
	// (payment_reminder.go); "" turns it off.
	PaymentReminder *string `json:"payment_reminder"`

	// per-machine device identifiers
	PrinterID      *string `json:"printer_id"`
	ReceiptPrinter *string `json:"receipt_printer"`
	ScreenPort     *string `json:"screen_port"`

	// attendance device config
	AkuvoxIP                   *string `json:"akuvox_ip"`
	AkuvoxUsername             *string `json:"akuvox_username"`
	AkuvoxPassword             *string `json:"akuvox_password"`
	AttendanceApproverPassword *string `json:"attendance_approver_password"`
	// Write-only, like the device password: empty keeps the current one.
	AkuvoxPanelPassword                *string `json:"akuvox_panel_password"`
	AttendanceEnabled                  *bool   `json:"attendance_enabled"`
	AttendanceDuplicateIntervalSeconds *int64  `json:"attendance_duplicate_interval_seconds"`
	AttendanceCashierHistory           *bool   `json:"attendance_cashier_history"`
	AttendanceManagerApprovalEnabled   *bool   `json:"attendance_manager_approval_enabled"`

	// AdminPassword force-sets the local "admin" account's password (plaintext
	// -- central's bcrypt hash is unusable here). Absent/empty = leave it alone.
	AdminPassword *string `json:"admin_password"`
}

func deref[T any](p *T, fallback T) T {
	if p == nil {
		return fallback
	}
	return *p
}

// executeUpdateSettingsCommand applies a remote settings edit by calling
// the exact same App methods the local Settings page's "Save" button calls
// -- so the same validation (tax rate bounds, known/active rounding
// currency, positive exchange rate, branch code normalization, etc.)
// applies whether the edit came from the till or from central. Anything the
// payload doesn't carry is read from the current row first and passed
// through unchanged.
func (a *App) executeUpdateSettingsCommand(ctx context.Context, payload json.RawMessage) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}

	var p updateSettingsCommandPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("decode update_settings payload: %w", err)
	}

	current, err := a.store.GetSettings(ctx)
	if err != nil {
		return fmt.Errorf("load current settings: %w", err)
	}

	if err := a.UpdateSettings(
		deref(p.BranchName, current.BranchName),
		current.BranchCode, // identity/routing, never remotely editable
		current.ApiKey,     // credential, never remotely editable
		deref(p.PrinterID, current.PrinterID),
		deref(p.PrinterSize, current.PrinterSize),
		deref(p.ReceiptPrinter, current.ReceiptPrinter),
		deref(p.ScreenPort, current.ScreenPort),
		deref(p.ReceiptWidth, current.ReceiptWidth),
		deref(p.ReceiptHeight, current.ReceiptHeight),
		deref(p.TaxRate, current.TaxRate),
		deref(p.RoundingMode, current.RoundingMode),
		deref(p.RoundingCurrency, current.RoundingCurrency),
		deref(p.ReceiptEnabled, current.ReceiptEnabled != 0),
		current.SalesInventoryID,
		deref(p.ExchangeRate, current.ExchangeRate),
		deref(p.MaxOverpaymentCents, current.MaxOverpaymentCents),
	); err != nil {
		return fmt.Errorf("update settings: %w", err)
	}

	socialPlatforms := string(p.SocialPlatforms)
	if len(p.SocialPlatforms) == 0 {
		socialPlatforms = current.SocialPlatforms
	}
	socialHandles := string(p.SocialHandles)
	if len(p.SocialHandles) == 0 {
		socialHandles = current.SocialHandles
	}

	if err := a.UpdateReceiptSettings(
		deref(p.MarketName, current.MarketName),
		deref(p.MarketPhone, current.MarketPhone),
		deref(p.BranchPhone, current.BranchPhone),
		deref(p.MarketDescription, current.MarketDescription),
		deref(p.ReturnPolicy, current.ReturnPolicy),
		deref(p.Website, current.Website),
		deref(p.Instagram, current.Instagram),
		socialPlatforms, socialHandles,
		current.CounterNumber,
		deref(p.ReceiptFont, current.ReceiptFont),
		deref(p.ReceiptBodyFont, current.ReceiptBodyFont),
		deref(p.ReceiptTitleSize, current.ReceiptTitleSize),
		deref(p.ReceiptBodySize, current.ReceiptBodySize),
		deref(p.ReceiptCutoff, current.ReceiptCutoff != 0),
	); err != nil {
		return fmt.Errorf("update receipt/market settings: %w", err)
	}

	if p.ExchangeWindowHours != nil {
		if err := a.SetExchangeWindowHours(*p.ExchangeWindowHours); err != nil {
			return fmt.Errorf("update exchange window: %w", err)
		}
	}

	// All three move together or not at all: the query writes all three
	// columns, so a command naming only some still has to carry the rest
	// through unchanged rather than resetting them.
	if p.SplitPrimaryCurrency != nil || p.SplitPrimaryFirst != nil || p.SplitPrimaryStep != nil {
		if err := a.SetSplitDisplay(
			deref(p.SplitPrimaryCurrency, current.SplitPrimaryCurrency),
			deref(p.SplitPrimaryFirst, current.SplitPrimaryFirst != 0),
			deref(p.SplitPrimaryStep, current.SplitPrimaryStep),
		); err != nil {
			return fmt.Errorf("update split display: %w", err)
		}
	}

	// --- feature flags: only touch a flag the command actually carries ---
	flagUpdates := []struct {
		v  *bool
		fn func(bool) error
	}{
		{p.SearchButtonEnabled, a.SetProductSearchEnabled},
		{p.CustomItemDiscountsEnabled, func(b bool) error { return a.setFeatureFlagBool(ctx, customItemDiscountsFlag, b) }},
		{p.CustomItemPricesEnabled, func(b bool) error { return a.setFeatureFlagBool(ctx, customItemPricesFlag, b) }},
		{p.PerUnitItemPricesEnabled, func(b bool) error { return a.setFeatureFlagBool(ctx, perUnitItemPricesFlag, b) }},
		{p.PriceChangeManualOverrideMode, func(b bool) error { return a.setFeatureFlagBool(ctx, priceChangeManualOverrideFlag, b) }},
		{p.InvoiceKeyboardMode, func(b bool) error { return a.setFeatureFlagBool(ctx, invoiceKeyboardModeFlag, b) }},
		{p.ClientRequired, func(b bool) error { return a.setFeatureFlagBool(ctx, clientRequiredFlag, b) }},
		{p.SalespersonPerInvoiceRequired, func(b bool) error {
			return a.setFeatureFlagBool(ctx, salespersonPerInvoiceRequiredFlag, b)
		}},
		{p.NonAdminMonthNavEnabled, func(b bool) error {
			return a.setFeatureFlagBool(ctx, nonAdminMonthNavEnabledFlag, b)
		}},
		{p.OpeningFloatEnabled, func(b bool) error { return a.setFeatureFlagBool(ctx, openingFloatEnabledFlag, b) }},
		{p.ShiftReportSignatures, a.SetShiftReportSignaturesEnabled},
		{p.ShiftReportUppercaseHeader, a.SetShiftReportUppercaseHeaderEnabled},
		{p.CountOpeningCashOnClose, func(b bool) error { return a.setFeatureFlagBool(ctx, countOpeningCashOnCloseFlag, b) }},
		{p.OverchangeConfirmation, func(b bool) error { return a.setFeatureFlagBool(ctx, overchangeConfirmationFlag, b) }},
		{p.CloseShiftRequiresSync, a.SetCloseShiftRequiresSyncEnabled},
		{p.ScanByCodeEnabled, a.SetScanByCodeEnabled},
		{p.VariantPickRequired, a.SetVariantPickRequiredEnabled},
		{p.SyncVerbose, a.SetSyncVerboseEnabled},
		{p.ProductSearchCodeOnly, a.SetProductSearchCodeOnly},
		{p.PriceEditRestricted, a.SetPriceEditRestricted},
		{p.DiscountToggle, a.SetDiscountToggleEnabled},
		{p.DiscountToggleDefaultOff, a.SetDiscountToggleDefaultOff},
		{p.DealsStack, a.SetDealsStackEnabled},
		{p.RememberItemDiscounts, a.SetRememberItemDiscounts},
		{p.DealToggle, a.SetDealToggleEnabled},
		{p.InvoiceRatingsEnabled, a.SetInvoiceRatingsEnabled},
		{p.SoundsEnabled, a.SetSoundsEnabled},
		{p.HidePaymentMethodCurrency, a.SetHidePaymentMethodCurrency},
		{p.AutoAppendLbpZeros, a.SetAutoAppendLbpZerosEnabled},
		{p.AutoCloseStaleShifts, a.SetAutoCloseStaleShiftsEnabled},
		{p.VisitorCounterEnabled, a.SetVisitorCounterEnabled},
		{p.PageUnlockClients, func(b bool) error { return a.SetPageUnlocked("clients", b) }},
		{p.PageUnlockInventory, func(b bool) error { return a.SetPageUnlocked("inventory", b) }},
		{p.PageUnlockProducts, func(b bool) error { return a.SetPageUnlocked("products", b) }},
		{p.PageUnlockTransfers, func(b bool) error { return a.SetPageUnlocked("transfers", b) }},
		{p.PageUnlockAttendance, func(b bool) error { return a.SetPageUnlocked("attendance", b) }},
		{p.PageUnlockSalespersons, func(b bool) error { return a.SetPageUnlocked("salespersons", b) }},
		{p.AttendanceCashierHistory, a.SetAttendanceCashierHistoryEnabled},
		{p.AttendanceManagerApprovalEnabled, a.SetAttendanceManagerApprovalEnabled},
	}
	for _, u := range flagUpdates {
		if u.v == nil {
			continue
		}
		if err := u.fn(*u.v); err != nil {
			return fmt.Errorf("update feature flag: %w", err)
		}
	}

	if p.ReceiptTheme != nil || p.ReceiptLayout != nil {
		theme, layout := a.receiptLook()
		if err := a.SetReceiptLook(deref(p.ReceiptTheme, theme), deref(p.ReceiptLayout, layout)); err != nil {
			return fmt.Errorf("update receipt look: %w", err)
		}
	}

	if p.ReceiptTexts != nil {
		if err := a.SetReceiptTexts(*p.ReceiptTexts); err != nil {
			return fmt.Errorf("update receipt texts: %w", err)
		}
	}

	if p.PaymentReminder != nil {
		if err := a.SetPaymentReminder(*p.PaymentReminder); err != nil {
			return fmt.Errorf("update payment reminder: %w", err)
		}
	}

	if p.ProductSearchHiddenFields != nil {
		if err := a.SetProductSearchHiddenFields(*p.ProductSearchHiddenFields); err != nil {
			return fmt.Errorf("update product search fields: %w", err)
		}
	}

	if p.UnknownProductBarcode != nil {
		if err := a.SetUnknownProductBarcode(*p.UnknownProductBarcode); err != nil {
			return fmt.Errorf("update unknown product: %w", err)
		}
	}

	if p.PriceEditCodes != nil {
		if err := a.SetPriceEditCodes(*p.PriceEditCodes); err != nil {
			return fmt.Errorf("update price edit codes: %w", err)
		}
	}

	// An empty value is a central that has no choice to send.
	if p.TillLanguage != nil && *p.TillLanguage != "" {
		if err := a.SetTillLanguage(*p.TillLanguage); err != nil {
			return fmt.Errorf("update till language: %w", err)
		}
	}

	if p.OversellMode != nil {
		if err := a.SetOversellMode(*p.OversellMode); err != nil {
			return fmt.Errorf("update oversell mode: %w", err)
		}
	}

	if p.ShiftReceiptUploadMode != nil {
		if err := a.SetShiftReceiptUploadMode(*p.ShiftReceiptUploadMode); err != nil {
			return fmt.Errorf("update shift receipt upload mode: %w", err)
		}
	}

	// Not through UpdateDefaultOpeningFloat: that asks for the manager
	// password a person at the till types, which central's authenticated
	// command channel stands in for. Its other rule (never negative) holds.
	if p.DefaultOpeningFloatUsd != nil || p.DefaultOpeningFloatLbp != nil {
		usd := deref(p.DefaultOpeningFloatUsd, current.DefaultOpeningFloatUsd)
		lbp := deref(p.DefaultOpeningFloatLbp, current.DefaultOpeningFloatLbp)
		if usd < 0 || lbp < 0 {
			return fmt.Errorf("opening float cannot be negative")
		}
		if err := a.store.UpdateDefaultOpeningFloat(ctx, db.UpdateDefaultOpeningFloatParams{
			DefaultOpeningFloatUsd: usd,
			DefaultOpeningFloatLbp: lbp,
		}); err != nil {
			return fmt.Errorf("update default opening float: %w", err)
		}
	}

	if len(p.DisplayPrefs) > 0 && string(p.DisplayPrefs) != "null" {
		if err := a.applyRemoteDisplayPrefs(p.DisplayPrefs); err != nil {
			return err
		}
	}

	// --- attendance device config ---
	if p.AkuvoxIP != nil || p.AkuvoxUsername != nil || p.AkuvoxPassword != nil || p.AttendanceEnabled != nil {
		curIP, curUser, _, curEnabled, _, acErr := a.attendanceConfig()
		if acErr != nil {
			curIP, curUser, curEnabled = "", "", false
		}
		if err := a.UpdateAttendanceConfig(
			deref(p.AkuvoxIP, curIP),
			deref(p.AkuvoxUsername, curUser),
			deref(p.AkuvoxPassword, ""), // "" tells UpdateAttendanceConfig to keep the current password
			deref(p.AttendanceEnabled, curEnabled),
		); err != nil {
			return fmt.Errorf("update attendance config: %w", err)
		}
	}
	if p.AttendanceDuplicateIntervalSeconds != nil {
		if err := a.SetAttendanceDuplicateInterval(*p.AttendanceDuplicateIntervalSeconds); err != nil {
			return fmt.Errorf("update attendance duplicate interval: %w", err)
		}
	}
	if p.AttendanceApproverPassword != nil && *p.AttendanceApproverPassword != "" {
		if err := a.UpdateAttendanceApproverPassword(*p.AttendanceApproverPassword); err != nil {
			return fmt.Errorf("update attendance approver password: %w", err)
		}
	}

	if p.AkuvoxPanelPassword != nil && *p.AkuvoxPanelPassword != "" {
		if err := a.UpdateAttendancePanelPassword(*p.AkuvoxPanelPassword); err != nil {
			return fmt.Errorf("update attendance panel password: %w", err)
		}
	}

	if p.AdminPassword != nil && *p.AdminPassword != "" {
		if err := a.ForceSetAdminPassword(*p.AdminPassword); err != nil {
			return fmt.Errorf("update admin password: %w", err)
		}
	}

	// Most setters above don't announce themselves; the open sale screen,
	// nav counter and the like reload on this.
	a.emitSettingsChanged()
	return nil
}

type printShiftReportPayload struct {
	// BranchShiftID is this till's own shifts.id, as it reported it in
	// shift_close (central's branch_shifts.branch_shift_id).
	BranchShiftID int64 `json:"branch_shift_id"`
}

// executePrintShiftReportCommand reprints a closed shift's end-of-shift
// receipt on this till's printer -- the same PrintClosedShiftReceipt the
// Shifts page's print button calls, so it prints exactly what that would.
func (a *App) executePrintShiftReportCommand(payload json.RawMessage) error {
	var p printShiftReportPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("decode print_shift_report payload: %w", err)
	}
	result, err := a.PrintClosedShiftReceipt(p.BranchShiftID)
	if err != nil {
		return err
	}
	if printed, _ := result["receiptPrinted"].(bool); !printed {
		return fmt.Errorf("receipt printing is turned off on this till")
	}
	return nil
}

type reprintInvoicePayload struct {
	ClientRef string `json:"client_ref"`
}

// executeReprintInvoiceCommand reprints a sale or return receipt, found by
// the client_ref this till gave it, through the same ReprintInvoice the
// invoice list uses.
func (a *App) executeReprintInvoiceCommand(ctx context.Context, payload json.RawMessage) error {
	var p reprintInvoicePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("decode reprint_invoice payload: %w", err)
	}
	p.ClientRef = strings.TrimSpace(p.ClientRef)
	if p.ClientRef == "" {
		return fmt.Errorf("client_ref is required")
	}
	invoiceID, err := a.store.GetInvoiceIDByClientRef(ctx, p.ClientRef)
	if err != nil {
		return fmt.Errorf("invoice not found for client_ref %q: %w", p.ClientRef, err)
	}
	return a.ReprintInvoice(invoiceID)
}

type setBranchUserPinPayload struct {
	Username string `json:"username"`
	Pin      string `json:"pin"`
}

// executeSetBranchUserPinCommand sets a synced POS user's PIN. Central never
// sends the PIN in the roster feed (see applySyncedBranchUser) -- it comes
// here as plaintext over the authenticated command channel and is hashed
// locally. If the roster pull hasn't created the user yet, create it now
// with a cashier role; the next pull adopts it by username and fills in the
// real role / remote_id.
func (a *App) executeSetBranchUserPinCommand(ctx context.Context, payload json.RawMessage) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	var p setBranchUserPinPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("decode set_branch_user_pin payload: %w", err)
	}
	p.Username = strings.TrimSpace(p.Username)
	if p.Username == "" || strings.TrimSpace(p.Pin) == "" {
		return fmt.Errorf("username and pin are required")
	}

	rows, err := a.store.SetUserPasswordHashByUsername(ctx, db.SetUserPasswordHashByUsernameParams{
		PasswordHash: hashPassword(p.Pin),
		Username:     p.Username,
	})
	if err != nil {
		return fmt.Errorf("set pin: %w", err)
	}
	if rows > 0 {
		return nil
	}

	role, err := a.store.GetRoleByName(ctx, "cashier")
	if err != nil {
		return fmt.Errorf("resolve cashier role for new synced user: %w", err)
	}
	_, err = a.store.CreateUser(ctx, db.CreateUserParams{
		Username:     p.Username,
		PasswordHash: hashPassword(p.Pin),
		RoleID:       role.ID,
		Active:       1,
	})
	return err
}

// remoteReturnInvoiceCommandPayload mirrors the payload central's
// requestRemoteReturn builds (see ui/src/composables/useBranchInvoices.js and
// api/branch_command.go in the central repo): client_ref identifies the
// original sale to return by this install's own client_ref (not central's
// branch_invoice_id, which is only carried along for correlation/logging).
type remoteReturnInvoiceCommandPayload struct {
	ClientRef       string `json:"client_ref"`
	BranchInvoiceID int64  `json:"branch_invoice_id"`
	Reason          string `json:"reason"`
	// Items is optional -- central's admin UI sends the specific
	// products/quantities an operator picked to return. Empty/absent
	// preserves the old behavior (return every line at full quantity), so
	// any command already sitting in central's pending queue from before
	// item-level selection existed still executes the same way.
	// BranchProductID is this install's own local products.id -- central
	// only ever echoes it back, it never assigns or reinterprets it (see
	// branch_invoice_items in central's db/migrations).
	Items []remoteReturnInvoiceItemPayload `json:"items"`
	// Cancel asks for the whole sale to be cancelled (see cancelInvoice)
	// rather than returned; Items is ignored then.
	Cancel bool `json:"cancel"`
	// Replacements turns the return into an exchange: these go out to the
	// customer in place of the returned items, priced from this till's
	// own lists like any replacement.
	Replacements []remoteReplacementPayload `json:"replacements"`
	// PrintReceipt is central's "Print the receipt on the till": false never
	// prints this return's receipt; absent (or true, ticked) leaves it to
	// this till's "Print return receipts" setting.
	PrintReceipt *bool `json:"print_receipt"`
	// Payments are the refund (or, on an exchange, what's paid or given back)
	// as central's admin split it between payment methods; they must add up
	// to the till's own total. Empty: the till settles it on its own.
	Payments []remotePayment `json:"payments"`
}

// receipt is the payload's receipt choice: an untick is a refusal; a tick
// or nothing at all follows the setting.
func (p remoteReturnInvoiceCommandPayload) receipt() receiptChoice {
	if p.PrintReceipt != nil && !*p.PrintReceipt {
		return receiptSkip
	}
	return receiptAsSettings
}

// remoteReplacementPayload names a product the way central knows it (see
// withTillReplacements in central's api/branch_command.go): its uid, which the
// product sync stamped here, and its barcode for one that hasn't got a uid.
type remoteReplacementPayload struct {
	ProductUID string `json:"product_uid"`
	Barcode    string `json:"barcode"`
	Quantity   int64  `json:"quantity"`
}

type remoteReturnInvoiceItemPayload struct {
	BranchProductID int64 `json:"branch_product_id"`
	Quantity        int64 `json:"quantity"`
	// UnitPrice, when central sends it, is the sold line's unit price, so a
	// product sold at two prices on one sale is returned at the right one.
	UnitPrice *int64 `json:"unit_price"`
	// Discount and SaleOption, when central sends them, tell apart lines sold
	// at one shelf price: a unit off the 50% stand from one off the $10 stand.
	Discount   *int64 `json:"discount"`
	SaleOption string `json:"sale_option"`
}

// names reports whether the requested item is this sold line.
func (r remoteReturnInvoiceItemPayload) names(line db.InvoiceProduct) bool {
	return line.ProductID == r.BranchProductID &&
		(r.UnitPrice == nil || line.UnitPrice == *r.UnitPrice) &&
		(r.Discount == nil || line.Discount == *r.Discount) &&
		(r.SaleOption == "" || line.SaleOption == r.SaleOption)
}

// executeRemoteReturnInvoiceCommand looks up the original sale by the
// client_ref central sent, builds a return of either the requested items
// (p.Items) or every line at full quantity (if none were specified), and
// checks it out through checkoutAdminReturnInvoice -- the same return path
// (and therefore the same validation, pricing, and branch-invoice-sync
// queuing) an admin-triggered return already uses locally. It never
// fabricates the return invoice outside that path.
func (a *App) executeRemoteReturnInvoiceCommand(ctx context.Context, payload json.RawMessage) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}

	var p remoteReturnInvoiceCommandPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("decode remote_return_invoice payload: %w", err)
	}
	p.ClientRef = strings.TrimSpace(p.ClientRef)
	if p.ClientRef == "" {
		return fmt.Errorf("client_ref is required")
	}

	invoiceID, err := a.store.GetInvoiceIDByClientRef(ctx, p.ClientRef)
	if err != nil {
		return fmt.Errorf("original invoice not found for client_ref %q: %w", p.ClientRef, err)
	}
	if _, err := a.store.GetSalesInvoiceByID(ctx, invoiceID); err != nil {
		return fmt.Errorf("load original invoice: %w", err)
	}
	lines, err := a.store.ListInvoiceProducts(ctx, invoiceID)
	if err != nil {
		return fmt.Errorf("load original invoice lines: %w", err)
	}
	if len(lines) == 0 {
		return fmt.Errorf("original invoice has no items to return")
	}

	if p.Cancel {
		notes := strings.TrimSpace(p.Reason)
		if notes == "" {
			notes = "Cancelled from central"
		}
		if err := a.cancelInvoice(ctx, invoiceID, notes, p.receipt()); err != nil {
			return fmt.Errorf("cancel invoice: %w", err)
		}
		return nil
	}

	salespersonID, err := a.returnSalespersonID(ctx, lines)
	if err != nil {
		return err
	}

	var linesToReturn []returnLine
	if len(p.Items) > 0 {
		// Item-level selection: only the requested products, at the
		// requested (possibly partial) quantity each. A product can sit on
		// several lines of one sale (a deal keeps its paid and free units
		// apart, and two scans at different prices stay apart), so a
		// request is spread over every line of its product -- at its price
		// when central sends one -- and never takes more than they hold
		// between them. Which unit counts as free is the return's own call
		// (validateAndPriceExchange).
		linesToReturn = make([]returnLine, 0, len(p.Items))
		taken := make([]int64, len(lines))
		for _, requested := range p.Items {
			if requested.Quantity <= 0 {
				return fmt.Errorf("requested quantity %d for product %d must be positive", requested.Quantity, requested.BranchProductID)
			}
			onSale := false
			left := requested.Quantity
			for i := range lines {
				if !requested.names(lines[i]) {
					continue
				}
				onSale = true
				take := min(left, lines[i].Quantity-taken[i])
				if take <= 0 {
					continue
				}
				taken[i] += take
				left -= take
				linesToReturn = append(linesToReturn, returnLine{line: lines[i], quantity: take})
				if left == 0 {
					break
				}
			}
			if !onSale {
				return fmt.Errorf("product %d is not on the original invoice", requested.BranchProductID)
			}
			if left > 0 {
				return fmt.Errorf("requested quantity %d for product %d exceeds what the original invoice holds", requested.Quantity, requested.BranchProductID)
			}
		}
	} else {
		// No items specified -- fall back to returning every line at full
		// quantity, same as before item-level selection existed.
		linesToReturn = fullReturnLines(lines)
	}

	paymentsJSON, err := a.remotePaymentsJSON(ctx, p.Payments)
	if err != nil {
		return err
	}

	if len(p.Replacements) > 0 {
		return a.executeRemoteExchange(ctx, invoiceID, salespersonID, linesToReturn, p.Replacements, p.Reason, p.receipt(), paymentsJSON)
	}

	itemsJSON, err := a.returnItemsJSON(ctx, linesToReturn)
	if err != nil {
		return err
	}
	if paymentsJSON != "" {
		notes := strings.TrimSpace(p.Reason)
		if notes == "" {
			notes = "Remote return"
		}
		policy := exchangePolicy{allowLate: true, allowLowerTotal: true, returnOnly: true, receipt: p.receipt(), exactPayments: true}
		if _, err := a.checkoutReturnExchangeInvoice(itemsJSON, paymentsJSON, invoiceID, salespersonID, notes, 0, policy); err != nil {
			return fmt.Errorf("checkout return: %w", err)
		}
		return nil
	}

	accounts, err := a.store.ListCashboxAccounts(ctx)
	if err != nil || len(accounts) == 0 {
		return fmt.Errorf("no payment account configured for settlement")
	}

	notes := strings.TrimSpace(p.Reason)
	if notes == "" {
		notes = "Remote return"
	}

	_, err = a.checkoutAdminReturnInvoice(itemsJSON, invoiceID, salespersonID, accounts[0].ID, notes, p.receipt())
	if err != nil {
		return fmt.Errorf("checkout return: %w", err)
	}
	return nil
}

// executeRemoteExchange takes lines back and hands out central's replacements
// on one exchange invoice, through the same admin exchange path (late, and
// allowed to come to less than what's returned) a local admin exchange uses.
// The difference is settled on the sale's own payment account, as a cancel
// refunds to it.
func (a *App) executeRemoteExchange(ctx context.Context, invoiceID, salespersonID int64, returned []returnLine, replacements []remoteReplacementPayload, reason string, receipt receiptChoice, paymentsJSON string) error {
	itemsJSON, err := a.returnItemsJSON(ctx, returned)
	if err != nil {
		return err
	}
	var items []exchangeLine
	if err := json.Unmarshal([]byte(itemsJSON), &items); err != nil {
		return fmt.Errorf("build exchange items: %w", err)
	}
	for _, r := range replacements {
		if r.Quantity <= 0 {
			return fmt.Errorf("replacement quantity must be positive")
		}
		product, err := a.replacementProduct(ctx, r)
		if err != nil {
			return err
		}
		if product.IsActive == 0 {
			return fmt.Errorf("replacement %s is inactive here", product.Barcode)
		}
		items = append(items, exchangeLine{Code: product.Code, Barcode: product.Barcode, Qty: r.Quantity})
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return fmt.Errorf("build exchange items: %w", err)
	}

	source, err := a.store.GetSalesInvoiceByID(ctx, invoiceID)
	if err != nil {
		return fmt.Errorf("load original invoice: %w", err)
	}
	notes := strings.TrimSpace(reason)
	if notes == "" {
		notes = "Remote exchange"
	}
	policy := adminReturnExchangePolicy
	policy.receipt = receipt
	settlement := source.CashboxID
	if paymentsJSON != "" {
		// Central's admin split the difference between methods.
		policy.exactPayments = true
		settlement = 0
	}
	if _, err := a.checkoutReturnExchangeInvoice(string(encoded), paymentsJSON, invoiceID, salespersonID, notes, settlement, policy); err != nil {
		return fmt.Errorf("checkout exchange: %w", err)
	}
	return nil
}

// replacementProduct finds central's product here by uid, then by barcode.
func (a *App) replacementProduct(ctx context.Context, r remoteReplacementPayload) (db.Product, error) {
	if uid := strings.TrimSpace(r.ProductUID); uid != "" {
		if product, err := a.store.GetProductByUID(ctx, sql.NullString{String: uid, Valid: true}); err == nil {
			return product, nil
		}
	}
	if barcode := strings.TrimSpace(r.Barcode); barcode != "" {
		if product, err := a.store.GetProductByBarcode(ctx, barcode); err == nil {
			return product, nil
		}
	}
	return db.Product{}, fmt.Errorf("replacement %s isn't on this till yet -- sync products and retry", r.Barcode)
}

type transferDecisionPayload struct {
	ClientRef string `json:"client_ref"`
	Status    string `json:"status"`
}

// executeTransferDecisionCommand records central's approve/cancel of a
// transfer this till proposed, the moment it's made -- the same status
// write the transfer_requests pull does (applySyncedTransferRequest), which
// stays as the fallback for a till that missed the command. A ref this till
// doesn't have fails the command so central shows it, rather than
// acknowledging a decision that went nowhere.
func (a *App) executeTransferDecisionCommand(ctx context.Context, payload json.RawMessage) error {
	var p transferDecisionPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("decode transfer_decision payload: %w", err)
	}
	p.ClientRef = strings.TrimSpace(p.ClientRef)
	if p.ClientRef == "" || p.Status == "" {
		return fmt.Errorf("client_ref and status are required")
	}
	if _, err := a.store.GetTransferRequestByClientRef(ctx, p.ClientRef); err != nil {
		return fmt.Errorf("transfer request %q not found on this till: %w", p.ClientRef, err)
	}
	if err := applySyncedTransferRequest(ctx, a.store.Queries, syncedTransferRequest{
		ClientRef: p.ClientRef,
		Status:    p.Status,
	}); err != nil {
		return fmt.Errorf("record transfer decision: %w", err)
	}
	a.emitSyncApplied("transfer_requests")
	return nil
}

// replaceShiftBalancePayload names the payment methods by name: cashbox
// accounts are synced from central and matched by name on the till (see
// applySyncedCashboxAccount), so central's ids mean nothing here.
type replaceShiftBalancePayload struct {
	FromAccount   string `json:"from_account"`
	ToAccount     string `json:"to_account"`
	AmountCents   int64  `json:"amount_cents"`
	AllowNegative bool   `json:"allow_negative"`
}

// executeReplaceShiftBalanceCommand swaps (or, with allow_negative,
// transfers) a balance in this till's open shift -- the same validation the
// Shifts page's swap dialog uses, minus its admin check: central only queues
// an allow_negative command for a user with its own permission for it.
// Only the open shift: a closed shift has already reported its totals.
func (a *App) executeReplaceShiftBalanceCommand(ctx context.Context, payload json.RawMessage) error {
	var p replaceShiftBalancePayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("decode replace_shift_balance payload: %w", err)
	}
	shift, err := a.store.GetOpenShift(ctx)
	if err != nil {
		return fmt.Errorf("no open shift on this till: %w", err)
	}
	from, err := a.store.GetCashboxAccountByName(ctx, strings.TrimSpace(p.FromAccount))
	if err != nil {
		return fmt.Errorf("payment method %q not found on this till", p.FromAccount)
	}
	to, err := a.store.GetCashboxAccountByName(ctx, strings.TrimSpace(p.ToAccount))
	if err != nil {
		return fmt.Errorf("payment method %q not found on this till", p.ToAccount)
	}
	if err := a.replaceShiftBalance(shift.ID, from.ID, to.ID, p.AmountCents, p.AllowNegative); err != nil {
		return err
	}
	a.emitSyncApplied("shift_balances")
	return nil
}
