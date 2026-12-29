package medtill

import (
	"strings"
	"testing"
)

const today = "2026-12-29"

func vatRules() Rules { return DefaultSettings().Rules }

func nonVATRules() Rules {
	r := vatRules()
	r.VATRegistered = false
	return r
}

func oneLine(price string) SaleInput {
	return SaleInput{
		InvoiceNo: "SI-0001", InvoiceDate: today, Category: Senior, BuyerName: "Made Up Buyer",
		IDType: "osca", IDNumber: "OSCA-123",
		Lines: []LineInput{{Generic: "Paracetamol", Strength: "500 mg", Qty: "1", UnitPrice: price}},
	}
}

func mustCompute(t *testing.T, in SaleInput, r Rules) Sale {
	t.Helper()
	s, err := Compute(in, r, today)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	return s
}

// The BIR's own worked examples in RR 5-2017.
func TestBIRWorkedExampleVATRegistered(t *testing.T) {
	s := mustCompute(t, oneLine("1,120.00"), vatRules())
	if s.Gross != 112000 || s.VAT != 12000 || s.Net != 100000 || s.Discount != 20000 || s.Due != 80000 {
		t.Fatalf("got gross %d vat %d net %d discount %d due %d; want 112000 12000 100000 20000 80000", s.Gross, s.VAT, s.Net, s.Discount, s.Due)
	}
	// The two common wrong orders both give 896.00; this must not.
	if s.Due == 89600 {
		t.Fatal("20% was taken before the VAT was removed")
	}
}

func TestBIRWorkedExampleNonVATSeller(t *testing.T) {
	s := mustCompute(t, oneLine("1120"), nonVATRules())
	if s.VAT != 0 || s.Net != 112000 || s.Discount != 22400 || s.Due != 89600 {
		t.Fatalf("got vat %d net %d discount %d due %d; want 0 112000 22400 89600", s.VAT, s.Net, s.Discount, s.Due)
	}
}

// A medicine already exempt from VAT has no VAT in its price to take out.
func TestVATExemptMedicineHasNoVATRemoved(t *testing.T) {
	in := oneLine("1120")
	in.Lines[0].VATExemptItem = true
	s := mustCompute(t, in, vatRules())
	if s.VAT != 0 || s.Discount != 22400 || s.Due != 89600 {
		t.Fatalf("got vat %d discount %d due %d", s.VAT, s.Discount, s.Due)
	}
}

func TestQuantityAndSeveralLines(t *testing.T) {
	in := oneLine("5.60")
	in.Lines[0].Qty = "30" // 168.00 gross
	in.Lines = append(in.Lines, LineInput{Generic: "Amlodipine", Qty: "2", UnitPrice: "11.20", VATExemptItem: true})
	s := mustCompute(t, in, vatRules())
	l0, l1 := s.Lines[0], s.Lines[1]
	// 168.00 -> net 150.00, vat 18.00, disc 30.00, due 120.00
	if l0.Gross != 16800 || l0.Net != 15000 || l0.VAT != 1800 || l0.Discount != 3000 || l0.Due != 12000 {
		t.Fatalf("line 1: %+v", l0)
	}
	// 22.40 exempt -> disc 4.48, due 17.92
	if l1.Discount != 448 || l1.Due != 1792 {
		t.Fatalf("line 2: %+v", l1)
	}
	if s.Due != 13792 || s.Discount != 3448 || s.Gross != 19040 {
		t.Fatalf("totals due %d discount %d gross %d", s.Due, s.Discount, s.Gross)
	}
}

// Per-line rounding, half up, once per step; and the parts add back exactly.
func TestRoundingAndSmallAmounts(t *testing.T) {
	s := mustCompute(t, oneLine("0.05"), vatRules())
	l := s.Lines[0]
	if l.Net != 4 || l.VAT != 1 || l.Discount != 1 || l.Due != 3 {
		t.Fatalf("0.05: %+v", l)
	}
	if l.Net+l.VAT != l.Gross || l.Discount+l.Due != l.Net {
		t.Fatal("parts do not add back")
	}
	// Trap 22: a discount rounded to nothing says so.
	s = mustCompute(t, oneLine("0.01"), vatRules())
	l = s.Lines[0]
	if l.Discount != 0 || !strings.Contains(strings.Join(l.Notes, " "), "rounds to ₱0.00") {
		t.Fatalf("0.01: discount %d notes %v", l.Discount, l.Notes)
	}
}

// Never stack: the buyer gets the promo or the 20%, whichever leaves less to pay.
func TestPromoNeverStacks(t *testing.T) {
	in := oneLine("1120")
	in.Lines[0].PromoUnitPrice = "750" // below the statutory 800
	s := mustCompute(t, in, vatRules())
	l := s.Lines[0]
	if l.Treatment != "promo" || l.Discount != 0 || l.Due != 75000 || l.Deduction != 0 || l.StatutoryDue != 80000 {
		t.Fatalf("promo wins: %+v", l)
	}
	if s.Discount != 0 || s.Deduction != 0 || s.Due != 75000 || s.PromoGross != 75000 || s.Gross != 0 {
		t.Fatalf("promo sale totals: %+v", s)
	}

	in.Lines[0].PromoUnitPrice = "900" // above the statutory 800
	l = mustCompute(t, in, vatRules()).Lines[0]
	if l.Treatment != "statutory" || l.Due != 80000 || l.Discount != 20000 {
		t.Fatalf("statutory wins: %+v", l)
	}
	if l.Due < 75000 {
		t.Fatal("promo and 20% stacked")
	}
}

// RR 7-2026: where a supplier shares the discount, the pharmacy deducts only its own share.
func TestSupplierShareReducesDeductionNotDiscount(t *testing.T) {
	in := oneLine("1120")
	in.Lines[0].SupplierSharePct = "40"
	l := mustCompute(t, in, vatRules()).Lines[0]
	if l.Discount != 20000 || l.Supplier != 8000 || l.Deduction != 12000 || l.Due != 80000 {
		t.Fatalf("%+v", l)
	}
	in.Lines[0].SupplierSharePct = "101"
	if _, err := Compute(in, vatRules(), today); err == nil {
		t.Fatal("a share over 100% should be refused")
	}
}

func refused(t *testing.T, in SaleInput, r Rules, want string) {
	t.Helper()
	_, err := Compute(in, r, today)
	if err == nil {
		t.Fatalf("expected a refusal mentioning %q", want)
	}
	if !IsInputError(err) || !strings.Contains(err.Error(), want) {
		t.Fatalf("refusal %q does not mention %q", err, want)
	}
}

func TestPWDWithoutBookletIsRefusedByDefault(t *testing.T) {
	in := oneLine("100")
	in.Category, in.IDType, in.IDNumber = PWD, "pwd", "PWD-1"
	refused(t, in, vatRules(), "PWD purchase booklet")
	in.Booklet = true
	mustCompute(t, in, vatRules())
	// The operator may switch the rule off once they have confirmed it.
	r := vatRules()
	r.BookletPWD = false
	in.Booklet = false
	mustCompute(t, in, r)
}

func TestSeniorBookletOptionalByDefault(t *testing.T) {
	mustCompute(t, oneLine("100"), vatRules())
	r := vatRules()
	r.BookletSC = true
	refused(t, oneLine("100"), r, "senior's purchase booklet")
}

func TestPrescriptionDetailsRequiredForRxOnly(t *testing.T) {
	in := oneLine("100")
	in.Lines[0].Rx = true
	refused(t, in, vatRules(), "PRC licence")
	in.Doctor, in.DoctorPRC, in.RxDate = "A. Made-Up", "0000000", "2026-12-30"
	refused(t, in, vatRules(), "after the invoice date")
	in.RxDate = "2026-12-20"
	s := mustCompute(t, in, vatRules())
	if s.Doctor == "" {
		t.Fatal("prescription details lost")
	}
	// OTC only: prescription details are not kept.
	in.Lines[0].Rx = false
	if s := mustCompute(t, in, vatRules()); s.Doctor != "" || s.RxDate != "" {
		t.Fatal("prescription details kept on an OTC sale")
	}
}

func TestDeductionNeedsNameIDAndInvoice(t *testing.T) {
	in := oneLine("100")
	in.BuyerName = "  "
	refused(t, in, vatRules(), "buyer's name")
	in = oneLine("100")
	in.IDNumber = ""
	refused(t, in, vatRules(), "ID number")
	in = oneLine("100")
	in.InvoiceNo = ""
	refused(t, in, vatRules(), "invoice number")
}

func TestOtherRefusals(t *testing.T) {
	in := oneLine("100")
	in.InvoiceDate = "2026-12-30"
	refused(t, in, vatRules(), "after today")
	in = oneLine("100")
	in.Category = PWD // with an OSCA ID
	in.Booklet = true
	refused(t, in, vatRules(), "pick the ID")
	in = oneLine("100")
	in.Category = "SC+PWD"
	refused(t, in, vatRules(), "senior citizen or a person with disability")
	in = oneLine("1,12")
	refused(t, in, vatRules(), "thousands separator")
	in = oneLine("100")
	in.Lines[0].Qty = "1.5"
	refused(t, in, vatRules(), "whole number")
	in = oneLine("0")
	refused(t, in, vatRules(), "zero")
	in = oneLine("100")
	in.Lines = nil
	refused(t, in, vatRules(), "at least one medicine")
	// All problems at once.
	in = oneLine("abc")
	in.BuyerName = ""
	_, err := Compute(in, vatRules(), today)
	if err == nil || len(err.(*InputError).Problems) != 2 {
		t.Fatalf("want two problems at once, got %v", err)
	}
}

func TestKey(t *testing.T) {
	if Key("SI-0012") != Key("si 0012") || Key("SI0012") != "SI0012" {
		t.Fatal("invoice keys")
	}
	if Key("12-345 67") != Key("1234567") {
		t.Fatal("ID keys")
	}
}

func TestRulesValidate(t *testing.T) {
	r := vatRules()
	r.DiscountBP = 20 // 0.20% typed for 20%
	if r.Validate() == nil {
		t.Fatal("0.2% discount should be refused")
	}
	r = vatRules()
	if r.Validate() != nil || len(r.Changed()) != 0 {
		t.Fatal("defaults should validate and be unchanged")
	}
	r.VATBP = 1000
	if len(r.Changed()) != 1 {
		t.Fatal("a changed VAT rate should be reported")
	}
}
