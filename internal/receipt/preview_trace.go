package receipt

// For tests outside this package that need to see what a receipt draws.

// DesignBase is the sample receipt the design tests start from.
func DesignBase() PrintReceiptData {
	return sampleSocials(PrintReceiptData{ReceiptWidth: 80, TitleSize: 21, BodySize: 11, BodyFont: "Printer Font A", Font: "Belleza", StoreName: "Bazaar"})
}

// RenderPreviewTraced renders data like the preview does and also returns
// every piece of text it drew, in order. It swaps a package hook while it
// runs, so it is for tests only and must not run in parallel with itself.
func RenderPreviewTraced(data PrintReceiptData, theme, layout string) ([]string, []byte, []ReceiptMark, error) {
	var texts []string
	saved := receiptTextDrawn
	receiptTextDrawn = func(v string, _ int) { texts = append(texts, v) }
	defer func() { receiptTextDrawn = saved }()
	png, marks, err := renderReceiptPreviewMarked(data, theme, layout)
	return texts, png, marks, err
}
