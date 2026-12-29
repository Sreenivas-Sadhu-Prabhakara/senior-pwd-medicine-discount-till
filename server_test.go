package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/senior-pwd-medicine-discount-till/internal/medtill"
)

var clock = time.Date(2026, 12, 29, 15, 30, 0, 0, medtill.PHT)

func newTestServer(t *testing.T, path string) *httptest.Server {
	t.Helper()
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("ok")}}
	srv := httptest.NewServer(NewServer(store, ui, func() time.Time { return clock }))
	t.Cleanup(srv.Close)
	return srv
}

func call(t *testing.T, srv *httptest.Server, method, path string, body any) (int, map[string]any, string) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = strings.NewReader(string(raw))
	}
	req, _ := http.NewRequest(method, srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out, string(raw) + "\n" + res.Header.Get("Content-Disposition")
}

func pwdSale(invoice string) medtill.SaleInput {
	return medtill.SaleInput{
		InvoiceNo: invoice, InvoiceDate: "2026-12-29", Category: medtill.PWD, BuyerName: "Made Up Buyer",
		IDType: "pwd", IDNumber: "RR-0000-000-0000000", Booklet: true,
		Doctor: "Made-Up Doctor", DoctorPRC: "0000000", RxDate: "2026-12-28",
		Lines: []medtill.LineInput{{Generic: "Metformin", Strength: "500 mg", Qty: "60", UnitPrice: "3.36", Rx: true}},
	}
}

func TestSaleFlowOverHTTP(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	srv := newTestServer(t, path)

	// 60 x 3.36 = 201.60 -> net 180.00, VAT 21.60, discount 36.00, due 144.00
	code, out, raw := call(t, srv, "POST", "/api/sale", pwdSale("SI-100"))
	if code != 200 {
		t.Fatalf("record: %d %s", code, raw)
	}
	sale := out["entry"].(map[string]any)["sale"].(map[string]any)
	if sale["due"].(float64) != 14400 || sale["discount"].(float64) != 3600 || sale["vat"].(float64) != 2160 {
		t.Fatalf("sale %v", sale)
	}
	if !strings.Contains(out["slip"].(string), "144.00") || len(out["booklet"].([]any)) != 1 {
		t.Fatalf("slip/booklet %v", out)
	}

	// The same invoice typed another way is refused.
	if code, _, raw := call(t, srv, "POST", "/api/sale", pwdSale("si 100")); code != 400 || !strings.Contains(raw, "already on the register") {
		t.Fatalf("duplicate: %d %s", code, raw)
	}
	// Without the booklet a PWD discount is refused, with the problem listed.
	nb := pwdSale("SI-101")
	nb.Booklet = false
	if code, out, _ := call(t, srv, "POST", "/api/preview", nb); code != 200 || len(out["problems"].([]any)) != 1 || out["sale"] != nil {
		t.Fatalf("no booklet: %d %v", code, out)
	}
	// Not JSON: refused before it reaches the register.
	req, _ := http.NewRequest("POST", srv.URL+"/api/sale", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "text/plain")
	res, _ := http.DefaultClient.Do(req)
	if res.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain write got %d", res.StatusCode)
	}

	call(t, srv, "POST", "/api/sale", pwdSale("SI-102"))
	if code, _, raw := call(t, srv, "POST", "/api/void", map[string]any{"target": 2, "reason": "returned unopened"}); code != 200 {
		t.Fatalf("void %s", raw)
	}

	code, sch, _ := call(t, srv, "GET", "/api/schedule?year=2026", nil)
	dec := sch["months"].([]any)[11].(map[string]any)
	if code != 200 || dec["pwd"].(map[string]any)["deduction"].(float64) != 3600 || dec["withdrawn"].(float64) != 1 {
		t.Fatalf("schedule %v", dec)
	}

	code, _, raw = call(t, srv, "GET", "/api/register.csv?year=2026&month=12", nil)
	if code != 200 || strings.Count(raw, "SI-") != 1 || !strings.Contains(raw, `filename="sc-pwd-register-2026-12.csv"`) || strings.Contains(raw, "filename=\"Made") {
		t.Fatalf("csv %s", raw)
	}

	// Restart: the register is still there and its chain still checks out.
	srv.Close()
	again := newTestServer(t, path)
	code, st, _ := call(t, again, "GET", "/api/state", nil)
	if code != 200 || len(st["entries"].([]any)) != 3 || !st["chain"].(map[string]any)["ok"].(bool) {
		t.Fatalf("after restart %v", st["chain"])
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v, want 0600", info.Mode().Perm())
	}
}

func TestSettingsRefuseBadRatesAndKeepPastSales(t *testing.T) {
	srv := newTestServer(t, filepath.Join(t.TempDir(), "data.json"))
	call(t, srv, "POST", "/api/sale", pwdSale("SI-1"))
	good := map[string]any{"pharmacy": "Made-Up Botika", "vatRegistered": false, "vatPct": "12", "discountPct": "20", "bookletPWD": true}
	if code, _, raw := call(t, srv, "PUT", "/api/settings", good); code != 200 {
		t.Fatalf("settings %s", raw)
	}
	bad := map[string]any{"vatPct": "12", "discountPct": "0.2"}
	if code, _, _ := call(t, srv, "PUT", "/api/settings", bad); code != 400 {
		t.Fatal("a 0.2% discount was accepted")
	}
	_, out, _ := call(t, srv, "GET", "/api/slip?seq=1", nil)
	if !strings.Contains(out["slip"].(string), "VAT 12% out first") {
		t.Fatal("the old slip was restated under the new settings")
	}
	if code, _, _ := call(t, srv, "GET", "/api/slip?seq=9", nil); code != 404 {
		t.Fatal("missing slip")
	}
}
