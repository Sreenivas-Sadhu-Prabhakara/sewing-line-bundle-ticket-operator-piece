package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/sewing-line-bundle-ticket-operator-piece/internal/bundles"
)

func TestStoreRoundTripsTheRegisterAndKeepsItPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "piece-rate-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("opening the store created a file before anything was saved")
	}

	now := time.Date(2026, time.December, 1, 8, 0, 0, 0, time.UTC)
	var saved bundles.Entry
	if err := store.Write(func(r *bundles.Register) error {
		if err := r.LoadExample(bundles.MustParseDate("2026-12-01"), now); err != nil {
			return err
		}
		result, err := r.Scan(bundles.ScanRequest{
			Ticket: "LOT-1001-M-01", OpCode: "SHJ", Operator: "OP-01",
			ShiftDate: bundles.MustParseDate("2026-12-01"),
		}, now)
		saved = result.Pays
		return err
	}); err != nil {
		t.Fatalf("write: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	// The file holds people's names and people's wages.
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("the data file is mode %o, want 600", perm)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	reopened.Read(func(r *bundles.Register) {
		entry, ok := r.Entry(saved.ID)
		if !ok {
			t.Fatalf("entry #%d did not survive the round trip", saved.ID)
		}
		if entry.Pieces != saved.Pieces || entry.Rate != saved.Rate {
			t.Errorf("entry came back as %+v, want %+v", entry, saved)
		}
		if !entry.RecordedAt.Equal(saved.RecordedAt) {
			t.Errorf("recorded at %s, want %s", entry.RecordedAt, saved.RecordedAt)
		}
		if entry.ShiftDate.String() != "2026-12-01" {
			t.Errorf("shift date came back as %q", entry.ShiftDate)
		}
		total, _, _, err := r.OperatorEarnings("OP-01", bundles.Date{}, bundles.Date{})
		if err != nil {
			t.Fatalf("earnings: %v", err)
		}
		// 24 pieces at 37.5 paise = 900.
		if total != 900 {
			t.Errorf("earnings after reload = %d paise, want 900", total)
		}
	})

	// No temporary file is left behind.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 {
		t.Errorf("%d files in the data directory, want 1", len(entries))
	}
}

func TestStoreRefusesAFileThatIsNotTheRegister(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, []byte("this is not JSON"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a data file that is not the register was loaded as an empty one, which would look like a register somebody had emptied")
	}
}

func TestAFailedWriteLeavesTheRegisterAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	now := time.Date(2026, time.December, 1, 8, 0, 0, 0, time.UTC)
	if err := store.Write(func(r *bundles.Register) error {
		return r.LoadExample(bundles.MustParseDate("2026-12-01"), now)
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	before := 0
	store.Read(func(r *bundles.Register) { before = len(r.Entries) })

	err = store.Write(func(r *bundles.Register) error {
		_, err := r.Scan(bundles.ScanRequest{Ticket: "NOPE", OpCode: "SHJ", Operator: "OP-01", ShiftDate: bundles.MustParseDate("2026-12-01")}, now)
		return err
	})
	if err == nil {
		t.Fatal("a scan against a ticket that does not exist was accepted")
	}
	store.Read(func(r *bundles.Register) {
		if len(r.Entries) != before {
			t.Errorf("a refused write changed the register from %d entries to %d", before, len(r.Entries))
		}
	})
}
