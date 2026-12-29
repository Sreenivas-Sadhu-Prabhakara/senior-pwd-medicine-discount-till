package medtill

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// EntryVersion tags the canonical form an entry is hashed under. A later
// version adds fields under a new tag; old entries keep hashing under theirs.
const EntryVersion = "msme698-entry-v1"

// PHT is Philippine time. The Philippines keeps no daylight saving, so a fixed
// offset is exact and needs no time-zone database.
var PHT = time.FixedZone("PHT", 8*3600)

// Today is the pharmacy's calendar date at the instant given.
func Today(now time.Time) string { return now.In(PHT).Format("2006-01-02") }

// Pharmacy is the part of the settings printed on a slip, copied into each sale
// so a later change of pharmacist does not rewrite an old slip.
type Pharmacy struct {
	Pharmacy   string `json:"pharmacy"`
	TIN        string `json:"tin"`
	Address    string `json:"address"`
	Pharmacist string `json:"pharmacist"`
	PRCLicence string `json:"prcLicence"`
}

// PharmacyOf takes the printed details out of the settings.
func PharmacyOf(s Settings) Pharmacy {
	return Pharmacy{s.Pharmacy, s.TIN, s.Address, s.Pharmacist, s.PRCLicence}
}

// Entry is one line of the append-only register: a sale, or the voiding of an
// earlier sale. There is no edit and no delete. A correction is a new sale that
// names the entry it supersedes. Each entry carries the hash of the one before
// it, so a change to any recorded entry breaks the chain at that entry.
type Entry struct {
	V          string    `json:"v"`
	Seq        int       `json:"seq"`
	Kind       string    `json:"kind"` // "sale" or "void"
	RecordedAt string    `json:"recordedAt"`
	Sale       *Sale     `json:"sale,omitempty"`
	Rules      *Rules    `json:"rules,omitempty"`
	Pharmacy   *Pharmacy `json:"pharmacy,omitempty"`
	Target     int       `json:"target,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	Prev       string    `json:"prev"`
	Hash       string    `json:"hash"`
}

// Register is everything the tool keeps: the settings and the entries.
type Register struct {
	Settings Settings `json:"settings"`
	Entries  []Entry  `json:"entries"`
}

// New is an empty register on the default settings.
func New() *Register { return &Register{Settings: DefaultSettings(), Entries: []Entry{}} }

// Normalise fills what an older or hand-made file leaves out.
func (r *Register) Normalise() {
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	if r.Settings.Rules.VATBP == 0 && r.Settings.Rules.DiscountBP == 0 {
		r.Settings.Rules = DefaultSettings().Rules
	}
}

func hashEntry(e Entry) (string, error) {
	if e.V != EntryVersion {
		return "", fmt.Errorf("entry %d is in an unknown format %q", e.Seq, e.V)
	}
	e.Hash = ""
	body, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(append([]byte(e.Prev+"\n"), body...))
	return hex.EncodeToString(sum[:]), nil
}

// ChainCheck is the result of re-walking the hash chain.
type ChainCheck struct {
	OK      bool   `json:"ok"`
	Entries int    `json:"entries"`
	BadSeq  int    `json:"badSeq,omitempty"`
	Message string `json:"message"`
}

// Verify re-walks the chain from the first entry and names the first entry
// whose number, link or content does not match.
func (r *Register) Verify() ChainCheck {
	prev := ""
	for i, e := range r.Entries {
		bad := func(msg string) ChainCheck {
			return ChainCheck{Entries: len(r.Entries), BadSeq: i + 1, Message: fmt.Sprintf("entry %d: %s. The register has been changed outside this tool from that entry on: restore your backup copy of the data file", i+1, msg)}
		}
		if e.Seq != i+1 {
			return bad(fmt.Sprintf("numbered %d where %d was expected (an entry was removed or reordered)", e.Seq, i+1))
		}
		if e.Prev != prev {
			return bad("does not link to the entry before it")
		}
		h, err := hashEntry(e)
		if err != nil {
			return bad(err.Error())
		}
		if h != e.Hash {
			return bad("its content no longer matches its hash")
		}
		prev = e.Hash
	}
	return ChainCheck{OK: true, Entries: len(r.Entries), Message: fmt.Sprintf("all %d entries check out", len(r.Entries))}
}

func (r *Register) append(e Entry, now time.Time) (Entry, error) {
	e.V = EntryVersion
	e.Seq = len(r.Entries) + 1
	e.RecordedAt = now.In(PHT).Format(time.RFC3339)
	if n := len(r.Entries); n > 0 {
		e.Prev = r.Entries[n-1].Hash
	}
	h, err := hashEntry(e)
	if err != nil {
		return Entry{}, err
	}
	e.Hash = h
	r.Entries = append(r.Entries, e)
	return e, nil
}

// Status of a sale entry, derived by reading every entry — never stored.
type Status struct {
	State string `json:"state"`        // "effective", "voided", "superseded"
	By    int    `json:"by,omitempty"` // the entry that voided or superseded it
}

// Statuses works out, for every sale, whether it still counts. It depends only
// on which entry references which, not on the order they were recorded in.
func (r *Register) Statuses() map[int]Status {
	out := map[int]Status{}
	for _, e := range r.Entries {
		if e.Kind == "sale" {
			if _, set := out[e.Seq]; !set {
				out[e.Seq] = Status{State: "effective"}
			}
		}
	}
	for _, e := range r.Entries {
		switch {
		case e.Kind == "void":
			out[e.Target] = Status{State: "voided", By: e.Seq}
		case e.Kind == "sale" && e.Sale != nil && e.Sale.Supersedes > 0:
			out[e.Sale.Supersedes] = Status{State: "superseded", By: e.Seq}
		}
	}
	return out
}

func (r *Register) find(seq int) (Entry, bool) {
	if seq < 1 || seq > len(r.Entries) {
		return Entry{}, false
	}
	return r.Entries[seq-1], true
}

// Find returns entry seq.
func (r *Register) Find(seq int) (Entry, bool) { return r.find(seq) }

// Effective lists the sales that count, in recording order.
func (r *Register) Effective() []Entry {
	st := r.Statuses()
	var out []Entry
	for _, e := range r.Entries {
		if e.Kind == "sale" && st[e.Seq].State == "effective" {
			out = append(out, e)
		}
	}
	return out
}

// RecordSale appends a worked-out sale with the rules and pharmacy details it
// was worked out under. A sale that supersedes another must name an entry that
// still counts. An invoice number already used by a sale that counts, or by a
// voided one, is refused: a cancelled invoice number is not issued again.
func (r *Register) RecordSale(s Sale, rules Rules, ph Pharmacy, now time.Time) (Entry, error) {
	st := r.Statuses()
	if s.Supersedes != 0 {
		target, ok := r.find(s.Supersedes)
		if !ok || target.Kind != "sale" {
			return Entry{}, fmt.Errorf("entry %d is not a sale on this register", s.Supersedes)
		}
		if cur := st[s.Supersedes]; cur.State != "effective" {
			return Entry{}, fmt.Errorf("entry %d was already %s by entry %d: correct that one instead", s.Supersedes, cur.State, cur.By)
		}
	}
	key := Key(s.InvoiceNo)
	for _, e := range r.Entries {
		if e.Kind != "sale" || e.Seq == s.Supersedes || Key(e.Sale.InvoiceNo) != key {
			continue
		}
		if state := st[e.Seq].State; state == "effective" || state == "voided" {
			return Entry{}, fmt.Errorf("invoice %s is already on the register as entry %d (%s, typed %q): an invoice number is used once. To correct that sale, use Correct on entry %d", s.InvoiceNo, e.Seq, state, e.Sale.InvoiceNo, e.Seq)
		}
	}
	return r.append(Entry{Kind: "sale", Sale: &s, Rules: &rules, Pharmacy: &ph}, now)
}

// VoidSale appends the voiding of a sale that was not made, or was cancelled.
func (r *Register) VoidSale(target int, reason string, now time.Time) (Entry, error) {
	reason = clean(reason)
	if reason == "" {
		return Entry{}, errors.New("say why the sale is voided: the reason stays on the register")
	}
	if len([]rune(reason)) > 300 {
		return Entry{}, errors.New("the reason is longer than 300 characters")
	}
	e, ok := r.find(target)
	if !ok || e.Kind != "sale" {
		return Entry{}, fmt.Errorf("entry %d is not a sale on this register", target)
	}
	if cur := r.Statuses()[target]; cur.State != "effective" {
		return Entry{}, fmt.Errorf("entry %d was already %s by entry %d", target, cur.State, cur.By)
	}
	return r.append(Entry{Kind: "void", Target: target, Reason: reason}, now)
}

// Lookalikes warns when a buyer's ID number was used before under a different
// name, or the same name was used with a different ID number. Either is a typing
// slip or a borrowed card, and both would split one buyer into two.
func (r *Register) Lookalikes(s Sale) []string {
	var out []string
	seen := map[string]bool{}
	id, name := Key(s.IDNumber), Key(s.BuyerName)
	for _, e := range r.Effective() {
		if e.Seq == s.Supersedes {
			continue
		}
		o := e.Sale
		var w string
		switch {
		case Key(o.IDNumber) == id && Key(o.BuyerName) != name:
			w = fmt.Sprintf("ID %s was recorded before under the name %q (entry %d, invoice %s)", o.IDNumber, o.BuyerName, e.Seq, o.InvoiceNo)
		case Key(o.BuyerName) == name && Key(o.IDNumber) != id && o.Category == s.Category:
			w = fmt.Sprintf("%s was recorded before with ID number %s (entry %d, invoice %s)", o.BuyerName, o.IDNumber, e.Seq, o.InvoiceNo)
		case Key(o.IDNumber) == id && o.Category != s.Category:
			w = fmt.Sprintf("ID %s was recorded before as %s (entry %d): one person gets one 20%% per purchase", o.IDNumber, o.Category, e.Seq)
		}
		if w != "" && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

// RecordedDate is the calendar day (PHT) an entry was recorded on.
func (e Entry) RecordedDate() string {
	if t, err := time.Parse(time.RFC3339, e.RecordedAt); err == nil {
		return t.In(PHT).Format("2006-01-02")
	}
	return strings.SplitN(e.RecordedAt, "T", 2)[0]
}
