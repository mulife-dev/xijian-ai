package ledger

import (
	"context"
	"errors"
	"testing"
)

func TestMockAdapterInvariants(t *testing.T) {
	ctx := context.Background()
	m := NewMockAdapter()

	// 1. purchaseOrder.confirm ONLY increases purchaseInTransit, never onHandGood.
	beforeCells, _ := m.GetMatrix(ctx, "prod", "S1", "W1", "SPU-01")
	var beforeM InventoryCell
	for _, c := range beforeCells {
		if c.Color == "黑色" && c.SizeRaw == "M" {
			beforeM = c
		}
	}
	if _, err := m.ConfirmPurchaseOrder(ctx, "prod", "PO-1002"); err != nil {
		t.Fatal(err)
	}
	afterCells, _ := m.GetMatrix(ctx, "prod", "S1", "W1", "SPU-01")
	for _, c := range afterCells {
		if c.Color == "黑色" && c.SizeRaw == "M" {
			if c.OnHandGood != beforeM.OnHandGood || c.PurchaseInTransit != beforeM.PurchaseInTransit+12 {
				t.Fatalf("PO confirm violated in-transit invariant: before=%+v after=%+v", beforeM, c)
			}
		}
	}

	// 2. Batch > 50 lines blocked with ERR_BATCH_LIMIT_EXCEEDED.
	bigLines := make([]InboundLineInput, 51)
	for i := range bigLines {
		bigLines[i] = InboundLineInput{Color: "黑色", SizeSystem: "alpha", SizeRaw: "M", Qty: 1}
	}
	if _, err := m.CommitInbound(ctx, InboundCommitRequest{BookMode: "prod", StoreID: "S1", WarehouseID: "W1", SpuID: "SPU-01", Lines: bigLines}); err == nil {
		t.Fatalf("expected ERR_BATCH_LIMIT_EXCEEDED")
	} else {
		var be *BizError
		if !errors.As(err, &be) || be.Code != ErrBatchLimitExceeded {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	// 3. Sales confirm reserves without deducting onHandGood; dispatch deducts and emits printSnapshot.
	res1, err := m.CommitSales(ctx, SalesCommitRequest{
		BookMode: "prod", StoreID: "S1", WarehouseID: "W1", PartyID: "PTY-01",
		Items: []SalesLineInput{{SpuID: "SPU-01", Color: "黑色", SizeSystem: "alpha", SizeRaw: "S", Qty: 1}},
	})
	if err != nil || res1.PrintSnapshot != nil || res1.Dispatched {
		t.Fatalf("reserve-only must not issue printSnapshot: %+v err=%v", res1, err)
	}
	res2, err := m.CommitSales(ctx, SalesCommitRequest{
		BookMode: "prod", StoreID: "S1", WarehouseID: "W1", PartyID: "PTY-01", DispatchNow: true,
		Items: []SalesLineInput{{SpuID: "SPU-01", Color: "黑色", SizeSystem: "alpha", SizeRaw: "S", Qty: 1}},
	})
	if err != nil || res2.PrintSnapshot == nil || !res2.Dispatched {
		t.Fatalf("dispatch-now must issue printSnapshot: %+v err=%v", res2, err)
	}

	// 4. Negative stock strict block.
	if _, err := m.CommitSales(ctx, SalesCommitRequest{
		BookMode: "prod", StoreID: "S1", WarehouseID: "W1", PartyID: "PTY-02", AllowNegativeStock: false,
		Items: []SalesLineInput{{SpuID: "SPU-01", Color: "黑色", SizeSystem: "alpha", SizeRaw: "XS", Qty: 5}},
	}); err == nil {
		t.Fatalf("expected ERR_NEGATIVE_STOCK_BLOCKED")
	}

	// 5. Barcode keeps leading zeros.
	st, err := m.ChangeBarcode(ctx, "prod", "SPU-01", "00099988")
	if err != nil || st.Barcode != "00099988" {
		t.Fatalf("barcode leading zero lost: %+v err=%v", st, err)
	}

	// 6. Red-ink reversal appends negative row and blocks double reversal.
	v, err := m.ReverseVoucher(ctx, "prod", "收-1008")
	if err != nil || v.AmountCents != -50000 || !v.IsReversal {
		t.Fatalf("reversal failed: %+v err=%v", v, err)
	}
	if _, err := m.ReverseVoucher(ctx, "prod", "收-1008"); err == nil {
		t.Fatalf("expected double reversal rejection")
	}

	// 7. Demo reset does not touch prod.
	_, _ = m.CommitInbound(ctx, InboundCommitRequest{BookMode: "demo", StoreID: "S1", WarehouseID: "W1", SpuID: "SPU-01", Lines: []InboundLineInput{{Color: "黑色", SizeSystem: "alpha", SizeRaw: "M", Qty: 10}}})
	_ = m.ResetDemo(ctx)
	demoCells, _ := m.GetMatrix(ctx, "demo", "S1", "W1", "SPU-01")
	for _, c := range demoCells {
		if c.Color == "黑色" && c.SizeRaw == "M" && c.OnHandGood != 4 {
			t.Fatalf("demo reset did not restore seed stock: %+v", c)
		}
	}
	prodStyle, _ := m.ListStyles(ctx, "prod", "盘扣")
	if prodStyle[0].Barcode != "00099988" {
		t.Fatalf("prod must remain untouched by ResetDemo")
	}
}
