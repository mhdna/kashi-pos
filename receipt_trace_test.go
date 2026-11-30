package main

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"kashi-pos/internal/receipt"
)

// drawnTexts renders data and returns every piece of text it drew, the image
// and its marks.
func drawnTexts(t *testing.T, data receipt.PrintReceiptData, theme, layout string) ([]string, image.Image, []receipt.ReceiptMark) {
	t.Helper()
	texts, raw, marks, err := receipt.RenderPreviewTraced(data, theme, layout)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return texts, img, marks
}
