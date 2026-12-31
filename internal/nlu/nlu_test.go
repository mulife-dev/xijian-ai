package nlu

import "testing"

func TestMoneyIntegerCents(t *testing.T) {
	cases := []struct {
		in   string
		want int64
		fmt  string
	}{
		{"19.9", 1990, "¥19.90"},
		{"¥1,234.05", 123405, "¥1,234.05"},
		{"180", 18000, "¥180.00"},
		{"-300", -30000, "-¥300.00"},
	}
	for _, tc := range cases {
		got, err := ParseYuanToCents(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ParseYuanToCents(%q) = %d, %v; want %d", tc.in, got, err, tc.want)
		}
		if f := FormatCents(got); f != tc.fmt {
			t.Fatalf("FormatCents(%d) = %q; want %q", got, f, tc.fmt)
		}
	}
}

func TestSizeSystemIsolationAndNLU(t *testing.T) {
	sys1, raw1 := NormalizeSize("42")
	sys2, raw2 := NormalizeSize("EU 42")
	sys3, raw3 := NormalizeSize("1米75斜杠88A")
	sys4, raw4 := NormalizeSize("均码")
	sys5, raw5 := NormalizeSize("AO")
	if sys1 != "cn_num" || raw1 != "42" || sys2 != "eu" || raw2 != "EU 42" ||
		sys3 != "height_bust" || raw3 != "175/88A" || sys4 != "free" || raw4 != "均码" || sys5 != "custom" || raw5 != "AO" {
		t.Fatalf("unexpected size normalization")
	}

	r1 := ParseLocalNLU("黑 M 两件 L 三件", ParseContext{})
	if len(r1.Ops) != 2 || r1.Ops[0].Color != "黑色" || r1.Ops[1].Color != "黑色" || *r1.Ops[0].Delta != 2 || *r1.Ops[1].Delta != 3 {
		t.Fatalf("color inheritance failed: %+v", r1)
	}
	r2 := ParseLocalNLU("XL 改为 1", ParseContext{Color: "黑色"})
	if r2.Ops[0].Op != "SET_SKU_QTY" || *r2.Ops[0].Qty != 1 {
		t.Fatalf("set verb failed: %+v", r2)
	}
	r3 := ParseLocalNLU("进两件黑的", ParseContext{})
	if r3.Ops[0].Op != "SET_UNALLOCATED_QTY" || r3.Ops[0].Color != "黑色" || r3.Ops[0].QtyDelta != 2 {
		t.Fatalf("unallocated rule failed: %+v", r3)
	}
	r4 := ParseLocalNLU("不是 M 是 L 加 2 件", ParseContext{Color: "黑色"})
	if len(r4.Ops) != 2 || r4.Ops[0].SizeRaw != "M" || *r4.Ops[0].Delta != -2 || r4.Ops[1].SizeRaw != "L" || *r4.Ops[1].Delta != 2 {
		t.Fatalf("correction rule failed: %+v", r4)
	}
	r5 := ParseLocalNLU("180 块 3 件", ParseContext{})
	if r5.Ops[0].Op != "ASK_CLARIFY" || r5.Ops[0].Field != "unit_price_vs_total" {
		t.Fatalf("ambiguous price must clarify: %+v", r5)
	}
	r6 := ParseLocalNLU("一手", ParseContext{})
	if r6.Ops[0].Op != "ASK_CLARIFY" || r6.Ops[0].Field != "bundle_sizes" {
		t.Fatalf("bundle phrase must clarify: %+v", r6)
	}
}

func TestVersionFenceAndUndoRedoLimit(t *testing.T) {
	d := NewInboundDraft("DRF-1", "SPU-01", "黑色", "PO-1001")
	d.FSM = "AWAITING_CONFIRM"
	d.ConfirmToken = "ctok-1"

	if res := ApplyWithFence(d, PatchEnvelope{DraftID: "OTHER", BaseRev: 1}); res.Applied || res.Reason != "STALE_DRAFT_ID" {
		t.Fatalf("cross-draft patch must be rejected")
	}
	r1 := ApplyWithFence(d, PatchEnvelope{DraftID: "DRF-1", BaseRev: 1, Ops: []DraftPatch{{Op: "SET_SKU_QTY", Color: "黑色", SizeSystem: "alpha", SizeRaw: "M", Qty: i64p(2)}}})
	if !r1.Applied || r1.Draft.DraftRev != 2 || r1.Draft.ConfirmToken != "" || r1.Draft.FSM != "DRAFT_EDITING" {
		t.Fatalf("expected mutation to bump rev and void confirm token: %+v", r1.Draft)
	}
	if stale := ApplyWithFence(r1.Draft, PatchEnvelope{DraftID: "DRF-1", BaseRev: 1, Ops: []DraftPatch{{Op: "SET_SKU_QTY", Color: "黑色", SizeSystem: "alpha", SizeRaw: "M", Qty: i64p(99)}}}); stale.Applied || stale.Reason != "STALE_BASE_REV" {
		t.Fatalf("stale base_rev must be blocked")
	}

	cur := r1.Draft
	for i := int64(1); i <= 12; i++ {
		cur = ApplyWithFence(cur, PatchEnvelope{DraftID: "DRF-1", BaseRev: cur.DraftRev, Ops: []DraftPatch{{Op: "SET_SKU_QTY", Color: "黑色", SizeSystem: "alpha", SizeRaw: "M", Qty: i64p(i + 10)}}}).Draft
	}
	if len(cur.UndoStack) != MaxUndoSteps {
		t.Fatalf("expected undo stack capped at %d, got %d", MaxUndoSteps, len(cur.UndoStack))
	}
	u, ok := Undo(cur)
	if !ok || u.Deltas["黑色|alpha|M"] != 21 {
		t.Fatalf("undo failed: %+v ok=%v", u.Deltas, ok)
	}
	rd, ok := Redo(u)
	if !ok || rd.Deltas["黑色|alpha|M"] != 22 {
		t.Fatalf("redo failed: %+v ok=%v", rd.Deltas, ok)
	}
}
