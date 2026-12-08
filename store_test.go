package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/upi-gcash-statement-categorizer/internal/categorize"
)

func TestOpenStoreStartsFreshAndWritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("opening the store created the data file before anything was saved")
	}
	store.Read(func(b *categorize.Book) {
		if len(b.Categories) == 0 || len(b.Rules) == 0 {
			t.Error("a fresh book has no chart of accounts or no starter rules")
		}
	})
}

func TestWriteIsAtomicAndOwnerOnly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(b *categorize.Book) error {
		return b.PutCategory("", categorize.Category{Name: "Tea and Snacks", Kind: categorize.Expense})
	}); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("the data file is mode %o, want 600: it holds somebody's bank statement", mode)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("the directory holds %d files, want only the data file (a temporary file was left behind)", len(entries))
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(b *categorize.Book) {
		if _, ok := b.KindOf("Tea and Snacks"); !ok {
			t.Error("the head did not survive a reopen")
		}
	})
}

// A failed edit must leave both the file and memory as they were.
func TestFailedWriteChangesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(b *categorize.Book) error {
		return b.PutCategory("", categorize.Category{Name: "Nonsense", Kind: categorize.Kind("asset")})
	}); err == nil {
		t.Fatal("an invalid head was accepted")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a rejected edit still wrote the data file")
	}
	store.Read(func(b *categorize.Book) {
		if _, ok := b.KindOf("Nonsense"); ok {
			t.Error("a rejected edit still changed memory")
		}
	})
}

func TestOpenStoreRefusesRubbishAndRepairsAFile(t *testing.T) {
	dir := t.TempDir()
	broken := filepath.Join(dir, "broken.json")
	if err := os.WriteFile(broken, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(broken); err == nil {
		t.Error("a data file that is not JSON was opened without complaint")
	}

	// A hand-edited file with an out-of-range setting and no derived fields
	// is repaired on load rather than refused, and the rows are categorised
	// again from the rules.
	raw, err := json.Marshal(map[string]any{
		"settings": map[string]any{"fuzzyPercent": 999},
		"transactions": []map[string]any{{
			"id": 3, "date": "2026-01-12", "description": "NEFT DR RENT JANUARY",
			"direction": "out", "amount": 1500000,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	hand := filepath.Join(dir, "hand.json")
	if err := os.WriteFile(hand, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(hand)
	if err != nil {
		t.Fatal(err)
	}
	store.Read(func(b *categorize.Book) {
		if b.Settings.FuzzyPercent != categorize.DefaultFuzzyPercent {
			t.Errorf("threshold = %d, want the default", b.Settings.FuzzyPercent)
		}
		if len(b.Transactions) != 1 || b.Transactions[0].Category != "Rent" {
			t.Errorf("the row was not categorised on load: %+v", b.Transactions)
		}
	})
}
