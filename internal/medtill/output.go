package medtill

// This file holds every printed and exported layout the tool makes: the sale
// slip, the purchase-booklet line and the register CSV. They are THIS TOOL'S
// OWN working layouts. None is a prescribed BIR form, a BIR invoice or a BIR
// e-invoice; check each against the current rules before relying on it.

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

// LayoutNotice is printed on every slip and at the head of every export.
const LayoutNotice = "This tool's own working layout, not a prescribed BIR form. The tax document for this sale is your registered invoice."

const slipWidth = 46

func padLine(label string, amount string) string {
	gap := slipWidth - len([]rune(label)) - len([]rune(amount))
	if gap < 1 {
		gap = 1
	}
	return label + strings.Repeat(" ", gap) + amount
}

// Slip writes the sale slip for one recorded sale: the working of the discount,
// line by line, with the buyer's and pharmacy's details. eInvoicePermit is the
// operator's statement that they hold a BIR e-invoicing permit; without it the
// slip says it is not a BIR e-invoice.
func Slip(e Entry, status Status, eInvoicePermit bool) string {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	s, ph, r := e.Sale, e.Pharmacy, e.Rules
	rule := strings.Repeat("-", slipWidth)
	w("SC/PWD MEDICINE DISCOUNT SLIP")
	w("NOT AN INVOICE. NOT AN OFFICIAL RECEIPT.")
	if !eInvoicePermit {
		w("NOT A BIR E-INVOICE.")
	}
	if status.State != "effective" {
		w("*** %s BY ENTRY %d: DOES NOT COUNT ***", strings.ToUpper(status.State), status.By)
	}
	w("%s", rule)
	if ph.Pharmacy != "" {
		w("%s", ph.Pharmacy)
	}
	if ph.Address != "" {
		w("%s", ph.Address)
	}
	if ph.TIN != "" {
		w("TIN %s", ph.TIN)
	}
	w("Invoice no. %s   Invoice date %s", s.InvoiceNo, s.InvoiceDate)
	w("Register entry %d, recorded %s", e.Seq, e.RecordedAt)
	if s.Supersedes > 0 {
		w("Corrects register entry %d", s.Supersedes)
	}
	w("%s", rule)
	w("Buyer: %s", s.BuyerName)
	w("%s", s.Category.Label())
	w("%s no. %s", IDTypeLabel(s.Category, s.IDType), s.IDNumber)
	if s.Booklet {
		w("Purchase booklet presented")
	} else {
		w("Purchase booklet not presented")
	}
	if s.Doctor != "" {
		w("Rx: prescribed by %s, PRC %s, dated %s", s.Doctor, s.DoctorPRC, s.RxDate) // the name as typed: "Dr" prefixed to "Dr. Cruz" printed "Dr Dr."
	}
	if r.VATRegistered {
		w("Seller VAT-registered: VAT %s%% out first, then %s%% off", bpText(r.VATBP), bpText(r.DiscountBP))
	} else {
		w("Seller not VAT-registered: %s%% off the shelf price", bpText(r.DiscountBP))
	}
	if ch := r.Changed(); len(ch) > 0 {
		w("RATES CHANGED FROM STATUTE: %s", strings.Join(ch, "; "))
	}
	w("%s", rule)
	for i, l := range s.Lines {
		name := l.Generic
		if l.Brand != "" {
			name += " (" + l.Brand + ")"
		}
		if l.Strength != "" {
			name += " " + l.Strength
		}
		tag := "OTC"
		if l.Rx {
			tag = "Rx"
		}
		w("%d. %s [%s]", i+1, name, tag)
		if l.Treatment == "promo" {
			w("%s", padLine(fmt.Sprintf("   %d x %s promo price", l.Qty, l.Promo.Format()), l.Due.Format()))
			w("   Regular VATable sale at the promo price;")
			w("   no 20%% discount (statutory would be %s)", l.StatutoryDue.Format())
			continue
		}
		w("%s", padLine(fmt.Sprintf("   %d x %s", l.Qty, l.UnitPrice.Format()), l.Gross.Format()))
		if l.VAT > 0 {
			w("%s", padLine("   Less VAT (VAT-exempt sale)", "-"+l.VAT.Format()))
		} else if l.VATExemptItem && r.VATRegistered {
			w("   VAT-exempt medicine: no VAT in price")
		}
		w("%s", padLine(fmt.Sprintf("   Less %s%% discount of %s", bpText(r.DiscountBP), l.Net.Format()), "-"+l.Discount.Format()))
		w("%s", padLine("   Line due", l.Due.Format()))
	}
	w("%s", rule)
	if s.Gross > 0 {
		w("%s", padLine("Shelf price, discounted items", s.Gross.Format()))
		w("%s", padLine("VAT exempted", s.VAT.Format()))
		w("%s", padLine("VAT-exempt sale (discount base)", s.Net.Format()))
		w("%s", padLine(fmt.Sprintf("%s%% discount granted", bpText(r.DiscountBP)), s.Discount.Format()))
	}
	if s.PromoGross > 0 {
		w("%s", padLine("Items at promo price", s.PromoGross.Format()))
	}
	w("%s", padLine("AMOUNT DUE (PHP)", s.Due.Format()))
	w("%s", rule)
	w("Buyer's signature  ______________________")
	w("Pharmacist  %s  PRC %s", ph.Pharmacist, ph.PRCLicence)
	w("Signature  ______________________")
	w("%s", rule)
	for _, l := range wrap(LayoutNotice, slipWidth) {
		w("%s", l)
	}
	return b.String()
}

// BookletLines writes the lines to copy into the buyer's purchase booklet, one
// per medicine at the statutory discount. The columns are this tool's own;
// copy them into the columns the booklet itself prints.
func BookletLines(e Entry) []string {
	var out []string
	s, ph := e.Sale, e.Pharmacy
	for _, l := range s.Lines {
		if l.Treatment == "promo" {
			continue
		}
		name := l.Generic
		if l.Brand != "" {
			name += " (" + l.Brand + ")"
		}
		if l.Strength != "" {
			name += " " + l.Strength
		}
		out = append(out, fmt.Sprintf("%s | invoice %s | %s | %s | qty %d | price ₱%s | discount ₱%s | paid ₱%s | pharmacist %s PRC %s | buyer %s, ID %s | signatures: pharmacist ____ buyer ____",
			s.InvoiceDate, s.InvoiceNo, ph.Pharmacy, name, l.Qty, l.Gross.Format(), l.Discount.Format(), l.Due.Format(),
			ph.Pharmacist, ph.PRCLicence, s.BuyerName, s.IDNumber))
	}
	return out
}

// registerColumns is the one place the CSV layout is defined.
var registerColumns = []string{
	"entry", "recorded_at", "invoice_date", "invoice_no", "category", "buyer_name", "id_type", "id_number",
	"booklet", "medicine", "brand", "strength", "rx", "qty", "unit_price_php", "vat_exempt_item",
	"gross_php", "vat_exempted_php", "vat_exempt_sale_php", "discount_php", "supplier_share_pct",
	"supplier_share_php", "deductible_php", "amount_due_php", "corrects_entry",
}

// csvSafe stops a spreadsheet from reading a typed name as a formula.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// WriteRegisterCSV writes one row per discounted medicine line of the sales that
// count, with invoice date inside [from, to] (YYYY-MM-DD, inclusive). Voided,
// superseded and promo lines are left out; they are not deductible.
func WriteRegisterCSV(out io.Writer, r *Register, from, to string) (int, error) {
	cw := csv.NewWriter(out)
	if err := cw.Write([]string{"# " + LayoutNotice + " Amounts in Philippine pesos. Voided, superseded and promo-price lines are left out."}); err != nil {
		return 0, err
	}
	if err := cw.Write(registerColumns); err != nil {
		return 0, err
	}
	rows := 0
	for _, e := range r.Effective() {
		s := e.Sale
		if s.InvoiceDate < from || s.InvoiceDate > to {
			continue
		}
		for _, l := range s.Lines {
			if l.Treatment == "promo" {
				continue
			}
			corrects := ""
			if s.Supersedes > 0 {
				corrects = fmt.Sprint(s.Supersedes)
			}
			rec := []string{
				fmt.Sprint(e.Seq), e.RecordedAt, s.InvoiceDate, csvSafe(s.InvoiceNo), string(s.Category), csvSafe(s.BuyerName),
				IDTypeLabel(s.Category, s.IDType), csvSafe(s.IDNumber), yes(s.Booklet), csvSafe(l.Generic), csvSafe(l.Brand),
				csvSafe(l.Strength), yes(l.Rx), fmt.Sprint(l.Qty), l.UnitPrice.Plain(), yes(l.VATExemptItem),
				l.Gross.Plain(), l.VAT.Plain(), l.Net.Plain(), l.Discount.Plain(), fmt.Sprint(l.SharePct),
				l.Supplier.Plain(), l.Deduction.Plain(), l.Due.Plain(), corrects,
			}
			if err := cw.Write(rec); err != nil {
				return rows, err
			}
			rows++
		}
	}
	cw.Flush()
	return rows, cw.Error()
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// wrap breaks text into lines of at most width runes, at spaces.
func wrap(text string, width int) []string {
	var out []string
	line := ""
	for _, word := range strings.Fields(text) {
		if line != "" && len([]rune(line))+1+len([]rune(word)) > width {
			out = append(out, line)
			line = word
			continue
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}
