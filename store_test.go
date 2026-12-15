package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/artisan-payment-wage-ledger/internal/ledger"
)

func TestOpenStoreLeavesNothingBehindWhenNothingIsSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	store.Read(func(r *ledger.Register) {
		if len(r.Entries) != 0 || r.NextSeq != 1 {
			t.Fatalf("a fresh register is not empty: %d entries, next line %d", len(r.Entries), r.NextSeq)
		}
	})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("opening the register created the file; looking at a register should leave nothing behind")
	}
}

func TestStoreSavesWithOwnerOnlyPermissionsAndReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(r *ledger.Register) error {
		if _, err := r.PutArtisan(ledger.Artisan{Code: "LX-04", Name: "Lakshmi", Active: true}); err != nil {
			return err
		}
		_, err := r.Append(ledger.Entry{Artisan: "LX-04", Kind: ledger.PieceCredit,
			On: ledger.MustParseDate("2026-03-18"), Item: "cotton saree", Unit: ledger.PerPiece,
			Rate: 180000, Qty: 2000, Days: 9}, ledger.MustParseDate("2026-03-18"))
		return err
	}); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// The file holds what people were paid. Nobody else on the machine reads it.
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("the data file is mode %o, want 0600", mode)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(r *ledger.Register) {
		if len(r.Entries) != 1 {
			t.Fatalf("%d lines after reloading, want 1", len(r.Entries))
		}
		if r.Entries[0].Amount != 360000 {
			t.Fatalf("the amount reloaded as %d, want 360000 — not a float", r.Entries[0].Amount)
		}
		if r.NextSeq != 2 {
			t.Fatalf("NextSeq reloaded as %d", r.NextSeq)
		}
	})
}

func TestStoreDoesNotSaveARejectedLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Write(func(r *ledger.Register) error {
		_, err := r.PutArtisan(ledger.Artisan{Code: "LX-04", Name: "Lakshmi", Active: true})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	err = store.Write(func(r *ledger.Register) error {
		_, err := r.Append(ledger.Entry{Artisan: "LX-04", Kind: ledger.Advance,
			On: ledger.MustParseDate("2030-01-01"), Amount: 100}, ledger.MustParseDate("2026-03-18"))
		return err
	})
	if err == nil {
		t.Fatal("a line dated in 2030 was accepted")
	}
	store.Read(func(r *ledger.Register) {
		if len(r.Entries) != 0 {
			t.Fatal("a rejected line was left in memory")
		}
	})
}

func TestOpenStoreRefusesAFileThatIsNotTheRegister(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	if err := os.WriteFile(path, []byte("this is not JSON"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a file that is not the register was loaded as one")
	}
}

func TestOpenStoreRefusesAFloatAmountInAHandEditedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	raw := `{"settings":{"currency":"INR"},"artisans":[{"code":"LX-04","name":"Lakshmi","active":true}],
	"entries":[{"seq":1,"artisan":"LX-04","kind":"advance","on":"2026-03-03","amount":2000.50}],"nextSeq":2}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	// Loading it and rounding would be worse than refusing: the register would
	// then disagree with the slip the artisan holds and nobody would know.
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a float amount in the data file was loaded")
	}
}
