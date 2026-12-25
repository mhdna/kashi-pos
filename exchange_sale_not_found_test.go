package main

import "testing"

// The exchange screen reads these words to try last year's sale of a typed
// number (isSaleNotFound in frontend/src/lib/exchange.ts): change both together.
func TestExchangeSaleNotFoundWords(t *testing.T) {
	app, _, _, _ := setupQuoteTestApp(t, 0, "half_up", "USD")
	_, err := app.GetExchangeInvoice("SA/CT/2027/03512")
	if err == nil || err.Error() != "sales invoice not found" {
		t.Fatalf("got %v, want \"sales invoice not found\"", err)
	}
}
