package medtill

import (
	"errors"
	"fmt"
)

// Every statutory figure the tool uses lives in this file, with where it comes
// from. The rates are editable in Settings in case the law changes, and every
// recorded sale keeps a copy of the rates and rules it was worked out on, so a
// later change never restates a past month.

const (
	// DefaultVATBP is the value-added tax rate in basis points (1200 = 12%).
	// NIRC s.106 as amended. The BIR's own worked example in RR 5-2017
	// (₱1,120 less ₱120 VAT = ₱1,000) uses it.
	DefaultVATBP = 1200
	// DefaultDiscountBP is the statutory discount in basis points (2000 = 20%).
	// RA 9994 s.4(a) for senior citizens; RA 10754 s.1 (amending RA 7277 s.32)
	// for persons with disability.
	DefaultDiscountBP = 2000
)

// Sources printed beside the figures in the interface and the README.
const (
	SourceRR52017   = "https://ncda.gov.ph/disability-laws/implementing-rules-and-regulations-irr/revenue-regulations-no-5-2017-rules-and-regulations-implementing-republic-act-no-10754/"
	SourceRA9994    = "https://lawphil.net/statutes/repacts/ra2010/ra_9994_2010.html"
	SourceRA10754   = "https://lawphil.net/statutes/repacts/ra2016/ra_10754_2016.html"
	SourceRR72026   = "https://www.aureadalaw.com/post/bir-rr-no-7-2026-senior-citizen-discount-deduction-limited-to-your-share-of-the-burden"
	SourceNoStack   = "https://www.aureadalaw.com/post/sc-clarifies-senior-citizen-discounts-promotional-discounts-cannot-be-stacked-with-the-20-statutor"
	SourceBooklet   = "https://www.gmanetwork.com/news/topstories/nation/930737/seniors-can-now-avail-of-medicine-discount-sans-purchase-booklet-doh/story/"
	SourceGuide     = "https://kasslypos.com/guides/senior-citizen-pwd-discount-computation"
	SourceVATExempt = "https://mb.com.ph/2026/04/14/bir-expands-vat-free-medicines-list"
)

// Category is the law a discount is claimed under. A buyer who is both a senior
// citizen and a person with disability still gets one 20% only, so a sale has
// exactly one category.
type Category string

const (
	Senior Category = "SC"
	PWD    Category = "PWD"
)

// Label is the category in words.
func (c Category) Label() string {
	switch c {
	case Senior:
		return "Senior citizen (RA 9994)"
	case PWD:
		return "Person with disability (RA 10754)"
	}
	return string(c)
}

// IDTypes lists the identity documents accepted per category. Seniors may show
// any government ID proving age since DOH AO 2024-0017; a PWD shows the PWD ID.
var IDTypes = map[Category][]IDType{
	Senior: {{"osca", "Senior citizen ID (OSCA)"}, {"passport", "Philippine passport"}, {"govt", "Other government ID showing age"}},
	PWD:    {{"pwd", "PWD ID"}},
}

// IDType is one accepted identity document.
type IDType struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

func idTypeOK(c Category, code string) bool {
	for _, t := range IDTypes[c] {
		if t.Code == code {
			return true
		}
	}
	return false
}

// IDTypeLabel names an ID type code.
func IDTypeLabel(c Category, code string) string {
	for _, t := range IDTypes[c] {
		if t.Code == code {
			return t.Label
		}
	}
	return code
}

// TaxpayerSizes are the RA 11976 sizes by yearly gross sales. The tool only
// stores the choice and prints it; it does not test the pharmacy's sales.
var TaxpayerSizes = []IDType{
	{"micro", "Micro (gross sales below ₱3M)"},
	{"small", "Small (₱3M to below ₱20M)"},
	{"medium", "Medium (₱20M to below ₱1B)"},
	{"large", "Large (₱1B and up)"},
}

// Settings are the pharmacy's own details and the rules the till applies. They
// are mutable; the part that governs a sale is copied into the sale (Rules).
type Settings struct {
	Pharmacy     string `json:"pharmacy"`
	TIN          string `json:"tin"`
	Address      string `json:"address"`
	Pharmacist   string `json:"pharmacist"`
	PRCLicence   string `json:"prcLicence"`
	TaxpayerSize string `json:"taxpayerSize"`
	// EInvoicePermit is set only by an operator who holds a BIR permit; without
	// it every printout says it is not a BIR e-invoice.
	EInvoicePermit bool  `json:"eInvoicePermit"`
	Rules          Rules `json:"rules"`
}

// Rules are the figures and switches a sale is computed and validated under.
// A copy is stored inside every recorded sale and covered by its hash.
type Rules struct {
	VATRegistered bool  `json:"vatRegistered"`
	VATBP         int64 `json:"vatBP"`
	DiscountBP    int64 `json:"discountBP"`
	// BookletSC: DOH AO 2024-0017 dropped the purchase booklet for seniors, so
	// it is optional by default.
	BookletSC bool `json:"bookletSC"`
	// BookletPWD: no rule dropping it for PWDs was found (DOH AO 2017-0008), so
	// it is required by default. Not settled; the operator may change it.
	BookletPWD bool `json:"bookletPWD"`
}

// DefaultSettings is a VAT-registered pharmacy on the statutory rates.
func DefaultSettings() Settings {
	return Settings{Rules: Rules{VATRegistered: true, VATBP: DefaultVATBP, DiscountBP: DefaultDiscountBP, BookletPWD: true}}
}

// Validate refuses rates outside any sensible range, so 20 typed as 0.20 or
// 2000 typed as 20 is caught at the form.
func (r Rules) Validate() error {
	if r.VATBP < 100 || r.VATBP > 3000 {
		return fmt.Errorf("VAT rate %s%% is outside 1%% to 30%%", bpText(r.VATBP))
	}
	if r.DiscountBP < 100 || r.DiscountBP > 5000 {
		return fmt.Errorf("discount rate %s%% is outside 1%% to 50%%", bpText(r.DiscountBP))
	}
	return nil
}

// Changed lists the figures that differ from the statutory defaults, so the
// interface and the slip can say so.
func (r Rules) Changed() []string {
	var out []string
	if r.VATBP != DefaultVATBP {
		out = append(out, fmt.Sprintf("VAT %s%% (statutory default 12%%)", bpText(r.VATBP)))
	}
	if r.DiscountBP != DefaultDiscountBP {
		out = append(out, fmt.Sprintf("discount %s%% (statutory default 20%%)", bpText(r.DiscountBP)))
	}
	return out
}

// ValidateSettings checks a settings form.
func ValidateSettings(s Settings) error {
	if err := s.Rules.Validate(); err != nil {
		return err
	}
	if s.TaxpayerSize != "" {
		ok := false
		for _, t := range TaxpayerSizes {
			ok = ok || t.Code == s.TaxpayerSize
		}
		if !ok {
			return fmt.Errorf("taxpayer size %q is not one of micro, small, medium, large", s.TaxpayerSize)
		}
	}
	if len(s.Pharmacy) > 200 || len(s.Address) > 300 || len(s.TIN) > 40 || len(s.Pharmacist) > 120 || len(s.PRCLicence) > 40 {
		return errors.New("a settings field is too long")
	}
	return nil
}

// bpText writes basis points as a percentage: 1200 -> "12", 1250 -> "12.5".
func bpText(bp int64) string {
	if bp%100 == 0 {
		return fmt.Sprintf("%d", bp/100)
	}
	s := fmt.Sprintf("%d.%02d", bp/100, bp%100)
	if s[len(s)-1] == '0' {
		s = s[:len(s)-1]
	}
	return s
}

// ParsePercent reads a rate like "12" or "12.5" into basis points.
func ParsePercent(raw string) (int64, error) {
	c, err := ParsePesos(raw) // same grammar: digits, optional two decimals
	if err != nil || len(raw) > 8 {
		return 0, fmt.Errorf("%q is not a percentage", raw)
	}
	return int64(c), nil
}
