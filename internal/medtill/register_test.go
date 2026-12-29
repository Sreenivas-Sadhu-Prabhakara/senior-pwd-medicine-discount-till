package medtill

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var (
	dec5  = time.Date(2026, 12, 5, 10, 0, 0, 0, PHT)
	dec6  = time.Date(2026, 12, 6, 10, 0, 0, 0, PHT)
	jan3  = time.Date(2027, 1, 3, 9, 0, 0, 0, PHT)
	ph    = Pharmacy{Pharmacy: "Made-Up Botika", Pharmacist: "Made-Up Pharmacist", PRCLicence: "000"}
	rules = DefaultSettings().Rules
)

func sale(t *testing.T, invoice, date string, cat Category, name, id, price string) Sale {
	t.Helper()
	in := SaleInput{InvoiceNo: invoice, InvoiceDate: date, Category: cat, BuyerName: name, IDNumber: id, Booklet: true,
		Lines: []LineInput{{Generic: "Losartan", Strength: "50 mg", Qty: "1", UnitPrice: price}}}
	in.IDType = "osca"
	if cat == PWD {
		in.IDType = "pwd"
	}
	s, err := Compute(in, rules, "2027-12-31")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func record(t *testing.T, r *Register, s Sale, at time.Time) Entry {
	t.Helper()
	e, err := r.RecordSale(s, rules, ph, at)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestChainVerifiesAndCatchesATamperedEntry(t *testing.T) {
	r := New()
	record(t, r, sale(t, "SI-1", "2026-12-05", Senior, "Buyer A", "1", "1120"), dec5)
	record(t, r, sale(t, "SI-2", "2026-12-05", PWD, "Buyer B", "2", "1120"), dec5)
	record(t, r, sale(t, "SI-3", "2026-12-06", Senior, "Buyer C", "3", "560"), dec6)
	if c := r.Verify(); !c.OK || c.Entries != 3 {
		t.Fatalf("fresh chain: %+v", c)
	}
	raw, _ := json.Marshal(r)
	// Raise entry 2's discount in the saved file, as a hand edit would.
	// Entry 1 holds the same figure; change the one after "SI-2".
	i := bytes.Index(raw, []byte(`"SI-2"`))
	j := bytes.Index(raw[i:], []byte(`"discount":20000`)) + i
	tampered := append(append(append([]byte{}, raw[:j]...), []byte(`"discount":25000`)...), raw[j+len(`"discount":20000`):]...)
	var back Register
	if err := json.Unmarshal(tampered, &back); err != nil {
		t.Fatal(err)
	}
	c := back.Verify()
	if c.OK || c.BadSeq != 2 {
		t.Fatalf("tampered entry 2 not caught: %+v", c)
	}

	// Removing an entry breaks the chain at the gap.
	cut := *r
	cut.Entries = append([]Entry{}, r.Entries[0], r.Entries[2])
	if c := cut.Verify(); c.OK || c.BadSeq != 2 {
		t.Fatalf("removed entry not caught: %+v", c)
	}
	// An unknown format version is reported, not trusted.
	odd := *r
	odd.Entries = append([]Entry{}, r.Entries...)
	odd.Entries[0].V = "v0"
	if c := odd.Verify(); c.OK || c.BadSeq != 1 || !strings.Contains(c.Message, "unknown format") {
		t.Fatalf("unknown version: %+v", c)
	}
}

func TestInvoiceNumberUsedOnceWhateverTheTyping(t *testing.T) {
	r := New()
	record(t, r, sale(t, "SI-0012", "2026-12-05", Senior, "Buyer A", "1", "100"), dec5)
	if _, err := r.RecordSale(sale(t, "si 0012", "2026-12-05", Senior, "Buyer B", "2", "100"), rules, ph, dec5); err == nil {
		t.Fatal("the same invoice typed differently was accepted twice")
	}
	// A correction may keep the invoice number of the entry it supersedes.
	fix := sale(t, "SI-0012", "2026-12-05", Senior, "Buyer A Corrected", "1", "100")
	fix.Supersedes = 1
	record(t, r, fix, dec6)
	// A voided invoice number is not issued again.
	record(t, r, sale(t, "SI-0013", "2026-12-05", Senior, "Buyer C", "3", "100"), dec6)
	if _, err := r.VoidSale(3, "sale cancelled", dec6); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RecordSale(sale(t, "SI0013", "2026-12-06", Senior, "Buyer D", "4", "100"), rules, ph, dec6); err == nil {
		t.Fatal("a voided invoice number was reused")
	}
}

func TestCorrectionsAndVoids(t *testing.T) {
	r := New()
	record(t, r, sale(t, "SI-1", "2026-12-05", Senior, "Buyer A", "1", "100"), dec5)
	if _, err := r.VoidSale(1, "  ", dec5); err == nil {
		t.Fatal("a void without a reason was accepted")
	}
	fix := sale(t, "SI-1", "2026-12-05", Senior, "Buyer A", "1", "200")
	fix.Supersedes = 1
	record(t, r, fix, dec6)
	again := fix
	if _, err := r.RecordSale(again, rules, ph, dec6); err == nil || !strings.Contains(err.Error(), "already superseded") {
		t.Fatalf("superseding twice: %v", err)
	}
	if _, err := r.VoidSale(1, "x", dec6); err == nil {
		t.Fatal("voided a superseded entry")
	}
	bad := fix
	bad.Supersedes = 9
	if _, err := r.RecordSale(bad, rules, ph, dec6); err == nil {
		t.Fatal("superseded an entry that does not exist")
	}
	st := r.Statuses()
	if st[1].State != "superseded" || st[1].By != 2 || st[2].State != "effective" {
		t.Fatalf("statuses %+v", st)
	}
	if len(r.Effective()) != 1 || r.Effective()[0].Seq != 2 {
		t.Fatal("only the correction should count")
	}
	// The original stays on the register, unchanged.
	if r.Entries[0].Sale.Gross != 10000 {
		t.Fatal("the original entry was changed")
	}
}

func TestScheduleCountsOnlyWhatIsDeductible(t *testing.T) {
	r := New()
	record(t, r, sale(t, "SI-1", "2026-12-05", Senior, "A", "1", "1120"), dec5) // disc 200
	record(t, r, sale(t, "SI-2", "2026-12-05", PWD, "B", "2", "1120"), dec5)    // disc 200
	record(t, r, sale(t, "SI-3", "2026-12-05", Senior, "C", "3", "1120"), dec5) // voided below
	if _, err := r.VoidSale(3, "returned", dec6); err != nil {
		t.Fatal(err)
	}
	fix := sale(t, "SI-1", "2026-12-05", Senior, "A", "1", "560") // corrects 1: disc 100
	fix.Supersedes = 1
	record(t, r, fix, dec6)
	// A promo line and a supplier-shared line.
	in := SaleInput{InvoiceNo: "SI-4", InvoiceDate: "2026-12-06", Category: Senior, BuyerName: "D", IDType: "osca", IDNumber: "4",
		Lines: []LineInput{
			{Generic: "Promo item", Qty: "1", UnitPrice: "1120", PromoUnitPrice: "700"},
			{Generic: "Shared item", Qty: "1", UnitPrice: "1120", SupplierSharePct: "50"},
		}}
	s4, err := Compute(in, rules, "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	record(t, r, s4, dec6)

	dec := r.BuildSchedule(2026).Months[11]
	if dec.Month != "2026-12" {
		t.Fatal(dec.Month)
	}
	// SC: entry 4 (100) + entry 6 shared line (200, supplier 100). PWD: 200.
	if dec.SC.Discount != 30000 || dec.SC.Supplier != 10000 || dec.SC.Deduction != 20000 || dec.SC.Sales != 2 || dec.SC.PromoLines != 1 {
		t.Fatalf("SC %+v", dec.SC)
	}
	if dec.PWD.Discount != 20000 || dec.PWD.Deduction != 20000 || dec.PWD.Sales != 1 {
		t.Fatalf("PWD %+v", dec.PWD)
	}
	if dec.All.Deduction != 40000 || dec.Withdrawn != 2 {
		t.Fatalf("All %+v withdrawn %d", dec.All, dec.Withdrawn)
	}
	sch := r.BuildSchedule(2026)
	if len(sch.Months) != 12 || sch.Year12.All.Deduction != 40000 || sch.Months[0].All.Sales != 0 {
		t.Fatalf("year %+v", sch.Year12)
	}
	if r.BuildSchedule(2025).Year12.All.Sales != 0 {
		t.Fatal("2025 should be empty")
	}
}

// Trap 16: a correction recorded late gives the same totals as one recorded in order.
func TestReplayOrderDoesNotChangeTotals(t *testing.T) {
	inOrder := New()
	record(t, inOrder, sale(t, "SI-1", "2026-12-05", Senior, "A", "1", "1120"), dec5)
	fix := sale(t, "SI-1", "2026-12-05", Senior, "A", "1", "2240")
	fix.Supersedes = 1
	record(t, inOrder, fix, dec5)
	record(t, inOrder, sale(t, "SI-2", "2026-12-06", PWD, "B", "2", "560"), dec6)

	late := New()
	record(t, late, sale(t, "SI-1", "2026-12-05", Senior, "A", "1", "1120"), dec5)
	record(t, late, sale(t, "SI-2", "2026-12-06", PWD, "B", "2", "560"), dec6)
	fix.Supersedes = 1
	record(t, late, fix, jan3) // recorded after December closed

	a, b := inOrder.BuildSchedule(2026).Months[11], late.BuildSchedule(2026).Months[11]
	if a.All != b.All || a.SC != b.SC || a.PWD != b.PWD {
		t.Fatalf("in order %+v\nlate %+v", a.All, b.All)
	}
	if a.Late != 0 || b.Late != 1 {
		t.Fatalf("late counts %d %d: the late correction must be flagged", a.Late, b.Late)
	}
}

// Trap 15: a sale keeps the rules it was worked out under.
func TestRuleChangeDoesNotRestatePastSales(t *testing.T) {
	r := New()
	record(t, r, sale(t, "SI-1", "2026-12-05", Senior, "A", "1", "1120"), dec5)
	before := r.BuildSchedule(2026).Year12
	r.Settings.Rules.DiscountBP = 2500
	r.Settings.Rules.VATRegistered = false
	if after := r.BuildSchedule(2026).Year12; after != before {
		t.Fatal("changing the settings restated a past sale")
	}
	slip := Slip(r.Entries[0], r.Statuses()[1], false)
	if !strings.Contains(slip, "VAT 12% out first, then 20% off") {
		t.Fatalf("slip lost its own rules:\n%s", slip)
	}
}

func TestLookalikes(t *testing.T) {
	r := New()
	record(t, r, sale(t, "SI-1", "2026-12-05", Senior, "Juan Dela Cruz", "OSCA 123-45", "100"), dec5)
	w := r.Lookalikes(sale(t, "SI-2", "2026-12-05", Senior, "Juana Cruz", "osca12345", "100"))
	if len(w) != 1 || !strings.Contains(w[0], "Juan Dela Cruz") {
		t.Fatalf("same ID, other name: %v", w)
	}
	w = r.Lookalikes(sale(t, "SI-2", "2026-12-05", Senior, "juan  dela-cruz", "999", "100"))
	if len(w) != 1 || !strings.Contains(w[0], "OSCA 123-45") {
		t.Fatalf("same name, other ID: %v", w)
	}
	if w := r.Lookalikes(sale(t, "SI-2", "2026-12-05", Senior, "Juan Dela Cruz", "OSCA-12345", "100")); len(w) != 0 {
		t.Fatalf("same person typed two ways should not warn: %v", w)
	}
	if w := r.Lookalikes(sale(t, "SI-2", "2026-12-05", PWD, "Juan Dela Cruz", "OSCA12345", "100")); len(w) == 0 {
		t.Fatal("same ID under the other category should warn")
	}
}

func TestSlipAndBooklet(t *testing.T) {
	r := New()
	e := record(t, r, sale(t, "SI-1", "2026-12-05", Senior, "Made Up Buyer", "1", "1,120.00"), dec5)
	slip := Slip(e, r.Statuses()[1], false)
	for _, want := range []string{"NOT AN INVOICE", "NOT A BIR E-INVOICE", "1,120.00", "-120.00", "-200.00", "800.00", "Invoice no. SI-1", "own working"} {
		if !strings.Contains(slip, want) {
			t.Errorf("slip lacks %q:\n%s", want, slip)
		}
	}
	if strings.Contains(Slip(e, r.Statuses()[1], true), "E-INVOICE") {
		t.Error("an operator with a permit should not see the e-invoice warning")
	}
	if _, err := r.VoidSale(1, "wrong buyer", dec6); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(Slip(e, r.Statuses()[1], false), "VOIDED BY ENTRY 2") {
		t.Error("a voided sale's slip must say so")
	}
	lines := BookletLines(e)
	if len(lines) != 1 || !strings.Contains(lines[0], "discount ₱200.00") || !strings.Contains(lines[0], "Made Up Buyer") {
		t.Fatalf("booklet %v", lines)
	}
}

func TestRegisterCSV(t *testing.T) {
	r := New()
	record(t, r, sale(t, "SI-1", "2026-12-05", Senior, "=HYPERLINK(1)", "1", "1120"), dec5)
	record(t, r, sale(t, "SI-2", "2026-11-30", PWD, "B", "2", "1120"), dec5)
	record(t, r, sale(t, "SI-3", "2026-12-06", PWD, "C", "3", "1120"), dec6)
	if _, err := r.VoidSale(3, "x", dec6); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	n, err := WriteRegisterCSV(&buf, r, "2026-12-01", "2026-12-31")
	if err != nil || n != 1 {
		t.Fatalf("rows %d err %v", n, err)
	}
	cr := csv.NewReader(&buf)
	cr.FieldsPerRecord = -1
	recs, err := cr.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(recs[0][0], "own working layout") || recs[1][0] != "entry" || len(recs) != 3 {
		t.Fatalf("csv %v", recs)
	}
	row := recs[2]
	if row[5] != "'=HYPERLINK(1)" || row[19] != "200.00" || row[22] != "200.00" || row[23] != "800.00" {
		t.Fatalf("row %v", row)
	}
}

// Review: the slip put "Dr" before the name as typed, so "Dr. Ana Cruz"
// printed as "Dr Dr. Ana Cruz" on the paper the buyer takes away.
func TestSlipPrintsDoctorAsTyped(t *testing.T) {
	rules := DefaultSettings().Rules
	e := Entry{Seq: 1, Sale: &Sale{Category: Senior, Doctor: "Dr. Ana Cruz", DoctorPRC: "0001", RxDate: "2026-12-01"}, Pharmacy: &Pharmacy{}, Rules: &rules}
	slip := Slip(e, Status{State: "effective"}, false)
	if strings.Contains(slip, "Dr Dr.") || !strings.Contains(slip, "prescribed by Dr. Ana Cruz, PRC 0001") {
		t.Fatalf("doctor line wrong:\n%s", slip)
	}
}
