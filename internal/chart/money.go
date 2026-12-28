package chart

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// Currency is the clinic's currency. Amounts are whole minor units: paise for
// INR, centavos for PHP. Every fee carries its currency, so amounts in two
// currencies are never added together.
type Currency string

const (
	INR Currency = "INR"
	PHP Currency = "PHP"
)

// ParseCurrency accepts INR or PHP.
func ParseCurrency(raw string) (Currency, error) {
	switch c := Currency(strings.ToUpper(strings.TrimSpace(raw))); c {
	case INR, PHP:
		return c, nil
	}
	return "", fmt.Errorf("%q is not a currency this tool handles: use INR or PHP", raw)
}

// maxMinor caps a single fee at 10 crore rupees / 100 million pesos, far
// beyond any dental fee, so a sum of thousands of them cannot overflow int64.
const maxMinor = 10_000_000_000

// ParseMinor reads an amount typed in rupees or pesos ("1,500", "1500.50")
// into exact minor units. It refuses negatives, more than two decimals and
// anything that is not a number; it never goes through a binary float.
func ParseMinor(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "₹"), "₱")
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return 0, fmt.Errorf("an amount is needed")
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	for _, r := range whole + frac {
		if !unicode.IsDigit(r) || r > 127 {
			return 0, fmt.Errorf("%q is not an amount: type digits, with at most two decimals and no minus sign", raw)
		}
	}
	if hasDot && (len(frac) == 0 || len(frac) > 2) {
		return 0, fmt.Errorf("%q has %d decimals: an amount has at most two (paise or centavos)", raw, len(frac))
	}
	for len(frac) < 2 {
		frac += "0"
	}
	if len(whole) > 12 {
		return 0, fmt.Errorf("%q is too large to be a fee", raw)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	minor := w*100 + f
	if minor > maxMinor {
		return 0, fmt.Errorf("%q is too large to be a fee", raw)
	}
	return minor, nil
}

// FormatMinor writes minor units with the currency's own digit grouping:
// Indian lakh/crore grouping for INR (₹1,50,000.00), thousands for PHP
// (₱150,000.00).
func FormatMinor(c Currency, minor int64) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	digits := strconv.FormatInt(minor/100, 10)
	var groups []string
	if c == INR && len(digits) > 3 {
		groups = append(groups, digits[len(digits)-3:])
		digits = digits[:len(digits)-3]
		for len(digits) > 2 {
			groups = append([]string{digits[len(digits)-2:]}, groups...)
			digits = digits[:len(digits)-2]
		}
		groups = append([]string{digits}, groups...)
	} else {
		for len(digits) > 3 {
			groups = append([]string{digits[len(digits)-3:]}, groups...)
			digits = digits[:len(digits)-3]
		}
		groups = append([]string{digits}, groups...)
	}
	symbol := "₹"
	if c == PHP {
		symbol = "₱"
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, symbol, strings.Join(groups, ","), minor%100)
}

// Totals are sums kept apart by currency.
type Totals map[Currency]int64

// Add adds an amount in its own currency.
func (t Totals) Add(c Currency, minor int64) { t[c] += minor }

// Text lists each currency's sum, INR first.
func (t Totals) Text() string {
	var parts []string
	for _, c := range []Currency{INR, PHP} {
		if v, ok := t[c]; ok {
			parts = append(parts, FormatMinor(c, v))
		}
	}
	if len(parts) == 0 {
		return "nothing"
	}
	return strings.Join(parts, " + ")
}
