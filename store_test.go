package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/senior-pwd-medicine-discount-till/internal/medtill"
)

// Trap 23: a damaged file must never open as an empty register.
func TestDamagedDataFileIsRefused(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"empty.json":   "",
		"cut-off.json": `{"settings":{"rules":{"vatBP":1200`,
		"garbage.json": "not json",
		// Review: these opened as an empty register whose chain "checked out".
		"object.json":   "{}",
		"null.json":     "null",
		"settings.json": `{"settings":{}}`,
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s opened without complaint", name)
		}
	}
	// A missing file is a new register, and nothing is written until a save.
	path := filepath.Join(dir, "new.json")
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("opening created the file")
	}
	s.Read(func(r *medtill.Register) {
		if !r.Settings.Rules.BookletPWD || r.Settings.Rules.DiscountBP != 2000 {
			t.Fatal("defaults missing")
		}
	})
}

// A failed write leaves memory and disk as they were.
func TestFailedWriteChangesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	s, _ := OpenStore(path)
	if err := s.Write(func(r *medtill.Register) error { r.Settings.Pharmacy = "A"; return nil }); err != nil {
		t.Fatal(err)
	}
	err := s.Write(func(r *medtill.Register) error {
		r.Settings.Pharmacy = "B"
		return os.ErrInvalid
	})
	if err == nil {
		t.Fatal("expected the error back")
	}
	s.Read(func(r *medtill.Register) {
		if r.Settings.Pharmacy != "A" {
			t.Fatal("memory changed on a failed write")
		}
	})
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"pharmacy": "A"`) {
		t.Fatal("disk changed on a failed write")
	}
}
