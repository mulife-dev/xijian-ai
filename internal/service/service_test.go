package service

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/mulife-dev/xijian-ai/internal/ledger"
	"github.com/mulife-dev/xijian-ai/internal/nlu"
	"github.com/mulife-dev/xijian-ai/internal/store"
)

func TestValidatePreviewCommitIdempotencyAndScopeStale(t *testing.T) {
	ctx := context.Background()
	ds, err := store.OpenDualStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer ds.Close()
	ml := ledger.NewMockAdapter()
	svc := &CommitService{Store: ds, Ledger: ml}

	d := nlu.NewInboundDraft("DRF-1", "SPU-01", "黑色", "PO-1001")
	d.Deltas["黑色|alpha|M"] = 2

	// Precheck creates zero remote history entries.
	prevHist, _ := ml.ListHistory(ctx, "prod")
	pv, err := svc.ValidatePreview(ctx, "prod", "S1", "W1", d)
	if err != nil {
		t.Fatal(err)
	}
	afterPreviewHist, _ := ml.ListHistory(ctx, "prod")
	if len(afterPreviewHist) != len(prevHist) {
		t.Fatalf("validate-preview must not write remote docs")
	}

	// Mutating draft must cause ERR_SCOPE_STALE when reusing old token.
	dModified := d
	dModified.DraftRev++
	dModified.Deltas = map[string]int64{"黑色|alpha|M": 3}
	if _, err := svc.CommitInbound(ctx, "prod", "S1", "W1", "idem-stale", pv.ConfirmToken, "owner", dModified, false); err == nil {
		t.Fatalf("expected ERR_SCOPE_STALE")
	} else {
		var be *ledger.BizError
		if !errors.As(err, &be) || be.Code != ledger.ErrScopeStale {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	// 409 conflict leaves outbox in NEED_RECOVERY for retry.
	if _, err := svc.CommitInbound(ctx, "prod", "S1", "W1", "idem-409", pv.ConfirmToken, "owner", d, true); err == nil {
		t.Fatalf("expected 409 conflict")
	}
	ob409, _ := ds.GetOutbox("prod", "idem-409")
	if ob409 == nil || ob409.Status != "NEED_RECOVERY" {
		t.Fatalf("expected NEED_RECOVERY, got %+v", ob409)
	}

	// Valid commit succeeds and replay with same idempotency key does NOT create duplicate batch.
	d.ConfirmToken = pv.ConfirmToken
	res1, err := svc.CommitInbound(ctx, "prod", "S1", "W1", "idem-ok", pv.ConfirmToken, "owner", d, false)
	if err != nil || res1.TotalQty != 2 {
		t.Fatalf("commit failed: %+v err=%v", res1, err)
	}
	histAfter1, _ := ml.ListHistory(ctx, "prod")
	res2, err := svc.CommitInbound(ctx, "prod", "S1", "W1", "idem-ok", pv.ConfirmToken, "owner", d, false)
	if err != nil || res2.BatchNo != res1.BatchNo {
		t.Fatalf("idempotent replay mismatch: %+v vs %+v err=%v", res1, res2, err)
	}
	histAfter2, _ := ml.ListHistory(ctx, "prod")
	if len(histAfter2) != len(histAfter1) {
		t.Fatalf("idempotent replay must not duplicate remote batch")
	}
}

func TestMediaBridgeDedupAndGC(t *testing.T) {
	dir := t.TempDir()
	mb := NewMediaBridge(dir)
	sha, p, err := mb.SaveTemp("image/jpeg", []byte("fake-jpeg"), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := mb.SaveTemp("application/pdf", []byte("pdf"), false); err == nil {
		t.Fatalf("pdf must be rejected when allowPDF=false")
	}
	ref1, reused1 := mb.BindManagedRef("SPU-01", sha)
	ref2, reused2 := mb.BindManagedRef("SPU-01", sha)
	if reused1 || !reused2 || ref1 != ref2 || ref1[:6] != "bound_" {
		t.Fatalf("dedup failed: %s %v / %s %v", ref1, reused1, ref2, reused2)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("temp file should be cleaned after bind")
	}

	_, orphanPath, err := mb.SaveTemp("image/png", []byte("orphan"), false)
	if err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-8 * 24 * time.Hour)
	_ = os.Chtimes(orphanPath, oldTime, oldTime)
	removed, err := mb.CleanupOrphans(time.Now(), 7*24*time.Hour)
	if err != nil || removed != 1 {
		t.Fatalf("expected 1 orphan cleaned, got %d err=%v", removed, err)
	}
}
