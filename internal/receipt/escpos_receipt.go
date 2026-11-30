package receipt

import (
	"bytes"
	"fmt"
	"kashi-pos/internal/money"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	esc     = 0x1b
	gs      = 0x1d
	cutMode = 0x56
)

// defaultReturnPolicy is printed under EXCHANGE POLICY when the branch set
// none.
const defaultReturnPolicy = "Exchanges accepted within 3 days."

func BuildESCPosReceipt(data PrintReceiptData) []byte {
	width := int(data.ReceiptWidth)
	if width <= 0 {
		width = 80
	}
	columns := 48
	if width <= 58 {
		columns = 32
	}
	separator := strings.Repeat("-", columns)

	var out bytes.Buffer
	out.Write([]byte{esc, '@'})
	writeESCPosCentered(&out, data.StoreName, columns, true)
	writeESCPosCentered(&out, data.Branch, columns, false)
	if data.Description != "" {
		for _, line := range strings.Split(data.Description, "\n") {
			writeESCPosCentered(&out, line, columns, false)
		}
		writeESCPosCentered(&out, "Invoice# "+data.ReceiptNo, columns, false)
		writeESCPosCentered(&out, currentReceiptDate(), columns, false)
	}
	branchPhone := data.BranchPhone
	if branchPhone == "" {
		branchPhone = data.Phone
	}
	if branchPhone != "" {
		writeESCPosCentered(&out, branchPhone, columns, false)
	}
	if data.Website != "" {
		writeESCPosCentered(&out, data.Website, columns, false)
	}
	out.WriteString(separator + "\n")
	writeESCPosLine(&out, "Salesman:", formatReceiptSalesperson(data.Salesperson), columns)
	writeESCPosLine(&out, data.Texts.word("meta_customer", "Customer")+":", FallbackReceiptValue(data.Customer, ReceiptWalkInLabel), columns)
	if data.RegisterName != "" {
		writeESCPosLine(&out, "Register:", data.RegisterName, columns)
	}
	if strings.TrimSpace(data.Notes) != "" {
		writeESCPosText(&out, data.Texts.word("note_label", "Note")+": "+strings.TrimSpace(data.Notes))
	}
	out.WriteString(separator + "\n")
	writeESCPosLine(&out, data.Texts.word("col_item", "ITEM"), data.Texts.word("col_total", "TOTAL"), columns)
	out.WriteString(separator + "\n")

	var subtotal, totalDiscount float64
	for _, item := range itemsAsPrinted(data.Texts, data.Items) {
		gross, discount, lineTotal := ItemAmounts(item)
		subtotal += gross
		totalDiscount += discount
		amount := fmt.Sprintf("$%.2f", lineTotal)
		if item.Free && lineTotal <= 0.005 {
			amount = "FREE"
		}
		writeESCPosLine(&out, sanitizeESCPos(item.Name), amount, columns)
		if code := itemCodeUnderName(item); code != "" {
			writeESCPosText(&out, "  "+sanitizeESCPos(code))
		}
		if note := priceNoteText(item); note != "" {
			writeESCPosText(&out, "  "+sanitizeESCPos(note))
		}
		qtyLine := fmt.Sprintf("%.0f x $%.2f", item.Qty, item.Price)
		if item.Discount > 0 {
			qtyLine += fmt.Sprintf(" (-%.0f%%)", item.Discount)
		}
		writeESCPosText(&out, "  "+qtyLine)
	}

	grandTotal := float64(data.GrandTotalCents) / 100
	tax := float64(data.TaxCents) / 100
	// grandTotal - (subtotal - totalDiscount) is tax PLUS the cash-grid snap
	// checkout applies to the total, so it can't stand in for tax: at a 0%
	// rate it printed a stray "Tax" of a few cents. Tax is passed in, and
	// whatever is left over is the rounding.
	invoiceDisc := float64(data.InvoiceDiscount.Cents) / 100
	rounding := grandTotal - (subtotal - totalDiscount - invoiceDisc) - tax
	out.WriteString(separator + "\n")
	if !data.Texts.elementHidden("subtotal") {
		writeESCPosLine(&out, data.Texts.word("subtotal", "Subtotal"), fmt.Sprintf("$%.2f", subtotal), columns)
	}
	writeESCPosLine(&out, data.Texts.word("discount", "Discount"), fmt.Sprintf("-$%.2f", totalDiscount), columns)
	if data.InvoiceDiscount.Cents > 0 {
		// Deals that added up ("A + B + C") take a line each when they don't
		// fit beside the amount, the amount on the last.
		amount := fmt.Sprintf("-$%.2f", invoiceDisc)
		lines := SplitDealWords(data.Texts.invoiceDiscountWords(data.InvoiceDiscount), func(s string) bool {
			return utf8.RuneCountInString(sanitizeESCPos(s)) <= columns-utf8.RuneCountInString(amount)-1
		})
		for _, l := range lines[:len(lines)-1] {
			writeESCPosText(&out, l)
		}
		writeESCPosLine(&out, sanitizeESCPos(lines[len(lines)-1]), amount, columns)
	}
	if math.Abs(rounding) > 0.005 {
		writeESCPosLine(&out, data.Texts.word("rounding", "Rounding"), fmt.Sprintf("$%.2f", rounding), columns)
	}
	out.WriteString(separator + "\n")
	writeESCPosBoldLine(&out, data.Texts.word("total", "TOTAL"), fmt.Sprintf("$%.2f", grandTotal), columns)
	if currency := data.RoundingCurrency; currency.UnitsPerUsdMicros > 0 {
		if roundedUnits, err := money.RoundCurrencyUnitsFromCents(data.GrandTotalCents, currency.UnitsPerUsdMicros, currency.CashRoundingUnit, data.RoundingMode); err == nil {
			if !data.Texts.elementHidden("equivalent") {
				label := strings.ReplaceAll(data.Texts.word("equivalent", "{currency} equivalent"), "{currency}", currency.Code)
				writeESCPosLine(&out, sanitizeESCPos(label), fmt.Sprintf("%s %s", FormatInt(roundedUnits), currency.Symbol), columns)
			}
		}
	}
	if !data.Texts.Hidden(receiptSectionPayments) {
		writeESCPosCentered(&out, sanitizeESCPos(data.Texts.PaymentsTitleText()), columns, true)
	}
	for _, payment := range data.Payments {
		if data.Texts.Hidden(receiptSectionPayments) {
			break
		}
		label := payment.AccountName
		if label == "" {
			label = "Cash"
		}
		if payment.EntryType == "change" {
			label = "CHANGE RETURNED " + label
		} else {
			label = "CASH RECEIVED " + label
		}
		writeESCPosLine(&out, label, formatReceiptPayment(payment, data.RoundingMode), columns)
	}
	out.WriteString(separator + "\n")
	if !data.Texts.Hidden(receiptSectionPolicy) {
		writeESCPosCentered(&out, sanitizeESCPos(data.Texts.PolicyTitleText()), columns, true)
		policy := data.ReturnPolicy
		if policy == "" {
			policy = defaultReturnPolicy
		}
		writeESCPosText(&out, "")
		for _, line := range strings.Split(policy, "\n") {
			writeESCPosText(&out, line)
		}
		writeESCPosText(&out, "")
	}
	if data.ReferralCode != "" {
		out.WriteString(separator + "\n")
		writeESCPosCentered(&out, sanitizeESCPos(data.Texts.ReferralTitleText())+" "+data.ReferralCode, columns, true)
		writeESCPosText(&out, sanitizeESCPos(data.ReferralNote))
		writeESCPosText(&out, "")
	}
	if len(data.SocialPlatforms) > 0 && !data.Texts.Hidden(receiptSectionSocials) {
		writeESCPosCentered(&out, sanitizeESCPos(data.Texts.socialsTitle()), columns, true)
		socialLines := formatSocialFooterLines(data.SocialPlatforms, data.SocialHandles)
		for _, line := range socialLines {
			writeESCPosCentered(&out, line, columns, false)
		}
	}
	out.WriteString(separator + "\n")
	if !data.Texts.Hidden(receiptSectionThanks) {
		writeESCPosCentered(&out, sanitizeESCPos(data.Texts.ThanksText("")), columns, false)
	}
	writeESCPosCentered(&out, data.ReceiptNo, columns, false)
	out.WriteString("\n\n\n")
	// Keep the historical default for callers that do not provide receipt settings.
	if data.Cutoff || data.Font == "" {
		// GS V 0 selects a full cut. The previous parameter (3) is not a
		// standard ESC/POS cut mode and is ignored by many printers.
		out.Write([]byte{gs, cutMode, 0})
	}
	return out.Bytes()
}

func FallbackReceiptValue(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func writeESCPosCentered(out *bytes.Buffer, value string, columns int, bold bool) {
	value = sanitizeESCPos(value)
	if len([]rune(value)) > columns {
		value = string([]rune(value)[:columns])
	}
	padding := (columns - utf8.RuneCountInString(value)) / 2
	if bold {
		out.Write([]byte{esc, 'E', 1})
	}
	writeESCPosText(out, strings.Repeat(" ", padding)+value)
	if bold {
		out.Write([]byte{esc, 'E', 0})
	}
}

func writeESCPosLine(out *bytes.Buffer, left, right string, columns int) {
	writeESCPosLineMode(out, left, right, columns, false)
}

func writeESCPosBoldLine(out *bytes.Buffer, left, right string, columns int) {
	writeESCPosLineMode(out, left, right, columns, true)
}

func writeESCPosLineMode(out *bytes.Buffer, left, right string, columns int, bold bool) {
	left, right = sanitizeESCPos(left), sanitizeESCPos(right)
	leftWidth := columns - utf8.RuneCountInString(right) - 1
	if leftWidth < 1 {
		leftWidth = 1
	}
	leftRunes := []rune(left)
	if len(leftRunes) > leftWidth {
		left = string(leftRunes[:maxInt(1, leftWidth-1)]) + "~"
	}
	spaces := columns - utf8.RuneCountInString(left) - utf8.RuneCountInString(right)
	if spaces < 1 {
		spaces = 1
	}
	if bold {
		out.Write([]byte{esc, 'E', 1})
	}
	writeESCPosText(out, left+strings.Repeat(" ", spaces)+right)
	if bold {
		out.Write([]byte{esc, 'E', 0})
	}
}

func writeESCPosText(out *bytes.Buffer, value string) {
	out.WriteString(sanitizeESCPos(value))
	out.WriteByte('\n')
}

func formatSocialFooterLines(platforms []string, handles map[string]string) []string {
	lines := make([]string, 0, len(platforms))
	for _, platform := range platforms {
		handle := strings.TrimSpace(handles[platform])
		if handle == "" {
			continue
		}
		lines = append(lines, socialPlatformMarker(platform)+" "+handle)
	}
	return lines
}

func socialPlatformMarker(platform string) string {
	switch platform {
	case "facebook":
		return "[f]"
	case "instagram":
		return "[ig]"
	case "threads":
		return "[@]"
	case "youtube":
		return "[yt]"
	case "tiktok":
		return "[♪]"
	default:
		return "[@]"
	}
}

func sanitizeESCPos(value string) string {
	var out strings.Builder
	for _, r := range value {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			out.WriteRune(' ')
		case r >= 0x20 && r <= 0x7e:
			out.WriteRune(r)
		case r == utf8.RuneError || r > 0x7e:
			out.WriteRune('?')
		default:
			out.WriteRune('?')
		}
	}
	return out.String()
}

// receiptNow is the clock the receipt date comes from; previews pin it so the
// same sale always renders the same image.
var receiptNow = time.Now

func currentReceiptDate() string {
	return receiptNow().Format("02-01-2006 15:04")
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
