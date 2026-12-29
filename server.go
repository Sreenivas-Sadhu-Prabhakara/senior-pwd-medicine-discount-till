package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/senior-pwd-medicine-discount-till/internal/medtill"
)

const maxBodyBytes = 1 << 20 // 1 MiB: a sale is a few kilobytes

// Server wires the local web interface and the JSON API over one Store. Every
// figure is worked out here, in Go; the page only draws the answers.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time
}

// NewServer builds the router. now is the clock, injectable for tests.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: now}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/slip", s.handleSlip)
	s.mux.HandleFunc("GET /api/schedule", s.handleSchedule)
	s.mux.HandleFunc("GET /api/register.csv", s.handleCSV)
	s.mux.HandleFunc("GET /api/verify", s.handleVerify)
	s.mux.HandleFunc("POST /api/preview", s.handlePreview)
	s.mux.HandleFunc("POST /api/sale", s.handleSale)
	s.mux.HandleFunc("POST /api/void", s.handleVoid)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	// A page from another site open in the same browser cannot send a JSON
	// content type to this loopback address without a CORS preflight, which is
	// never granted; so requiring it stops cross-site writes to the register.
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
			writeError(w, http.StatusUnsupportedMediaType, errors.New("send JSON"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

type entryView struct {
	medtill.Entry
	Status medtill.Status `json:"status"`
	// LateDays is how many days after the invoice date the sale was recorded.
	LateDays int `json:"lateDays"`
}

type stateResponse struct {
	Today         string                                `json:"today"`
	DataFile      string                                `json:"dataFile"`
	Settings      medtill.Settings                      `json:"settings"`
	RulesChanged  []string                              `json:"rulesChanged"`
	IDTypes       map[medtill.Category][]medtill.IDType `json:"idTypes"`
	TaxpayerSizes []medtill.IDType                      `json:"taxpayerSizes"`
	Chain         medtill.ChainCheck                    `json:"chain"`
	Entries       []entryView                           `json:"entries"`
	Sources       map[string]string                     `json:"sources"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today: medtill.Today(s.now()), DataFile: s.store.Path(), IDTypes: medtill.IDTypes,
		TaxpayerSizes: medtill.TaxpayerSizes, Entries: []entryView{},
		Sources: map[string]string{
			"rr52017": medtill.SourceRR52017, "ra9994": medtill.SourceRA9994, "ra10754": medtill.SourceRA10754,
			"rr72026": medtill.SourceRR72026, "nostack": medtill.SourceNoStack, "booklet": medtill.SourceBooklet,
			"vatexempt": medtill.SourceVATExempt, "guide": medtill.SourceGuide,
		},
	}
	s.store.Read(func(reg *medtill.Register) {
		out.Settings = reg.Settings
		out.RulesChanged = reg.Settings.Rules.Changed()
		out.Chain = reg.Verify()
		st := reg.Statuses()
		// shortcut: the whole register goes to the page on every load; fine for a
		// counter's few thousand sales a year, page it if a file grows past that.
		for _, e := range reg.Entries {
			v := entryView{Entry: e, Status: st[e.Seq]}
			if e.Sale != nil {
				v.LateDays = daysBetween(e.Sale.InvoiceDate, e.RecordedDate())
			}
			out.Entries = append(out.Entries, v)
		}
	})
	if out.RulesChanged == nil {
		out.RulesChanged = []string{}
	}
	writeJSON(w, http.StatusOK, out)
}

func daysBetween(from, to string) int {
	a, err1 := time.Parse("2006-01-02", from)
	b, err2 := time.Parse("2006-01-02", to)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(b.Sub(a).Hours() / 24)
}

type previewResponse struct {
	Sale     medtill.Sale  `json:"sale"`
	Warnings []string      `json:"warnings"`
	Rules    medtill.Rules `json:"rules"`
}

// compute validates and works out a sale under the current settings.
func (s *Server) compute(in medtill.SaleInput, reg *medtill.Register) (previewResponse, error) {
	sale, err := medtill.Compute(in, reg.Settings.Rules, medtill.Today(s.now()))
	if err != nil {
		return previewResponse{}, err
	}
	out := previewResponse{Sale: sale, Rules: reg.Settings.Rules, Warnings: reg.Lookalikes(sale)}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	return out, nil
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	var in medtill.SaleInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out previewResponse
	var err error
	s.store.Read(func(reg *medtill.Register) { out, err = s.compute(in, reg) })
	// A half-typed form is the normal state of a preview, not a failed request:
	// answer 200 with the list of what is still missing.
	var ie *medtill.InputError
	if errors.As(err, &ie) {
		writeJSON(w, http.StatusOK, map[string]any{"problems": ie.Problems})
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type slipResponse struct {
	Entry    medtill.Entry  `json:"entry"`
	Status   medtill.Status `json:"status"`
	Slip     string         `json:"slip"`
	Booklet  []string       `json:"booklet"`
	Warnings []string       `json:"warnings"`
}

func (s *Server) handleSale(w http.ResponseWriter, r *http.Request) {
	var in medtill.SaleInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out slipResponse
	err := s.store.Write(func(reg *medtill.Register) error {
		p, err := s.compute(in, reg)
		if err != nil {
			return err
		}
		e, err := reg.RecordSale(p.Sale, reg.Settings.Rules, medtill.PharmacyOf(reg.Settings), s.now())
		if err != nil {
			return err
		}
		out = s.slip(reg, e)
		out.Warnings = p.Warnings
		return nil
	})
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) slip(reg *medtill.Register, e medtill.Entry) slipResponse {
	st := reg.Statuses()[e.Seq]
	b := medtill.BookletLines(e)
	if b == nil {
		b = []string{}
	}
	return slipResponse{Entry: e, Status: st, Slip: medtill.Slip(e, st, reg.Settings.EInvoicePermit), Booklet: b, Warnings: []string{}}
}

func (s *Server) handleSlip(w http.ResponseWriter, r *http.Request) {
	seq, err := strconv.Atoi(r.URL.Query().Get("seq"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not an entry number", r.URL.Query().Get("seq")))
		return
	}
	var out slipResponse
	found := false
	s.store.Read(func(reg *medtill.Register) {
		e, ok := reg.Find(seq)
		if ok && e.Kind == "sale" {
			found = true
			out = s.slip(reg, e)
		}
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("entry %d is not a sale on this register", seq))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type voidRequest struct {
	Target int    `json:"target"`
	Reason string `json:"reason"`
}

func (s *Server) handleVoid(w http.ResponseWriter, r *http.Request) {
	var in voidRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var e medtill.Entry
	if err := s.store.Write(func(reg *medtill.Register) error {
		var err error
		e, err = reg.VoidSale(in.Target, in.Reason, s.now())
		return err
	}); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func yearParam(r *http.Request, now time.Time) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("year"))
	if raw == "" {
		return now.In(medtill.PHT).Year(), nil
	}
	y, err := strconv.Atoi(raw)
	if err != nil || y < 2010 || y > 2200 {
		return 0, fmt.Errorf("%q is not a year from 2010", raw)
	}
	return y, nil
}

func (s *Server) handleSchedule(w http.ResponseWriter, r *http.Request) {
	year, err := yearParam(r, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out medtill.Schedule
	s.store.Read(func(reg *medtill.Register) { out = reg.BuildSchedule(year) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCSV(w http.ResponseWriter, r *http.Request) {
	year, err := yearParam(r, s.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	from, to, name := fmt.Sprintf("%04d-01-01", year), fmt.Sprintf("%04d-12-31", year), fmt.Sprintf("sc-pwd-register-%04d.csv", year)
	if raw := strings.TrimSpace(r.URL.Query().Get("month")); raw != "" {
		m, err := strconv.Atoi(raw)
		if err != nil || m < 1 || m > 12 {
			writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a month from 1 to 12", raw))
			return
		}
		from, to = fmt.Sprintf("%04d-%02d-01", year, m), fmt.Sprintf("%04d-%02d-31", year, m)
		name = fmt.Sprintf("sc-pwd-register-%04d-%02d.csv", year, m)
	}
	// The file name carries the period only, never a buyer's name or ID.
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	s.store.Read(func(reg *medtill.Register) { _, _ = medtill.WriteRegisterCSV(w, reg, from, to) })
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	var out medtill.ChainCheck
	s.store.Read(func(reg *medtill.Register) { out = reg.Verify() })
	writeJSON(w, http.StatusOK, out)
}

type settingsRequest struct {
	Pharmacy       string `json:"pharmacy"`
	TIN            string `json:"tin"`
	Address        string `json:"address"`
	Pharmacist     string `json:"pharmacist"`
	PRCLicence     string `json:"prcLicence"`
	TaxpayerSize   string `json:"taxpayerSize"`
	EInvoicePermit bool   `json:"eInvoicePermit"`
	VATRegistered  bool   `json:"vatRegistered"`
	VATPct         string `json:"vatPct"`
	DiscountPct    string `json:"discountPct"`
	BookletSC      bool   `json:"bookletSC"`
	BookletPWD     bool   `json:"bookletPWD"`
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	vat, err := medtill.ParsePercent(in.VATPct)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("VAT rate: %w", err))
		return
	}
	disc, err := medtill.ParsePercent(in.DiscountPct)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("discount rate: %w", err))
		return
	}
	next := medtill.Settings{
		Pharmacy: strings.TrimSpace(in.Pharmacy), TIN: strings.TrimSpace(in.TIN), Address: strings.TrimSpace(in.Address),
		Pharmacist: strings.TrimSpace(in.Pharmacist), PRCLicence: strings.TrimSpace(in.PRCLicence),
		TaxpayerSize: in.TaxpayerSize, EInvoicePermit: in.EInvoicePermit,
		Rules: medtill.Rules{VATRegistered: in.VATRegistered, VATBP: vat, DiscountBP: disc, BookletSC: in.BookletSC, BookletPWD: in.BookletPWD},
	}
	if err := medtill.ValidateSettings(next); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *medtill.Register) error { reg.Settings = next; return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

// statusFor tells a refusal of what was typed (400) from a failure to save (500),
// so a disk error never reads as a typing mistake.
func statusFor(err error) int {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) || strings.Contains(err.Error(), "could not") {
		return http.StatusInternalServerError
	}
	return http.StatusBadRequest
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	body := map[string]any{"error": err.Error()}
	var ie *medtill.InputError
	if errors.As(err, &ie) {
		body["problems"] = ie.Problems
	}
	writeJSON(w, status, body)
}
