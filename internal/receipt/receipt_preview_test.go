package receipt

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// TestGenerateReceiptPreviews writes one PNG per theme and layout, plus a
// catalog.json describing them, into $KASHI_RECEIPT_PREVIEW_OUT. central's
// settings pages show these images (it cannot run this renderer), so rerun
// it with `make receipt-previews` whenever a theme or layout changes.
func TestGenerateReceiptPreviews(t *testing.T) {
	out := os.Getenv("KASHI_RECEIPT_PREVIEW_OUT")
	if out == "" {
		t.Skip("KASHI_RECEIPT_PREVIEW_OUT not set")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	base := sampleSocials(PrintReceiptData{ReceiptWidth: 80, TitleSize: 21, BodySize: 11, BodyFont: "Printer Font A", Font: "Belleza"})
	type previewMode struct {
		Mode string `json:"mode"`
		File string `json:"file"`
		// Version changes with the picture, so central asks for a new one
		// instead of a copy the browser kept under the same name.
		Version string        `json:"version"`
		Width   int           `json:"width"`
		Height  int           `json:"height"`
		Parts   []ReceiptMark `json:"parts"`
	}
	type previewLayout struct {
		receiptLayoutInfo
		Preview string        `json:"preview"`
		Modes   []previewMode `json:"modes"`
	}
	type previewTheme struct {
		receiptThemeInfo
		Layouts []previewLayout `json:"layouts"`
	}
	var catalog []previewTheme
	for _, theme := range ReceiptThemeCatalog() {
		entry := previewTheme{receiptThemeInfo: theme}
		for _, layout := range theme.Layouts {
			item := previewLayout{receiptLayoutInfo: layout}
			for _, mode := range receiptPreviewModes {
				data, marks, err := renderReceiptPreviewMarked(ReceiptPreviewData(base, mode), theme.ID, layout.ID)
				if err != nil {
					t.Fatalf("%s/%s/%s: %v", theme.ID, layout.ID, mode, err)
				}
				name := fmt.Sprintf("%s-%s.png", theme.ID, layout.ID)
				if mode != ReceiptModeSale {
					name = fmt.Sprintf("%s-%s-%s.png", theme.ID, layout.ID, mode)
				}
				if err := os.WriteFile(filepath.Join(out, name), data, 0o644); err != nil {
					t.Fatal(err)
				}
				w, h := pngSize(t, data)
				sum := sha256.Sum256(data)
				item.Modes = append(item.Modes, previewMode{Mode: mode, File: name, Version: hex.EncodeToString(sum[:])[:10], Width: w, Height: h, Parts: marks})
				if mode == ReceiptModeSale {
					item.Preview = name
				}
			}
			entry.Layouts = append(entry.Layouts, item)
		}
		catalog = append(catalog, entry)
	}
	defaults := ReceiptTexts{}
	raw, err := json.MarshalIndent(map[string]any{
		"default_theme": DefaultReceiptTheme, "default_layout": DefaultReceiptLayout, "themes": catalog,
		// The wording a till prints when central sets none, and the limits it
		// keeps to (receipt_texts.go), so the designer shows and checks the same.
		"texts": map[string]any{
			"defaults": map[string]string{
				"payments_title": defaults.PaymentsTitleText(), "policy_title": defaults.PolicyTitleText(),
				"referral_title": defaults.ReferralTitleText(), "referral_note": defaultReferralNote,
				"socials_title": defaults.socialsTitle(), "thanks": defaults.ThanksText(""),
			},
			"sections":         ReceiptSections,
			"max_length":       ReceiptTextMaxLen,
			"referral_percent": SampleReferralPercent,
			"referral_code":    sampleReferralCode,
		},
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "catalog.json"), append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func pngSize(t *testing.T, data []byte) (int, int) {
	t.Helper()
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Width, cfg.Height
}

func TestResolveReceiptThemeFallsBack(t *testing.T) {
	cases := []struct{ theme, layout, wantTheme, wantLayout string }{
		{"", "", "classic", "A"},
		{"nonsense", "Z", "classic", "A"},
		{"classic", "C", "classic", "C"},
		{"BOUTIQUE", "b", "boutique", "B"},
		{"boutique", "C", "boutique", "A"}, // boutique has no layout C
		{"supermarket", "", "supermarket", "A"},
	}
	for _, tc := range cases {
		gotTheme, gotLayout := NormalizeReceiptLook(tc.theme, tc.layout)
		if gotTheme != tc.wantTheme || gotLayout != tc.wantLayout {
			t.Errorf("normalizeReceiptLook(%q, %q) = %q/%q, want %q/%q", tc.theme, tc.layout, gotTheme, gotLayout, tc.wantTheme, tc.wantLayout)
		}
	}
}

// Every theme and layout must render a sale at both paper widths without
// error, and produce a receipt of sane height.
func TestEveryReceiptLookRenders(t *testing.T) {
	for _, width := range []int64{80, 58} {
		base := PrintReceiptData{ReceiptWidth: width, TitleSize: 21, BodySize: 11, BodyFont: "Printer Font A", Font: "Belleza"}
		for _, theme := range ReceiptThemeCatalog() {
			for _, layout := range theme.Layouts {
				data, err := RenderReceiptPreview(SampleReceiptData(base), theme.ID, layout.ID)
				if err != nil {
					t.Fatalf("%dmm %s/%s: %v", width, theme.ID, layout.ID, err)
				}
				img, err := png.Decode(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				if img.Bounds().Dy() < 600 || img.Bounds().Dy() > rasterMaxHeight {
					t.Errorf("%dmm %s/%s: implausible height %d", width, theme.ID, layout.ID, img.Bounds().Dy())
				}
			}
		}
	}
}
