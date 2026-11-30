package receipt

import "kashi-pos/internal/money"

// testLBPReceiptCurrency is shared by receipt-printing tests that need a
// resolved LBP currency without a live database: 90000 LBP per USD, cash
// rounded to 10000 L.L.
var testLBPReceiptCurrency = ReceiptCurrency{
	Code: "LBP", Symbol: "L.L.",
	UnitsPerUsdMicros: int64(90000) * money.UnitsPerUsdMicroScale, CashRoundingUnit: 10000,
}
