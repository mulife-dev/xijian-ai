package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDualStorePhysicalIsolationAndResetDemo(t *testing.T) {
	dir := t.TempDir()
	ds, err := OpenDualStore(dir)
	if err != nil {
		t.Fatalf("OpenDualStore failed: %v", err)
	}
	defer ds.Close()

	// Both physical SQLite files must exist separately
	for _, f := range []string{"prod_bff.db", "demo_bff.db"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatalf("expected %s to exist: %v", f, err)
		}
	}

	if err := ds.UpsertDraft("prod", DraftRecord{DraftID: "D-PROD", StoreID: "S1", WarehouseID: "W1", Role: "store-owner", Kind: "inbound", PayloadJSON: `{"x":1}`, DraftRev: 2}); err != nil {
		t.Fatal(err)
	}
	if err := ds.UpsertDraft("demo", DraftRecord{DraftID: "D-DEMO", StoreID: "S1", WarehouseID: "W1", Role: "store-owner", Kind: "inbound", PayloadJSON: `{"x":9}`, DraftRev: 5}); err != nil {
		t.Fatal(err)
	}
	if err := ds.ResetDemo(); err != nil {
		t.Fatal(err)
	}
	dDemo, err := ds.GetDraft("demo", "D-DEMO")
	if err != nil || dDemo != nil {
		t.Fatalf("demo draft should be cleared after ResetDemo, got %+v err=%v", dDemo, err)
	}
	dProd, err := ds.GetDraft("prod", "D-PROD")
	if err != nil || dProd == nil || dProd.DraftRev != 2 {
		t.Fatalf("prod draft must remain untouched after ResetDemo, got %+v err=%v", dProd, err)
	}
}

func TestArchiveExpiredDraftsAndOutboxAndCacheAndVectors(t *testing.T) {
	ds, err := OpenDualStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer ds.Close()

	now := time.Now()
	_ = ds.UpsertDraft("prod", DraftRecord{DraftID: "OLD", StoreID: "S1", WarehouseID: "W1", Role: "store-owner", Kind: "inbound", PayloadJSON: "{}", DraftRev: 1, ConfirmToken: "tok", UpdatedAt: now.Add(-8 * 24 * time.Hour).Unix()})
	_ = ds.UpsertDraft("prod", DraftRecord{DraftID: "NEW", StoreID: "S1", WarehouseID: "W1", Role: "store-owner", Kind: "inbound", PayloadJSON: "{}", DraftRev: 1, ConfirmToken: "tok", UpdatedAt: now.Unix()})
	n, err := ds.ArchiveExpiredDrafts("prod", now, 7*24*time.Hour)
	if err != nil || n != 1 {
		t.Fatalf("expected 1 archived draft, got %d err=%v", n, err)
	}
	oldRec, _ := ds.GetDraft("prod", "OLD")
	if !oldRec.Archived || oldRec.ConfirmToken != "" {
		t.Fatalf("old draft must be archived with empty confirm_token: %+v", oldRec)
	}

	_ = ds.SaveOutbox("prod", OutboxRecord{IdempotencyKey: "k1", DraftID: "NEW", Status: "COMMITTING"})
	ob, _ := ds.GetOutbox("prod", "k1")
	if ob == nil || ob.Status != "COMMITTING" {
		t.Fatalf("unexpected outbox: %+v", ob)
	}

	_ = ds.SetMediaCache("prod", "abcsha", "mock-vlm", `{"diff":"ok"}`)
	res, hit, _ := ds.GetMediaCache("prod", "abcsha")
	if !hit || res != `{"diff":"ok"}` {
		t.Fatalf("expected media cache hit")
	}

	_ = ds.UpsertImageVector("prod", ImageVector{SpuID: "SPU-01", EvidenceID: "EV-1", SHA256: "s1", ProviderID: "p1", ModelVersion: "v1", Dim: 4, VectorJSON: "[1,0,0,0]", Status: "active"})
	need, _ := ds.NeedsReindex("prod", "p1", "v1", 4)
	if need {
		t.Fatalf("matching model should not need reindex")
	}
	need2, _ := ds.NeedsReindex("prod", "p2", "v2", 8)
	if !need2 {
		t.Fatalf("changed model/dim must trigger reindex")
	}
}
