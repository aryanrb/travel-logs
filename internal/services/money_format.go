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

// lakhGrouped are currencies written with South Asian digit grouping (1,00,000 for a lakh, 1,00,00,000
// for a crore). Keep in step with LAKH_CURRENCIES in web/src/lib/money.ts.
var lakhGrouped = map[string]bool{"NPR": true, "INR": true, "PKR": true, "BDT": true}

// groupDigits puts commas into a run of digits: every three, or for lakh grouping the last three and
// then every two.
func groupDigits(digits string, lakh bool) string {
	var b strings.Builder
	for i, r := range digits {
		left := len(digits) - i // digits from here to the end
		if i > 0 && (left == 3 || (left > 3 && ((!lakh && left%3 == 0) || (lakh && (left-3)%2 == 0)))) {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// formatMinor writes minor units the way the web app's formatMoney does: "NPR 2,40,000.00", "EUR 2,400.00", "JPY 1,500".
func formatMinor(amount int64, currency string) string {
	neg := amount < 0
	if neg {
		amount = -amount
	}
	whole, frac := amount, int64(-1)
	if !zeroDecimal[currency] {
		whole, frac = amount/100, amount%100
	}
	s := groupDigits(strconv.FormatInt(whole, 10), lakhGrouped[currency])
	if frac >= 0 {
		s += "." + strconv.FormatInt(frac/10, 10) + strconv.FormatInt(frac%10, 10)
	}
	if neg {
		s = "-" + s
	}
	return currency + "\u00a0" + s
}
