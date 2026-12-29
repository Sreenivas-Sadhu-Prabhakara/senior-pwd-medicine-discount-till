package medtill

import (
	"fmt"
	"sort"
)

// Totals add up the discounted (statutory) lines of a set of sales.
type Totals struct {
	Sales     int      `json:"sales"`     // sales with at least one discounted line
	Lines     int      `json:"lines"`     // discounted lines
	Gross     Centavos `json:"gross"`     // shelf price of those lines
	VAT       Centavos `json:"vat"`       // VAT exempted
	Net       Centavos `json:"net"`       // VAT-exempt sales: the discount base
	Discount  Centavos `json:"discount"`  // 20% granted
	Supplier  Centavos `json:"supplier"`  // borne by suppliers under a sharing agreement
	Deduction Centavos `json:"deduction"` // the pharmacy's own share: the deduction
	Due       Centavos `json:"due"`       // collected on those lines
	// PromoLines were sold at a promo price instead: not discounted, not deductible.
	PromoLines int `json:"promoLines"`
}

func (t *Totals) add(s *Sale) {
	counted := false
	for _, l := range s.Lines {
		if l.Treatment == "promo" {
			t.PromoLines++
			continue
		}
		counted = true
		t.Lines++
		t.Gross += l.Gross
		t.VAT += l.VAT
		t.Net += l.Net
		t.Discount += l.Discount
		t.Supplier += l.Supplier
		t.Deduction += l.Deduction
		t.Due += l.Due
	}
	if counted {
		t.Sales++
	}
}

// MonthRow is one month of the deduction schedule.
type MonthRow struct {
	Month string `json:"month"` // YYYY-MM, by invoice date
	SC    Totals `json:"sc"`
	PWD   Totals `json:"pwd"`
	All   Totals `json:"all"`
	// Late counts the sales that count in this month but were recorded after
	// the month ended: a figure already given to the bookkeeper has moved.
	Late int `json:"late"`
	// Withdrawn counts sales dated in this month that were voided or
	// superseded, and so are left out.
	Withdrawn int `json:"withdrawn"`
}

// Schedule is the deduction schedule for a calendar year, month by month.
type Schedule struct {
	Year   int        `json:"year"`
	Months []MonthRow `json:"months"`
	Year12 MonthRow   `json:"total"`
}

// BuildSchedule rolls the sales that count up by month of invoice date. Totals
// come from replaying the register every time; nothing is stored. Months with
// no sales are listed with zeros, so an empty month reads as empty rather than
// missing.
func (r *Register) BuildSchedule(year int) Schedule {
	out := Schedule{Year: year}
	rows := map[string]*MonthRow{}
	for m := 1; m <= 12; m++ {
		k := fmt.Sprintf("%04d-%02d", year, m)
		rows[k] = &MonthRow{Month: k}
	}
	st := r.Statuses()
	for _, e := range r.Entries {
		if e.Kind != "sale" || e.Sale == nil {
			continue
		}
		month := e.Sale.InvoiceDate[:7]
		row, ok := rows[month]
		if !ok {
			continue
		}
		if st[e.Seq].State != "effective" {
			row.Withdrawn++
			continue
		}
		if e.RecordedDate()[:7] > month {
			row.Late++
		}
		switch e.Sale.Category {
		case Senior:
			row.SC.add(e.Sale)
		case PWD:
			row.PWD.add(e.Sale)
		}
		row.All.add(e.Sale)
	}
	keys := make([]string, 0, 12)
	for k := range rows {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out.Year12.Month = fmt.Sprintf("%04d", year)
	for _, k := range keys {
		row := *rows[k]
		out.Months = append(out.Months, row)
		sumInto(&out.Year12.SC, row.SC)
		sumInto(&out.Year12.PWD, row.PWD)
		sumInto(&out.Year12.All, row.All)
		out.Year12.Late += row.Late
		out.Year12.Withdrawn += row.Withdrawn
	}
	return out
}

func sumInto(t *Totals, o Totals) {
	t.Sales += o.Sales
	t.Lines += o.Lines
	t.Gross += o.Gross
	t.VAT += o.VAT
	t.Net += o.Net
	t.Discount += o.Discount
	t.Supplier += o.Supplier
	t.Deduction += o.Deduction
	t.Due += o.Due
	t.PromoLines += o.PromoLines
}
