package medtill

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// LineInput is one medicine on a sale as typed at the counter. Amounts arrive
// as text and are parsed here, by the one parser, so the interface never does
// arithmetic of its own.
type LineInput struct {
	Generic  string `json:"generic"`
	Brand    string `json:"brand"`
	Strength string `json:"strength"`
	Qty      string `json:"qty"`
	// UnitPrice is the shelf price of one unit, as the pharmacy normally sells
	// it (VAT included when the pharmacy is VAT-registered).
	UnitPrice string `json:"unitPrice"`
	// VATExemptItem marks a medicine already exempt from VAT by law (the FDA's
	// list of VAT-exempt medicines under RA 11534). There is no VAT to take out
	// of its price. The tool does not hold the list; the operator ticks it.
	VATExemptItem bool `json:"vatExemptItem"`
	// Rx marks a prescription medicine; it needs the prescription details.
	Rx bool `json:"rx"`
	// PromoUnitPrice, if not empty, is a promotional price the item is on. The
	// buyer gets the promo or the statutory discount, whichever leaves less to
	// pay, never both.
	PromoUnitPrice string `json:"promoUnitPrice"`
	// SupplierSharePct is the percentage of the discount the supplier bears
	// under a sharing agreement (RR 7-2026). The pharmacy deducts only the rest.
	SupplierSharePct string `json:"supplierSharePct"`
}

// SaleInput is one SC/PWD sale as typed at the counter.
type SaleInput struct {
	InvoiceNo   string      `json:"invoiceNo"`
	InvoiceDate string      `json:"invoiceDate"`
	Category    Category    `json:"category"`
	BuyerName   string      `json:"buyerName"`
	IDType      string      `json:"idType"`
	IDNumber    string      `json:"idNumber"`
	Booklet     bool        `json:"booklet"`
	Doctor      string      `json:"doctor"`
	DoctorPRC   string      `json:"doctorPrc"`
	RxDate      string      `json:"rxDate"`
	Lines       []LineInput `json:"lines"`
	// Supersedes is the number of an earlier entry this sale corrects; 0 if none.
	Supersedes int `json:"supersedes"`
}

// Line is one medicine, parsed and worked out. Every figure is kept so the
// slip, the booklet and the register read it rather than recomputing.
type Line struct {
	Generic       string   `json:"generic"`
	Brand         string   `json:"brand"`
	Strength      string   `json:"strength"`
	Qty           int64    `json:"qty"`
	UnitPrice     Centavos `json:"unitPrice"`
	VATExemptItem bool     `json:"vatExemptItem"`
	Rx            bool     `json:"rx"`
	Promo         Centavos `json:"promoUnitPrice"`
	SharePct      int64    `json:"supplierSharePct"`

	// Treatment is "statutory" (VAT out, then 20% off) or "promo" (the promo
	// price as a regular sale, no statutory discount).
	Treatment string   `json:"treatment"`
	Gross     Centavos `json:"gross"`     // qty x shelf price
	VAT       Centavos `json:"vat"`       // VAT taken out (0 if none was in the price)
	Net       Centavos `json:"net"`       // VAT-exempt price: the discount base
	Discount  Centavos `json:"discount"`  // the 20%
	Due       Centavos `json:"due"`       // what the buyer pays for this line
	Supplier  Centavos `json:"supplier"`  // part of the discount the supplier bears
	Deduction Centavos `json:"deduction"` // the pharmacy's own share: what it may deduct
	// StatutoryDue is what the line would cost under the statutory discount,
	// kept for a promo line so the slip can show the comparison.
	StatutoryDue Centavos `json:"statutoryDue"`
	Notes        []string `json:"notes"`
}

// Sale is the worked-out sale; it is what goes into the register.
type Sale struct {
	InvoiceNo   string   `json:"invoiceNo"`
	InvoiceDate string   `json:"invoiceDate"`
	Category    Category `json:"category"`
	BuyerName   string   `json:"buyerName"`
	IDType      string   `json:"idType"`
	IDNumber    string   `json:"idNumber"`
	Booklet     bool     `json:"booklet"`
	Doctor      string   `json:"doctor"`
	DoctorPRC   string   `json:"doctorPrc"`
	RxDate      string   `json:"rxDate"`
	Lines       []Line   `json:"lines"`
	Supersedes  int      `json:"supersedes"`

	Gross     Centavos `json:"gross"`
	VAT       Centavos `json:"vat"`
	Net       Centavos `json:"net"`
	Discount  Centavos `json:"discount"`
	Due       Centavos `json:"due"`
	Supplier  Centavos `json:"supplier"`
	Deduction Centavos `json:"deduction"`
	// PromoGross is the takings on lines sold at the promo price instead.
	PromoGross Centavos `json:"promoGross"`
}

// ComputeLine works out one line under the rules. It is the order of operations
// the BIR prescribes in RR 5-2017: on a VAT-registered seller's VAT-inclusive
// price, take the VAT out first, then 20% off what is left; a non-VAT seller,
// or a medicine already exempt, takes 20% off the price as it stands.
func ComputeLine(l Line, r Rules) Line {
	l.Notes = nil
	l.Gross = Centavos(l.Qty) * l.UnitPrice
	l.Net, l.VAT = l.Gross, 0
	switch {
	case !r.VATRegistered:
		l.Notes = append(l.Notes, "seller not VAT-registered: 20% off the shelf price, no VAT to take out")
	case l.VATExemptItem:
		l.Notes = append(l.Notes, "medicine already VAT-exempt: no VAT in its price, 20% off the shelf price")
	default:
		l.Net = mulDivHalfUp(l.Gross, 10000, 10000+r.VATBP)
		l.VAT = l.Gross - l.Net
	}
	l.Discount = mulDivHalfUp(l.Net, r.DiscountBP, 10000)
	l.Due = l.Net - l.Discount
	l.StatutoryDue = l.Due
	l.Treatment = "statutory"
	if l.Discount == 0 {
		l.Notes = append(l.Notes, "the discount rounds to ₱0.00 at the centavo: the amount is too small, not exempt")
	}
	if l.Promo > 0 {
		promoDue := Centavos(l.Qty) * l.Promo
		if promoDue < l.Due {
			// The promo leaves the buyer less to pay. It is a regular sale at
			// the promo price: no statutory discount, nothing to deduct.
			l.Notes = append(l.Notes, fmt.Sprintf("promo price ₱%s is lower than the statutory ₱%s: promo applied instead, never both", promoDue.Format(), l.Due.Format()))
			l.Treatment = "promo"
			l.Gross, l.VAT, l.Net, l.Discount, l.Due = promoDue, 0, promoDue, 0, promoDue
		} else {
			l.Notes = append(l.Notes, fmt.Sprintf("statutory discount (₱%s due) beats the promo (₱%s): promo not applied", l.Due.Format(), promoDue.Format()))
		}
	}
	l.Supplier = 0
	if l.Treatment == "statutory" && l.SharePct > 0 {
		l.Supplier = mulDivHalfUp(l.Discount, l.SharePct, 100)
	}
	l.Deduction = l.Discount - l.Supplier
	return l
}

// Compute parses and validates a sale against the rules and works it out. today
// is the pharmacy's calendar date (Philippine time) at the moment of entry.
func Compute(in SaleInput, r Rules, today string) (Sale, error) {
	var problems []string
	add := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }

	s := Sale{
		InvoiceNo: clean(in.InvoiceNo), InvoiceDate: strings.TrimSpace(in.InvoiceDate), Category: in.Category,
		BuyerName: clean(in.BuyerName), IDType: in.IDType, IDNumber: clean(in.IDNumber), Booklet: in.Booklet,
		Doctor: clean(in.Doctor), DoctorPRC: clean(in.DoctorPRC), RxDate: strings.TrimSpace(in.RxDate),
		Supersedes: in.Supersedes,
	}
	for _, f := range []string{s.InvoiceNo, s.BuyerName, s.IDNumber, s.Doctor, s.DoctorPRC} {
		if utf8.RuneCountInString(f) > 120 {
			add("%q is longer than 120 characters", f)
		}
	}
	if s.InvoiceNo == "" {
		add("the invoice number is missing: type the number of the registered invoice you issued for this sale")
	}
	if !validDate(s.InvoiceDate) {
		add("the invoice date %q is not a date", s.InvoiceDate)
	} else if s.InvoiceDate > today {
		add("the invoice date %s is after today (%s)", s.InvoiceDate, today)
	} else if s.InvoiceDate < "2010-01-01" {
		add("the invoice date %s is before RA 9994 took effect", s.InvoiceDate)
	}
	switch s.Category {
	case Senior, PWD:
		if !idTypeOK(s.Category, s.IDType) {
			add("pick the ID the buyer showed (%q is not accepted for %s)", s.IDType, s.Category.Label())
		}
	default:
		add("pick whether the buyer is a senior citizen or a person with disability")
	}
	// Without the name and the ID number the BIR refuses the deduction.
	if s.BuyerName == "" {
		add("the buyer's name is missing: without it the discount cannot be deducted")
	}
	if s.IDNumber == "" {
		add("the buyer's ID number is missing: without it the discount cannot be deducted")
	}
	if s.Category == Senior && r.BookletSC && !s.Booklet {
		add("your settings require the senior's purchase booklet, and it was not presented")
	}
	if s.Category == PWD && r.BookletPWD && !s.Booklet {
		add("the PWD purchase booklet was not presented: it is treated as required for PWD medicine discounts (DOH AO 2017-0008; no rule dropping it was found). Do not give the discount, or change the setting once you have confirmed the current rule")
	}
	if len(in.Lines) == 0 {
		add("add at least one medicine")
	}
	if len(in.Lines) > 50 {
		add("a sale holds at most 50 medicines")
	}
	anyRx := false
	for i, li := range in.Lines {
		n := i + 1
		l := Line{Generic: clean(li.Generic), Brand: clean(li.Brand), Strength: clean(li.Strength), VATExemptItem: li.VATExemptItem, Rx: li.Rx}
		if utf8.RuneCountInString(l.Generic+l.Brand+l.Strength) > 200 {
			add("medicine %d: the name, brand and strength together are longer than 200 characters", n)
		}
		if l.Generic == "" {
			add("medicine %d: the generic name is missing", n)
		}
		q, err := strconv.ParseInt(strings.TrimSpace(li.Qty), 10, 64)
		if err != nil || q < 1 || q > 100000 {
			add("medicine %d: quantity %q is not a whole number of units from 1 to 100,000", n, li.Qty)
		}
		l.Qty = q
		if l.UnitPrice, err = ParsePesos(li.UnitPrice); err != nil {
			add("medicine %d: price: %v", n, err)
		} else if l.UnitPrice == 0 {
			add("medicine %d: the price is zero", n)
		}
		if strings.TrimSpace(li.PromoUnitPrice) != "" {
			if l.Promo, err = ParsePesos(li.PromoUnitPrice); err != nil {
				add("medicine %d: promo price: %v", n, err)
			} else if l.Promo == 0 {
				add("medicine %d: a promo price of zero is not a price; leave it empty for no promo", n)
			}
		}
		if share := strings.TrimSpace(li.SupplierSharePct); share != "" {
			p, err := strconv.ParseInt(share, 10, 64)
			if err != nil || p < 0 || p > 100 {
				add("medicine %d: supplier's share %q is not a whole percentage from 0 to 100", n, li.SupplierSharePct)
			}
			l.SharePct = p
		}
		anyRx = anyRx || l.Rx
		s.Lines = append(s.Lines, l)
	}
	if anyRx {
		if s.Doctor == "" || s.DoctorPRC == "" {
			add("a prescription medicine needs the prescribing doctor's name and PRC licence number")
		}
		if !validDate(s.RxDate) {
			add("a prescription medicine needs the prescription date")
		} else if validDate(s.InvoiceDate) && s.RxDate > s.InvoiceDate {
			add("the prescription date %s is after the invoice date %s", s.RxDate, s.InvoiceDate)
		}
	} else {
		s.Doctor, s.DoctorPRC, s.RxDate = "", "", ""
	}
	if len(problems) > 0 {
		return Sale{}, &InputError{Problems: problems}
	}
	for i := range s.Lines {
		l := ComputeLine(s.Lines[i], r)
		s.Lines[i] = l
		if l.Treatment == "promo" {
			s.PromoGross += l.Gross
			s.Due += l.Due
			continue
		}
		s.Gross += l.Gross
		s.VAT += l.VAT
		s.Net += l.Net
		s.Discount += l.Discount
		s.Due += l.Due
		s.Supplier += l.Supplier
		s.Deduction += l.Deduction
	}
	return s, nil
}

// InputError carries every problem with a sale at once, so the cashier fixes
// them in one go rather than one per attempt.
type InputError struct{ Problems []string }

func (e *InputError) Error() string { return strings.Join(e.Problems, "; ") }

// IsInputError reports whether err is a refusal of what was typed.
func IsInputError(err error) bool {
	var ie *InputError
	return errors.As(err, &ie)
}

func clean(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func validDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// Key reduces a typed identifier to letters and digits in upper case, so
// "SI-0012", "si 0012" and "SI0012" are one invoice, and "12-345 67" and
// "1234567" are one ID.
func Key(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return b.String()
}
