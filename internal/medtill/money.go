// Package medtill is the arithmetic and the register behind the senior citizen
// and PWD medicine discount till. It has no I/O: every function here is pure,
// takes its clock as an argument and is tested on fixtures.
//
// Money is always whole centavos in an int64. A binary float never touches an
// amount.
package medtill

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Centavos is an amount of Philippine pesos in whole centavos (1 peso = 100).
type Centavos int64

// MaxAmount caps any single typed amount at 10 million pesos. A medicine price
// above it is a typing slip, and the cap keeps every product of quantity and
// price far inside int64.
const MaxAmount Centavos = 10_000_000_00

var (
	plainNumber  = regexp.MustCompile(`^\d+(\.\d{1,2})?$`)
	intlGrouped  = regexp.MustCompile(`^\d{1,3}(,\d{3})+(\.\d{1,2})?$`)
	indianGroups = regexp.MustCompile(`^\d{1,2}(,\d{2})*,\d{3}(\.\d{1,2})?$`)
)

// ParsePesos reads an amount typed by a person: "1120", "1,120.00", "₱1,120.5".
// A comma is accepted only as a well-formed thousands separator (100,000 or the
// Indian 1,00,000). Anything else — "1,12", "80,50", "1,00,00" — is refused with
// the text that was typed, never guessed at. More than two decimals is refused:
// the tool does not round what a person typed.
func ParsePesos(raw string) (Centavos, error) {
	s := strings.TrimSpace(raw)
	for _, prefix := range []string{"₱", "PHP", "Php", "php"} {
		s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
	}
	if s == "" {
		return 0, errors.New("no amount was typed")
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q is negative: type the price as a positive amount", raw)
	}
	if !plainNumber.MatchString(s) && !intlGrouped.MatchString(s) && !indianGroups.MatchString(s) {
		if strings.Contains(s, ",") {
			return 0, fmt.Errorf("%q has a comma that is not a thousands separator: type 1,120.00 or 1120.00 (use a point for centavos)", raw)
		}
		if i := strings.Index(s, "."); i >= 0 && len(s)-i-1 > 2 {
			return 0, fmt.Errorf("%q has more than two decimals: amounts are in pesos and centavos", raw)
		}
		return 0, fmt.Errorf("%q is not an amount in pesos", raw)
	}
	s = strings.ReplaceAll(s, ",", "")
	whole, frac, _ := strings.Cut(s, ".")
	for len(frac) < 2 {
		frac += "0"
	}
	if len(whole) > 12 {
		return 0, fmt.Errorf("%q is too large to be a medicine price", raw)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount in pesos", raw)
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	c := Centavos(w*100 + f)
	if c > MaxAmount {
		return 0, fmt.Errorf("%q is more than %s: check the price", raw, MaxAmount.Format())
	}
	return c, nil
}

// Format writes the amount as 1,120.00 (international grouping, two decimals).
// ParsePesos reads it back exactly.
func (c Centavos) Format() string {
	sign := ""
	v := int64(c)
	if v < 0 {
		sign, v = "-", -v
	}
	whole := strconv.FormatInt(v/100, 10)
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return fmt.Sprintf("%s%s.%02d", sign, b.String(), v%100)
}

// Plain writes the amount as 1120.00, the form the till pre-fills into an input.
func (c Centavos) Plain() string {
	return fmt.Sprintf("%d.%02d", int64(c)/100, int64(c)%100)
}

// mulDivHalfUp returns a*num/den rounded half away from zero, for non-negative
// a and positive num and den. Rounding is to the centavo, once, at the step
// where it is applied.
func mulDivHalfUp(a Centavos, num, den int64) Centavos {
	p := int64(a) * num
	q, r := p/den, p%den
	if 2*r >= den {
		q++
	}
	return Centavos(q)
}
