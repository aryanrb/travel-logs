package services

import (
	"strconv"
	"strings"
)

// zeroDecimal are currencies with no minor unit (amounts are stored as whole units).
// Keep in step with what Intl reports in web/src/lib/money.ts currencyDecimals.
var zeroDecimal = map[string]bool{
	"JPY": true, "KRW": true, "VND": true, "CLP": true, "ISK": true, "UGX": true, "XAF": true, "XOF": true, "PYG": true, "RWF": true,
}

// formatMinor writes minor units the way the web app's formatMoney does: "NPR 2,400.00", "JPY 1,500".
func formatMinor(amount int64, currency string) string {
	neg := amount < 0
	if neg {
		amount = -amount
	}
	whole, frac := amount, int64(-1)
	if !zeroDecimal[currency] {
		whole, frac = amount/100, amount%100
	}
	digits := strconv.FormatInt(whole, 10)
	var b strings.Builder
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	s := b.String()
	if frac >= 0 {
		s += "." + strconv.FormatInt(frac/10, 10) + strconv.FormatInt(frac%10, 10)
	}
	if neg {
		s = "-" + s
	}
	return currency + "\u00a0" + s
}
