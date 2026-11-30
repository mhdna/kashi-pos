package receipt

import (
	"strings"
	"testing"
)

// The reported case: a unit a deal gave free showed only $0.00. Every look
// now prints FREE for it and what it cost, with the deal that made it free.
func TestFreeItemShowsItsPrice(t *testing.T) {
	data := ReceiptPreviewData(DesignBase(), receiptModeItemDeal)
	var free InvoiceItem
	for _, it := range data.Items {
		if it.Free {
			free = it
		}
	}
	if !free.Free {
		t.Fatal("the sample has no free unit")
	}
	want := priceNoteText(free)
	if want != "Was $20.00, now free (100% off, Buy 2 get 1)" {
		t.Fatalf("note %q", want)
	}
	for _, theme := range receiptThemes() {
		for _, layout := range theme.Layouts {
			drawn, _, _ := DrawnTexts(t, data, theme.ID, layout.ID)
			all := strings.ToUpper(strings.Join(drawn, " "))
			if !strings.Contains(all, "FREE") || !strings.Contains(all, "WAS $20.00") || !strings.Contains(all, "100% OFF") || !strings.Contains(all, "BUY 2 GET 1") {
				t.Fatalf("%s/%s lacks the free note:\n%s", theme.ID, layout.ID, all)
			}
			for _, d := range drawn {
				if d == "$0.00" || d == "0.00" {
					t.Fatalf("%s/%s still prints %q", theme.ID, layout.ID, d)
				}
			}
		}
	}
	text := string(BuildESCPosReceipt(data))
	if !strings.Contains(text, want) || strings.Contains(text, "$0.00") {
		t.Fatalf("text receipt:\n%s", text)
	}
	// A paid line has no note and keeps its amount.
	paid := InvoiceItem{Name: "Shirt", Price: 20, Qty: 1}
	if priceNoteText(paid) != "" || netText(paid, 20) != "$20.00" {
		t.Fatal("a paid line changed")
	}
	// A discounted line shows before and after.
	if got := priceNoteText(InvoiceItem{Name: "Jeans", Price: 50, Qty: 1, Discount: 10}); got != "Was $50.00, now $45.00" {
		t.Fatalf("discounted: %q", got)
	}
	if got := priceNoteText(InvoiceItem{Free: true, Price: 5, Qty: 2, Discount: 100}); got != "Was $10.00, now free (100% off)" {
		t.Fatalf("no deal name: %q", got)
	}
}

// The salesperson line reads "Salesman" on both receipts.
func TestReceiptSaysSalesman(t *testing.T) {
	data := ReceiptPreviewData(DesignBase(), ReceiptModeSale)
	drawn, _, _ := DrawnTexts(t, data, "classic", "A")
	all := strings.Join(drawn, "\n")
	if !strings.Contains(all, "Salesman: ") || strings.Contains(all, "Salesperson") {
		t.Fatalf("picture receipt: %q", drawn)
	}
	text := string(BuildESCPosReceipt(data))
	if !strings.Contains(text, "Salesman:") || strings.Contains(text, "Sold by") {
		t.Fatalf("text receipt:\n%s", text)
	}
}

// The item's code isn't printed under its name, on any look but the one that
// is about codes, nor on the text receipt.
func TestNoItemCodeUnderName(t *testing.T) {
	data := ReceiptPreviewData(DesignBase(), ReceiptModeSale)
	for _, theme := range receiptThemes() {
		for _, layout := range theme.Layouts {
			drawn, _, _ := DrawnTexts(t, data, theme.ID, layout.ID)
			all := strings.Join(drawn, "\n")
			hasCode := strings.Contains(all, "SH-1042")
			if theme.ID == "supermarket" && layout.ID == "C" {
				if !hasCode {
					t.Fatalf("the With codes layout lost its codes")
				}
				continue
			}
			if hasCode {
				t.Fatalf("%s/%s still prints the code", theme.ID, layout.ID)
			}
		}
	}
	if text := string(BuildESCPosReceipt(data)); strings.Contains(text, "SH-1042") {
		t.Fatalf("text receipt prints the code:\n%s", text)
	}
}
