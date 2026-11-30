package receipt

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"kashi-pos/internal/money"
	"time"
)

// Receipt previews: the real renderer run over a fixed sample sale. The till's
// settings page shows them live (with the branch's own name and phone), and
// the generator in receipt_preview_test.go writes the same images for central's
// settings pages, which cannot run this renderer themselves.

// sampleReceiptItems is a mixed basket: long names that wrap, discounts, a
// multi-quantity line, and size and colour for the themes that show them.
func sampleReceiptItems() []InvoiceItem {
	return []InvoiceItem{
		{Name: "Blue Linen Shirt", Code: "SH-1042", Color: "Navy", Size: "M", Price: 20, Discount: 10, Qty: 2},
		{Name: "Black Slim Fit Stretch Jeans", Code: "JN-220", Color: "Black", Size: "32", Price: 45, Qty: 1},
		{Name: "Cotton Socks", Code: "SK-007", Color: "White", Size: "L", Price: 2, Qty: 5},
		{Name: "Leather Belt Brown", Code: "BL-310", Price: 18, Discount: 20, Qty: 1},
		{Name: "Summer Floral Dress Long Sleeve", Code: "DR-908", Color: "Rose", Size: "S", Price: 60, Qty: 1},
		{Name: "Canvas Tote Bag", Code: "BG-115", Price: 12, Discount: 10, Qty: 3},
		{Name: "Wool Scarf", Code: "SC-042", Color: "Grey", Price: 25, Qty: 1},
		{Name: "Sport Cap", Code: "CP-001", Price: 9, Qty: 2},
	}
}

// sampleReceiptData is a finished sale for the given shop, ready to render.
// base carries the branch's real printing settings (fonts, sizes, width,
// return policy, socials); only the sale itself is invented.
func SampleReceiptData(base PrintReceiptData) PrintReceiptData {
	data := base
	data.Items = sampleReceiptItems()
	if data.StoreName == "" {
		data.StoreName = "Your Store"
	}
	if data.Branch == "" {
		data.Branch = "Main Branch"
	}
	if data.BranchPhone == "" && data.Phone == "" {
		data.BranchPhone = "03 123 456"
	}
	data.Salesperson = "Rana"
	data.Customer = ""
	data.ReceiptNo = "PV-10452"
	data.Cutoff = true
	var sub, disc float64
	for _, item := range data.Items {
		gross, discount, _ := ItemAmounts(item)
		sub += gross
		disc += discount
	}
	total := int64((sub-disc)*100 + 0.5)
	data.GrandTotalCents = total
	data.RoundingCurrency = ReceiptCurrency{
		Code: "LBP", Symbol: "L.L.",
		UnitsPerUsdMicros: 90000 * money.UnitsPerUsdMicroScale, CashRoundingUnit: 10000,
	}
	data.RoundingMode = money.RoundingHalfUp
	data.Payments = []ReceiptPayment{
		{AccountName: "Cash", CurrencyCode: "USD", AmountCents: total + 500, EntryType: "payment"},
		{AccountName: "Cash", CurrencyCode: "USD", AmountCents: -500, EntryType: "change"},
	}
	return data
}

// Receipt Designer modes: the same shop's receipt in each case central can
// preview (receiptPreviewData).
const (
	ReceiptModeSale     = "sale"
	ReceiptModeReferral = "referral"
	receiptModeClient   = "client"
	receiptModeExchange = "exchange"
	receiptModeReturn   = "return"
	// receiptModeItemDeal is a sale with a deal on its items (buy 2 get 1),
	// for the designer only: the shipped pictures keep the five above.
	receiptModeItemDeal = "item_deal"
)

var receiptPreviewModes = []string{ReceiptModeSale, ReceiptModeReferral, receiptModeClient, receiptModeExchange, receiptModeReturn}

// The referral sample's reward and code.
const (
	SampleReferralPercent = 15
	sampleReferralCode    = "K7M4QH"
)

// receiptPreviewData is the sample receipt in one mode: a plain sale, a sale
// to a client (with their referral code when referrals are on), an exchange
// or a return. Unknown modes are the plain sale.
func ReceiptPreviewData(base PrintReceiptData, mode string) PrintReceiptData {
	data := SampleReceiptData(base)
	switch mode {
	case ReceiptModeReferral:
		data.Customer = "Maya Haddad"
		data.ReferralCode = sampleReferralCode
		data.ReferralNote = data.Texts.ReferralNoteText(SampleReferralPercent)
	case receiptModeClient:
		data.Customer = "Maya Haddad"
	case receiptModeItemDeal:
		// Buy 2 get 1 on the shirts: the third comes free.
		data.Customer = "Maya Haddad"
		data.Items = []InvoiceItem{
			{Name: "Blue Linen Shirt", Code: "SH-1042", Color: "Navy", Size: "M", Price: 20, Qty: 2, Deal: "Buy 2 get 1"},
			{Name: "Blue Linen Shirt" + freeTag, Code: "SH-1042", Color: "Navy", Size: "M", Price: 20, Qty: 1, Deal: "Buy 2 get 1", Free: true, Discount: 100, DealDiscount: 20},
			{Name: "Black Slim Fit Stretch Jeans", Code: "JN-220", Color: "Black", Size: "32", Price: 45, Qty: 1},
		}
		data.GrandTotalCents = 4000 + 4500
		data.Payments = []ReceiptPayment{
			{AccountName: "Cash", CurrencyCode: "USD", AmountCents: data.GrandTotalCents + 500, EntryType: "payment"},
			{AccountName: "Cash", CurrencyCode: "USD", AmountCents: -500, EntryType: "change"},
		}
	case receiptModeExchange:
		// The shirt goes back, the jeans come home instead.
		data.Customer = "Maya Haddad"
		data.ReceiptNo = "EX/CT/2026/00031"
		data.Items = []InvoiceItem{
			{Name: "Blue Linen Shirt", Code: "SH-1042", Color: "Navy", Size: "M", Price: 20, Discount: 10, Qty: -1},
			{Name: "Black Slim Fit Stretch Jeans", Code: "JN-220", Color: "Black", Size: "32", Price: 45, Qty: 1},
		}
		data.GrandTotalCents = 4500 - 1800
		data.Payments = []ReceiptPayment{{AccountName: "Cash", CurrencyCode: "USD", AmountCents: data.GrandTotalCents, EntryType: "payment"}}
	case receiptModeReturn:
		data.Customer = "Maya Haddad"
		data.ReceiptNo = "RS/CT/2026/00068"
		data.Items = []InvoiceItem{
			{Name: "Canvas Tote Bag", Code: "BG-115", Price: 12, Discount: 10, Qty: -3},
			{Name: "Sport Cap", Code: "CP-001", Price: 9, Qty: -2},
		}
		data.GrandTotalCents = -(3240 + 1800)
		data.Payments = []ReceiptPayment{{AccountName: "Cash", CurrencyCode: "USD", AmountCents: data.GrandTotalCents, EntryType: "change"}}
	}
	return data
}

// sampleSocials are the socials central's previews show when the shop's own
// aren't known, so the "Follow us" row is always there to see and reword.
func sampleSocials(base PrintReceiptData) PrintReceiptData {
	if len(socialFooterItems(base.SocialPlatforms, base.SocialHandles)) == 0 {
		base.SocialPlatforms = []string{"instagram", "facebook", "tiktok"}
		base.SocialHandles = map[string]string{"instagram": "@yourstore", "facebook": "yourstore", "tiktok": "@yourstore"}
	}
	return base
}

// renderReceiptPreview renders data in the named look as the printer will
// print it: pure black and white, using the same threshold as the raster
// encoder, so thin fonts that would break up on paper break up here too.
func RenderReceiptPreview(data PrintReceiptData, themeID, layoutID string) ([]byte, error) {
	png, _, err := renderReceiptPreviewMarked(data, themeID, layoutID)
	return png, err
}

// renderReceiptPreviewMarked is renderReceiptPreview with where each editable
// part is on the image (receipt_marks.go).
func renderReceiptPreviewMarked(data PrintReceiptData, themeID, layoutID string) ([]byte, []ReceiptMark, error) {
	data.Theme, data.Layout = themeID, layoutID
	previousNow := receiptNow
	receiptNow = func() time.Time { return time.Date(2026, 10, 19, 14, 30, 0, 0, time.UTC) }
	defer func() { receiptNow = previousNow }()

	img, marks, err := renderReceiptRasterMarked(data)
	if err != nil {
		return nil, nil, err
	}
	out, err := encodeBilevelPNGLevel(img, png.BestCompression)
	return out, marks, err
}

func encodeBilevelPNG(img *image.RGBA) ([]byte, error) {
	return encodeBilevelPNGLevel(img, png.BestCompression)
}

// encodeBilevelPNGLevel is encodeBilevelPNG at a compression level: the
// designer's live preview takes the fast one, the pictures that ship the best.
func encodeBilevelPNGLevel(img *image.RGBA, level png.CompressionLevel) ([]byte, error) {
	bounds := img.Bounds()
	out := image.NewPaletted(bounds, color.Palette{color.White, color.Black})
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			pixel := img.RGBAAt(x, y)
			if pixel.A > 32 && (int(pixel.R)+int(pixel.G)+int(pixel.B))/3 < 176 {
				out.SetColorIndex(x, y, 1)
			}
		}
	}
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: level}
	if err := encoder.Encode(&buf, out); err != nil {
		return nil, fmt.Errorf("encode receipt preview: %w", err)
	}
	return buf.Bytes(), nil
}
