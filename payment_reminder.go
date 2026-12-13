package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// PaymentReminder is the "please pay" card kashi can turn on for a branch
// that is behind on what it owes (hosting, licence). While it is on, the till
// shows it after every checkout, and the cashier can only close it after
// LockSeconds. PrintDelaySeconds holds every receipt back that long before it
// prints. Every word and the logo come from kashi, so it can name whichever
// provider the money is for.
type PaymentReminder struct {
	Enabled           bool   `json:"enabled"`
	Logo              string `json:"logo"`     // data: URL or https URL; "" shows a warning icon
	Badge             string `json:"badge"`    // e.g. "CANCELLATION WARNING"
	Title             string `json:"title"`    // e.g. "VPS hosting"
	Subtitle          string `json:"subtitle"` // e.g. "2 months unpaid: $80"
	Message           string `json:"message"`  // the red line
	LockSeconds       int64  `json:"lock_seconds"`
	PrintDelaySeconds int64  `json:"print_delay_seconds"`
	// StopDate (YYYY-MM-DD) is the day the card says the till stops working;
	// the card counts the days down to it. Only a note: nothing stops.
	StopDate string `json:"stop_date"`
	// UnpaidSince (YYYY-MM-DD), when set, makes the line under the title
	// count the monthly bills due, one more on every 13th ("2 months due")
	// on the till's calendar, in place of Subtitle.
	UnpaidSince string `json:"unpaid_since"`
	// AmountDueCents (USD cents), when above 0, leads the sync dialog's
	// hosting row: "41.48$ (2 months due)". The checkout card leaves it out.
	AmountDueCents int64 `json:"amount_due_cents"`
}

const (
	paymentReminderDefaultLock = 10 // also the least wait: a card sent with less waits this long
	paymentReminderMaxLock     = 60
	paymentReminderMaxDelay    = 30
	// A logo is stored inline; anything bigger than this is refused rather
	// than bloating every settings read.
	paymentReminderMaxLogoBytes = 300_000
)

// normalizePaymentReminder trims the texts, fills the defaults an enabled
// card needs, and keeps the seconds in range.
func normalizePaymentReminder(r PaymentReminder) PaymentReminder {
	r.Logo = strings.TrimSpace(r.Logo)
	r.Badge = strings.TrimSpace(r.Badge)
	r.Title = strings.TrimSpace(r.Title)
	r.Subtitle = strings.TrimSpace(r.Subtitle)
	r.Message = strings.TrimSpace(r.Message)
	r.StopDate = validReminderDate(r.StopDate)
	r.UnpaidSince = validReminderDate(r.UnpaidSince)
	if r.Badge == "" {
		r.Badge = "PAYMENT OVERDUE"
	}
	if r.Title == "" {
		r.Title = "Service renewal"
	}
	if r.Message == "" {
		r.Message = "Past due. Renew now to avoid permanent cancellation."
	}
	r.LockSeconds = max(paymentReminderDefaultLock, min(r.LockSeconds, paymentReminderMaxLock))
	r.PrintDelaySeconds = max(0, min(r.PrintDelaySeconds, paymentReminderMaxDelay))
	r.AmountDueCents = max(0, r.AmountDueCents)
	return r
}

// validReminderDate is the trimmed YYYY-MM-DD date, or "" when unreadable.
func validReminderDate(s string) string {
	s = strings.TrimSpace(s)
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return ""
	}
	return s
}

// parsePaymentReminder reads the stored JSON; "" or anything unreadable is off.
func parsePaymentReminder(raw string) PaymentReminder {
	var r PaymentReminder
	if strings.TrimSpace(raw) == "" || json.Unmarshal([]byte(raw), &r) != nil {
		return PaymentReminder{}
	}
	if !r.Enabled {
		return PaymentReminder{}
	}
	return normalizePaymentReminder(r)
}

// SetPaymentReminder stores the card from central's update_settings; raw is
// the JSON, "" (or enabled false) turns it off.
func (a *App) SetPaymentReminder(raw string) error {
	if a.store == nil {
		return fmt.Errorf("database not initialized")
	}
	stored := ""
	if strings.TrimSpace(raw) != "" {
		var r PaymentReminder
		if err := json.Unmarshal([]byte(raw), &r); err != nil {
			return fmt.Errorf("payment reminder: %w", err)
		}
		if len(r.Logo) > paymentReminderMaxLogoBytes {
			return fmt.Errorf("payment reminder: logo is too big")
		}
		if r.Enabled {
			b, err := json.Marshal(normalizePaymentReminder(r))
			if err != nil {
				return err
			}
			stored = string(b)
		}
	}
	if err := a.store.SetPaymentReminder(a.ctx, stored); err != nil {
		return err
	}
	a.emitSettingsChanged()
	return nil
}

// paymentReminder is the card as stored; Enabled false when it is off.
func (a *App) paymentReminder() PaymentReminder {
	if a.store == nil {
		return PaymentReminder{}
	}
	raw, err := a.store.GetPaymentReminder(a.ctx)
	if err != nil {
		return PaymentReminder{}
	}
	return parsePaymentReminder(raw)
}

// paymentReminderSleep is time.Sleep; tests swap it to see the delay.
var paymentReminderSleep = time.Sleep

// holdReceiptForPaymentReminder waits the card's print delay, if it is on.
func (a *App) holdReceiptForPaymentReminder() {
	if r := a.paymentReminder(); r.Enabled && r.PrintDelaySeconds > 0 {
		paymentReminderSleep(time.Duration(r.PrintDelaySeconds) * time.Second)
	}
}
