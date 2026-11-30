package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"math/rand"
	"strings"
	"testing"
	"time"

	db "kashi-pos/db/sqlc"
	"kashi-pos/internal/receipt"
)

const ownerCode = "K7M4QH"

// codeFor makes a valid referral code from n (a code is good once, so tests
// that sell many times need many).
func codeFor(n int) string {
	body := make([]byte, 5)
	for i := 4; i >= 0; i-- {
		body[i] = referralAlphabet[n%len(referralAlphabet)]
		n /= len(referralAlphabet)
	}
	check, _ := referralCheckChar(string(body))
	return string(body) + string(check)
}

func setFriendProgram(t *testing.T, shop dealShop, to string, friendPct, minSpend int64) {
	t.Helper()
	if err := applySyncedReferralProgram(context.Background(), shop.store.Queries, syncedReferralProgram{
		Enabled: true, RewardPercent: 15, MinFriendSpend: minSpend, RewardTo: to, FriendPercent: friendPct,
	}); err != nil {
		t.Fatal(err)
	}
}

func newShopClient(t *testing.T, shop dealShop, name, phone, code string) db.Client {
	t.Helper()
	ctx := context.Background()
	c, err := shop.store.CreateClient(ctx, db.CreateClientParams{Name: name, Phone: phone})
	if err != nil {
		t.Fatal(err)
	}
	if code != "" {
		if err := shop.store.SetClientReferralCode(ctx, db.SetClientReferralCodeParams{ReferralCode: code, ID: c.ID}); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

// sellWithCode quotes with the picks the screen sends (the code among them)
// and checks out with the code, as the till does.
func sellWithCode(t *testing.T, shop dealShop, buyer db.Client, code string, picked []string, codes ...string) (SalesInvoiceResult, InvoiceQuote, error) {
	t.Helper()
	var items []salesInvoiceItem
	at := map[string]int{}
	for _, c := range codes {
		if i, ok := at[c]; ok {
			items[i].Qty++
			continue
		}
		at[c] = len(items)
		items = append(items, salesInvoiceItem{Barcode: "bc-" + c, Qty: 1})
	}
	itemsJSON, _ := json.Marshal(items)
	screen := append([]string{}, picked...)
	if code != "" {
		screen = append(screen, referralPickPrefix+code)
	}
	raw, _ := json.Marshal(screen)
	quote, err := shop.app.QuoteInvoiceTotalPicked(string(itemsJSON), buyer.ID, string(raw))
	if err != nil {
		t.Fatal(err)
	}
	payments, _ := json.Marshal([]checkoutPayment{{AccountID: shop.cashbox.ID, AmountCents: quote.GrandTotalCents}})
	result, err := shop.app.salesInvoiceTx(SalesInvoiceParams{ItemsJSON: string(itemsJSON), PaymentsJSON: string(payments), ClientID: buyer.ID, ReferralCode: code, PickedDiscounts: picked})
	return result, quote, err
}

// The reported case: with the program rewarding both, a new customer who
// gives a friend's code takes 10% off this very sale.
func TestNewCustomerGetsReferralDiscount(t *testing.T) {
	shop := setUpDealShop(t)
	if !validReferralCode(ownerCode) {
		t.Fatal("test code invalid")
	}
	newShopClient(t, shop, "Rami", "70111111", ownerCode)
	setFriendProgram(t, shop, receipt.ReferralRewardBoth, 10, 0)

	nadia := newShopClient(t, shop, "Nadia", "70222222", "")
	sale, quote, err := sellWithCode(t, shop, nadia, ownerCode, nil, "JACKET")
	if err != nil {
		t.Fatal(err)
	}
	if quote.InvoiceDiscountName != "Referral 10%" || quote.InvoiceDiscountCents != 1000 {
		t.Fatalf("quote: %q %d", quote.InvoiceDiscountName, quote.InvoiceDiscountCents)
	}
	if sale.InvoiceDiscount.Cents != 1000 || sale.GrandTotal != quote.GrandTotalCents {
		t.Fatalf("checkout: %+v total %d, quote %d", sale.InvoiceDiscount, sale.GrandTotal, quote.GrandTotalCents)
	}
	inv, err := shop.store.GetInvoiceByID(context.Background(), sale.InvoiceID)
	if err != nil || inv.InvoiceDiscountName != "Referral 10%" || inv.ReferralCode != ownerCode {
		t.Fatalf("stored %+v %v", inv, err)
	}

	// Her second purchase isn't a first one: the code (and its discount) is refused.
	if _, q2, err := sellWithCode(t, shop, nadia, ownerCode, nil, "JACKET"); err == nil || q2.InvoiceDiscountCents != 0 {
		t.Fatalf("second purchase: discount %d, err %v", q2.InvoiceDiscountCents, err)
	}
	// Walk-in: no discount.
	walkIn, err := shop.store.GetClientByPhone(context.Background(), walkInClientPhone)
	if err == nil {
		if _, q, _ := sellWithCode(t, shop, walkIn, ownerCode, nil, "JACKET"); q.InvoiceDiscountCents != 0 {
			t.Fatalf("walk-in got %d off", q.InvoiceDiscountCents)
		}
	}
	// The owner using their own code: none.
	rami, _ := shop.store.GetClientByReferralCode(context.Background(), ownerCode)
	if _, q, _ := sellWithCode(t, shop, rami, ownerCode, nil, "JACKET"); q.InvoiceDiscountCents != 0 {
		t.Fatalf("own code got %d off", q.InvoiceDiscountCents)
	}

	// Owner only (as before): the new customer pays in full. (A code is good
	// once: a fresh owner's.)
	setFriendProgram(t, shop, receipt.ReferralRewardOwner, 10, 0)
	newShopClient(t, shop, "Hadi", "70999001", "7EDXTH")
	sami := newShopClient(t, shop, "Sami", "70333333", "")
	if sale, _, err := sellWithCode(t, shop, sami, "7EDXTH", nil, "JACKET"); err != nil || sale.InvoiceDiscount.Cents != 0 {
		t.Fatalf("owner only: %+v %v", sale.InvoiceDiscount, err)
	}

	// Under the program's minimum spend: none.
	setFriendProgram(t, shop, receipt.ReferralRewardFriend, 10, 20000)
	newShopClient(t, shop, "Hiba", "70999002", "HQ4XJD")
	lina := newShopClient(t, shop, "Lina", "70444444", "")
	if _, q, _ := sellWithCode(t, shop, lina, "HQ4XJD", nil, "JACKET"); q.InvoiceDiscountCents != 0 {
		t.Fatalf("under the minimum got %d off", q.InvoiceDiscountCents)
	}
}

// The picks alone never give the discount: checkout follows the sale's own
// code, so a sale can't take it without the code being recorded.
func TestReferralDiscountNeedsTheSaleCode(t *testing.T) {
	shop := setUpDealShop(t)
	newShopClient(t, shop, "Rami", "70111111", ownerCode)
	setFriendProgram(t, shop, receipt.ReferralRewardFriend, 10, 0)
	buyer := newShopClient(t, shop, "Nour", "70555555", "")
	items, _ := json.Marshal([]salesInvoiceItem{{Barcode: "bc-JACKET", Qty: 1}})
	payments, _ := json.Marshal([]checkoutPayment{{AccountID: shop.cashbox.ID, AmountCents: 10000}})
	sale, err := shop.app.salesInvoiceTx(SalesInvoiceParams{ItemsJSON: string(items), PaymentsJSON: string(payments), ClientID: buyer.ID,
		PickedDiscounts: []string{referralPickPrefix + ownerCode}})
	if err != nil {
		t.Fatal(err)
	}
	if sale.InvoiceDiscount.Cents != 0 || sale.GrandTotal != 10000 {
		t.Fatalf("picks alone gave %+v", sale.InvoiceDiscount)
	}
}

// It competes with the deals, the biggest winning; where deals add up, it
// adds up with them.
func TestReferralDiscountWithDeals(t *testing.T) {
	shop := setUpDealShop(t)
	newShopClient(t, shop, "Rami", "70111111", ownerCode)
	setFriendProgram(t, shop, receipt.ReferralRewardBoth, 10, 0)
	addDiscount(t, shop, syncedInvoiceDiscount{UID: "t150", Name: "20% above $150", MinTotal: 15000, Kind: invoiceDiscountPercent, Percent: 20})

	a := newShopClient(t, shop, "A", "70600001", "")
	if _, q, err := sellWithCode(t, shop, a, ownerCode, nil, "JACKET", "JACKET"); err != nil || q.InvoiceDiscountName != "20% above $150" {
		t.Fatalf("biggest: %q %v", q.InvoiceDiscountName, err)
	}
	setStack(t, shop, true)
	newShopClient(t, shop, "Owner B", "70600102", codeFor(1001))
	b := newShopClient(t, shop, "B", "70600002", "")
	_, q, err := sellWithCode(t, shop, b, codeFor(1001), nil, "JACKET", "JACKET")
	// 20000 -20% 16000 -10% 14400.
	if err != nil || q.InvoiceDiscountName != "20% above $150 + Referral 10%" || q.InvoiceDiscountCents != 5600 {
		t.Fatalf("added up: %q %d %v", q.InvoiceDiscountName, q.InvoiceDiscountCents, err)
	}
}

// Randomized: hundreds of new customers, with or without a code, in every
// program mode and with deals on or adding up: what the quote takes off is
// what checkout charges and stores, and the lines carry it to the cent.
func TestReferralDiscountRandomized(t *testing.T) {
	shop := setUpDealShop(t)
	newShopClient(t, shop, "Rami", "70111111", ownerCode)
	addDiscount(t, shop, syncedInvoiceDiscount{UID: "t100", Name: "15% above $100", MinTotal: 10000, Kind: invoiceDiscountPercent, Percent: 15})
	addDiscount(t, shop, syncedInvoiceDiscount{UID: "stu", Name: "Students 15%", Kind: invoiceDiscountPercent, Percent: 15, CashierPicks: true})
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	modes := []string{receipt.ReferralRewardOwner, receipt.ReferralRewardFriend, receipt.ReferralRewardBoth}
	codes := []string{"A", "B", "C", "JACKET", "SOCKS"}
	ctx := context.Background()
	for run := 0; run < 150; run++ {
		setFriendProgram(t, shop, modes[rng.Intn(3)], int64(1+rng.Intn(30)), int64(rng.Intn(3))*5000)
		setStack(t, shop, rng.Intn(2) == 0)
		buyer := newShopClient(t, shop, fmt.Sprintf("C%d", run), fmt.Sprintf("71%06d", run), "")
		var cart []string
		for n := 1 + rng.Intn(4); n > 0; n-- {
			cart = append(cart, codes[rng.Intn(len(codes))])
		}
		code := ""
		if rng.Intn(3) != 0 {
			code = codeFor(5000 + run)
			newShopClient(t, shop, fmt.Sprintf("O%d", run), fmt.Sprintf("72%06d", run), code)
		}
		var picked []string
		if rng.Intn(2) == 0 {
			picked = []string{"stu"}
		}
		sale, quote, err := sellWithCode(t, shop, buyer, code, picked, cart...)
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if sale.GrandTotal != quote.GrandTotalCents || sale.InvoiceDiscount.Cents != quote.InvoiceDiscountCents || sale.InvoiceDiscount.Name != quote.InvoiceDiscountName {
			t.Fatalf("run %d: quote %d %q, checkout %d %+v", run, quote.GrandTotalCents, quote.InvoiceDiscountName, sale.GrandTotal, sale.InvoiceDiscount)
		}
		lines, err := shop.store.ListInvoiceProducts(ctx, sale.InvoiceID)
		if err != nil {
			t.Fatal(err)
		}
		var shares int64
		for _, l := range lines {
			shares += l.InvoiceDiscount
		}
		if shares != sale.InvoiceDiscount.Cents {
			t.Fatalf("run %d: lines carry %d of %d", run, shares, sale.InvoiceDiscount.Cents)
		}
		inv, err := shop.store.GetInvoiceByID(ctx, sale.InvoiceID)
		if err != nil || inv.GrandTotal != sale.GrandTotal || inv.InvoiceDiscountName != sale.InvoiceDiscount.Name {
			t.Fatalf("run %d: stored %+v %v", run, inv, err)
		}
	}
}

// The reported case: a code is good once. After a friend used it, it is no
// longer printed on its owner's receipts, and the till refuses it.
func TestReferralCodeGoodOnce(t *testing.T) {
	shop := setUpDealShop(t)
	newShopClient(t, shop, "Rami", "70111111", ownerCode)
	setFriendProgram(t, shop, receipt.ReferralRewardBoth, 15, 0)
	texts := receipt.ReceiptTexts{}
	ctx := context.Background()
	owner, _ := shop.store.GetClientByReferralCode(ctx, ownerCode)
	program, err := referralProgram(ctx, shop.store.Queries)
	if err != nil {
		t.Fatal(err)
	}
	used, err := referralCodeUsed(ctx, shop.store.Queries, owner)
	if err != nil || used {
		t.Fatalf("fresh code used=%v %v", used, err)
	}
	if code, _ := referralReceiptNote(program, owner, texts, used); code != ownerCode {
		t.Fatal("an unused code isn't printed")
	}
	friend := newShopClient(t, shop, "Nadia", "70222222", "")
	if _, _, err := sellWithCode(t, shop, friend, ownerCode, nil, "JACKET"); err != nil {
		t.Fatal(err)
	}
	if used, _ = referralCodeUsed(ctx, shop.store.Queries, owner); !used {
		t.Fatal("the sale with the code doesn't count as its use")
	}
	if code, _ := referralReceiptNote(program, owner, texts, used); code != "" {
		t.Fatal("a used code is still printed")
	}
	other := newShopClient(t, shop, "Sami", "70333333", "")
	if _, _, err := checkReferralCode(ctx, shop.store.Queries, ownerCode, other.ID); err != errReferralCodeUsed {
		t.Fatalf("second use: %v", err)
	}
	// A reward central sends for the owner counts too (a sale elsewhere).
	newShopClient(t, shop, "Lina", "70444444", "PCTT9T")
	owner2, _ := shop.store.GetClientByReferralCode(ctx, "PCTT9T")
	if !validReferralCode("PCTT9T") {
		t.Skip("sample code invalid")
	}
	if err := shop.store.UpsertReferralReward(ctx, db.UpsertReferralRewardParams{Uid: "rw-1", OwnerClientUid: owner2.Uid.String, Percent: 15, Status: "available"}); err != nil {
		t.Fatal(err)
	}
	if used, _ := referralCodeUsed(ctx, shop.store.Queries, owner2); !used {
		t.Fatal("a reward from central doesn't count as a use")
	}
}

// The note says what the program does: both, the new customer only, or the
// owner only; in English and Arabic.
func TestReferralNoteFollowsTheProgram(t *testing.T) {
	cases := map[string][2]string{
		receipt.ReferralRewardBoth:   {"you both get 15% off the whole invoice", "بتاخدوا انتو التنين حسم 15%"},
		receipt.ReferralRewardFriend: {"they get 15% off their first invoice", "بياخد حسم 15% على أول فاتورة"},
		receipt.ReferralRewardOwner:  {"you get 15% off your next visit", "بتاخد انت حسم 15% على زيارتك الجاية"},
	}
	for to, want := range cases {
		texts := receipt.ReceiptTexts{ReferralRewardTo: to}
		en := texts.ReferralNoteText(15)
		if !strings.Contains(en, want[0]) {
			t.Fatalf("%s english: %q", to, en)
		}
		if ar := texts.ArabicWords("referral_note", en); !strings.Contains(ar, want[1]) {
			t.Fatalf("%s arabic: %q", to, ar)
		}
	}
}

func darkShareOf(img image.Image, top, bottom int) float64 {
	dark, b := 0, img.Bounds()
	for y := top; y < bottom; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r, _, _, _ := img.At(x, y).RGBA(); r < 0x8000 {
				dark++
			}
		}
	}
	return float64(dark) / float64(max(1, (bottom-top)*b.Dx()))
}

func lineMarks(marks []receipt.ReceiptMark, key string) []receipt.ReceiptMark {
	var out []receipt.ReceiptMark
	for _, m := range marks {
		if m.Kind == "line" && m.Part == key {
			out = append(out, m)
		}
	}
	return out
}

// The reported case: only the referral code itself prints on black, not
// the words before it or the note; any other line can be dark or not.
func TestDarkLines(t *testing.T) {
	render := func(elements map[string]receipt.ReceiptElement) (image.Image, []receipt.ReceiptMark) {
		data := receipt.ReceiptPreviewData(receipt.DesignBase(), receipt.ReceiptModeReferral)
		data.Texts = receipt.NormalizeReceiptTexts(receipt.ReceiptTexts{Elements: elements})
		data.ReferralNote = data.Texts.ReferralNoteText(receipt.SampleReferralPercent)
		_, img, marks := drawnTexts(t, data, "classic", "A")
		return img, marks
	}
	darkIn := func(img image.Image, x0, x1, top, bottom int) float64 {
		dark := 0
		for y := top; y < bottom; y++ {
			for x := x0; x < x1; x++ {
				if r, _, _, _ := img.At(x, y).RGBA(); r < 0x8000 {
					dark++
				}
			}
		}
		return float64(dark) / float64(max(1, (x1-x0)*(bottom-top)))
	}
	img, marks := render(nil)
	title, note := lineMarks(marks, "referral_title")[0], lineMarks(marks, "referral_note")[0]
	w := img.Bounds().Dx()
	// The code sits at the right end of the centred line: its part is black,
	// the left (YOUR CODE:) is not.
	if s := darkIn(img, w*58/100, w*70/100, title.Top, title.Bottom); s < 0.5 {
		t.Fatalf("the code isn't on black (%.0f%%)", s*100)
	}
	if s := darkIn(img, 0, w*20/100, title.Top, title.Bottom); s > 0.3 {
		t.Fatalf("the line's start is black (%.0f%%)", s*100)
	}
	if s := darkShareOf(img, note.Top, note.Bottom); s > 0.3 {
		t.Fatalf("the note is %.0f%% black", s*100)
	}
	thanks := lineMarks(marks, "thanks")[0]
	if s := darkShareOf(img, thanks.Top, thanks.Bottom); s > 0.3 {
		t.Fatal("the thank-you line is dark by default")
	}
	// The code's box switched off.
	off := false
	img, marks = render(map[string]receipt.ReceiptElement{"referral_title": {Dark: &off}})
	title = lineMarks(marks, "referral_title")[0]
	if s := darkShareOf(img, title.Top, title.Bottom); s > 0.3 {
		t.Fatalf("the code is still on black (%.0f%%)", s*100)
	}
	// Any line: the note and the thank-you line on black, as one band each.
	on := true
	img, marks = render(map[string]receipt.ReceiptElement{"thanks": {Dark: &on}, "referral_note": {Dark: &on}})
	for _, key := range []string{"thanks", "referral_note"} {
		m := lineMarks(marks, key)[0]
		if s := darkShareOf(img, m.Top, m.Bottom); s < 0.5 {
			t.Fatalf("%s didn't go dark", key)
		}
	}
}

// The reported case: a customer added at checkout got no code on their
// receipt (central makes codes and the till only learned them on the next
// sync), but a reprint showed it. Now the till makes it at the sale, offline
// (central here is unreachable), prints it, and sends it up with the client.
func TestNewCustomerCodeOnFirstReceipt(t *testing.T) {
	shop := setUpDealShop(t)
	setFriendProgram(t, shop, receipt.ReferralRewardBoth, 15, 0)
	ctx := context.Background()
	maya := newShopClient(t, shop, "Maya", "70777001", "")
	if _, _, err := sellWithCode(t, shop, maya, "", nil, "JACKET"); err != nil {
		t.Fatal(err)
	}
	after, _ := shop.store.GetClientByID(ctx, maya.ID)
	if !validReferralCode(after.ReferralCode) {
		t.Fatalf("no valid code after the first sale: %q", after.ReferralCode)
	}
	if code, note := shop.app.receiptReferral(maya.ID, receipt.ReceiptTexts{}); code != after.ReferralCode || note == "" {
		t.Fatalf("the first receipt: code %q note %q", code, note)
	}
	var payload string
	if err := shop.app.conn.QueryRow(`SELECT payload_json FROM sync_outbox WHERE client_ref = ?`, fmt.Sprintf("client-%d", maya.ID)).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var p branchClientPayload
	_ = json.Unmarshal([]byte(payload), &p)
	if p.ReferralCode != after.ReferralCode {
		t.Fatalf("the code isn't sent up: %q", payload)
	}
	// A second sale keeps the code.
	if _, _, err := sellWithCode(t, shop, after, "", nil, "SOCKS"); err != nil {
		t.Fatal(err)
	}
	if again, _ := shop.store.GetClientByID(ctx, maya.ID); again.ReferralCode != after.ReferralCode {
		t.Fatalf("the code changed: %q to %q", after.ReferralCode, again.ReferralCode)
	}
	// Central's answer wins (a clash with another till's code).
	shop.app.adoptPushedReferralCode(ctx, db.SyncOutbox{PayloadJson: payload}, "7EDXTH")
	if got, _ := shop.store.GetClientByID(ctx, maya.ID); got.ReferralCode != "7EDXTH" {
		t.Fatalf("central's code not taken: %q", got.ReferralCode)
	}
	// Codes made here never repeat one a client has.
	seen := map[string]bool{}
	for range 300 {
		code, err := newLocalReferralCode(ctx, shop.store.Queries)
		if err != nil || !validReferralCode(code) || code == "7EDXTH" || seen[code] {
			t.Fatalf("code %q %v", code, err)
		}
		seen[code] = true
	}
}
