package ledger

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

type bookState struct {
	styles      []Style
	stock       map[string]*InventoryCell
	parties     []Party
	pos         []PurchaseOrder
	pendingPol  []PendingPriceLine
	shipments   []Shipment
	afterSales  []AfterSalesOrder
	vouchers    []PaymentVoucher
	history     []HistoryEntry
	openBatches int
	lockedDate  string
	seenOps     map[string]*InboundCommitResult
	seq         int
}

func cellKey(storeID, whID, spuID, color, sys, sizeRaw string) string {
	return storeID + "|" + whID + "|" + spuID + "|" + color + "|" + sys + "|" + sizeRaw
}

func recomputeCell(c *InventoryCell) {
	if c.OnHandGood >= c.ReservedQty {
		c.AvailableQty = c.OnHandGood - c.ReservedQty
		c.NegativeDebtQty = 0
	} else {
		c.AvailableQty = 0
		c.NegativeDebtQty = c.ReservedQty - c.OnHandGood
	}
	if c.PendingShipQty > c.ReservedQty {
		c.PendingShipQty = c.ReservedQty
	}
}

func seedBook(isDemo bool) *bookState {
	p := ""
	if isDemo {
		p = "演-"
	}
	b := &bookState{
		styles: []Style{
			{ID: "SPU-01", Code: "001", Name: "立领单盘扣连衣裙", Aliases: []string{"盘扣黑裙"}, Barcode: "00123456", Category: "连衣裙", Supplier: "杭州素屿", Tag: "金色单盘扣", Diff: "领口金色单盘扣 · 无开衩", Supply: "素屿供过 · 当前有货", Status: "active", CostPriceCents: 11800, RetailPriceCents: 29900, WholesalePriceCents: 16800, Colors: []string{"黑色", "米白", "藏青"}, Sizes: []StyleSize{{SizeSystem: "alpha", SizeRaw: "XS", IsNew: true}, {SizeSystem: "alpha", SizeRaw: "S"}, {SizeSystem: "alpha", SizeRaw: "M"}, {SizeSystem: "alpha", SizeRaw: "L"}, {SizeSystem: "alpha", SizeRaw: "XL"}}},
			{ID: "SPU-02", Code: "002", Name: "V领侧开衩黑裙", Aliases: []string{"开衩黑裙"}, Barcode: "00123457", Category: "连衣裙", Supplier: "广州玖月", Tag: "V领高开衩", Diff: "V领无扣 · 右侧高开衩", Supply: "玖月供过 · 断码", Status: "active", CostPriceCents: 12600, RetailPriceCents: 31900, WholesalePriceCents: 17900, Colors: []string{"黑色", "米白"}, Sizes: []StyleSize{{SizeSystem: "alpha", SizeRaw: "S"}, {SizeSystem: "alpha", SizeRaw: "M"}, {SizeSystem: "alpha", SizeRaw: "L"}, {SizeSystem: "alpha", SizeRaw: "XL"}}},
			{ID: "SPU-03", Code: "003", Name: "奶白羊毛开衫", Aliases: []string{"奶白开衫"}, Barcode: "00208811", Category: "针织", Supplier: "杭州素屿", Tag: "贝母扣", Status: "active", CostPriceCents: 8900, RetailPriceCents: 22900, WholesalePriceCents: 12500, Colors: []string{"米白", "黑色"}, Sizes: []StyleSize{{SizeSystem: "alpha", SizeRaw: "S"}, {SizeSystem: "alpha", SizeRaw: "M"}, {SizeSystem: "alpha", SizeRaw: "L"}, {SizeSystem: "free", SizeRaw: "均码"}}},
			{ID: "SPU-04", Code: "004", Name: "雾霾蓝直筒牛仔裤", Aliases: []string{"直筒牛"}, Barcode: "00309912", Category: "裤装", Supplier: "新塘蓝织", Tag: "高腰直筒", MixedSize: true, Status: "active", CostPriceCents: 6500, RetailPriceCents: 17900, WholesalePriceCents: 9800, Colors: []string{"雾霾蓝"}, Sizes: []StyleSize{{SizeSystem: "cn_num", SizeRaw: "40"}, {SizeSystem: "cn_num", SizeRaw: "42"}, {SizeSystem: "eu", SizeRaw: "EU 42"}, {SizeSystem: "eu", SizeRaw: "EU 44"}}},
			{ID: "SPU-05", Code: "005", Name: "焦糖双排扣风衣", Aliases: []string{"焦糖风衣"}, Barcode: "00412008", Category: "外套", Supplier: "广州玖月", Tag: "系带收腰", Status: "active", CostPriceCents: 19500, RetailPriceCents: 49900, WholesalePriceCents: 27900, Colors: []string{"焦糖", "黑色"}, Sizes: []StyleSize{{SizeSystem: "height_bust", SizeRaw: "165/84A"}, {SizeSystem: "height_bust", SizeRaw: "170/88A"}, {SizeSystem: "height_bust", SizeRaw: "175/92A"}, {SizeSystem: "alpha", SizeRaw: "XL"}}},
		},
		stock: map[string]*InventoryCell{},
		parties: []Party{
			{ID: "PTY-01", Name: "王姐（王丽华）", Tail: "8812", Phone: "13800008812", PriceTier: "wholesale_single", TierLabel: "批发", ARCents: 128000, OpenOrder: "待发单 SO-1002（3 件）", Status: "active"},
			{ID: "PTY-02", Name: "王小芳（王姐）", Tail: "3049", Phone: "13900003049", PriceTier: "retail", TierLabel: "零售", Status: "active"},
			{ID: "PTY-03", Name: "杭州素屿", Tail: "6601", Phone: "13700006601", PriceTier: "supplier", TierLabel: "供货商", APCents: 245000, Status: "active"},
		},
		pos: []PurchaseOrder{
			{No: p + "PO-1002", Supplier: "杭州素屿", Qty: 12, Status: "draft", PricedCents: 141600},
			{No: p + "PO-1001", Supplier: "广州玖月", Qty: 8, Status: "confirmed", PricedCents: 100800},
		},
		pendingPol: []PendingPriceLine{
			{Key: "POL-1001", Style: "V领侧开衩黑裙", Qty: 8, Status: "pending", MovingAvgCostCents: 12000},
		},
		shipments: []Shipment{
			{ShpNo: p + "包-1001", SoNo: "SO-1002", Party: "王姐 · 8812", SpuID: "SPU-01", Color: "黑色", SizeSystem: "alpha", SizeRaw: "M", Qty: 1, Status: "picking"},
		},
		afterSales: []AfterSalesOrder{
			{AsNo: p + "退-1001", SoNo: "SO-1001", Type: "return_goods", GoodsStatus: "awaiting_return", FinanceStatus: "unsettled", Qty: 1, SpuID: "SPU-01", Color: "黑色", SizeSystem: "alpha", SizeRaw: "L"},
		},
		vouchers: []PaymentVoucher{
			{No: p + "收-1008", Ref: "SO-1001", Direction: "in_receipt", Channel: "微信", AmountCents: 50000, Status: "confirmed"},
		},
		history: []HistoryEntry{
			{No: p + "入-1001", Kind: "入库", Summary: "立领单盘扣连衣裙 · 6 件", AmountCents: 70800, Status: "已入库", Time: "09:42"},
			{No: p + "销-1002", Kind: "占货", Summary: "王姐（8812） · 待发货", AmountCents: 50400, Status: "待发货", Time: "10:18"},
		},
		openBatches: 1,
		seenOps:     map[string]*InboundCommitResult{},
		seq:         1002,
	}
	put := func(store, wh, spu, col, sys, sz string, good, res, transit int64, isNew bool) {
		c := &InventoryCell{
			StoreID: store, WarehouseID: wh, SpuID: spu, Color: col, SizeSystem: sys, SizeRaw: sz,
			OnHandGood: good, ReservedQty: res, PendingShipQty: res, PurchaseInTransit: transit, IsNewSku: isNew, Version: 1,
		}
		recomputeCell(c)
		b.stock[cellKey(store, wh, spu, col, sys, sz)] = c
	}
	put("S1", "W1", "SPU-01", "黑色", "alpha", "XS", 0, 0, 0, true)
	put("S1", "W1", "SPU-01", "黑色", "alpha", "S", 6, 1, 2, false)
	put("S1", "W1", "SPU-01", "黑色", "alpha", "M", 4, 2, 4, false)
	put("S1", "W1", "SPU-01", "黑色", "alpha", "L", 5, 1, 0, false)
	put("S1", "W1", "SPU-01", "黑色", "alpha", "XL", 2, 1, 3, false)
	put("S1", "W1", "SPU-01", "米白", "alpha", "S", 3, 0, 0, false)
	put("S1", "W1", "SPU-01", "米白", "alpha", "M", 5, 1, 0, false)
	put("S1", "W1", "SPU-01", "米白", "alpha", "L", 2, 0, 0, false)
	put("S1", "W1", "SPU-01", "米白", "alpha", "XL", 1, 0, 0, false)
	put("S1", "W1", "SPU-01", "藏青", "alpha", "S", 4, 0, 0, false)
	put("S1", "W1", "SPU-01", "藏青", "alpha", "M", 3, 0, 0, false)
	put("S1", "W1", "SPU-01", "藏青", "alpha", "L", 0, 1, 5, false)
	put("S1", "W1", "SPU-01", "藏青", "alpha", "XL", 2, 0, 0, false)
	put("S1", "W1", "SPU-04", "雾霾蓝", "cn_num", "40", 3, 0, 0, false)
	put("S1", "W1", "SPU-04", "雾霾蓝", "cn_num", "42", 5, 1, 0, false)
	put("S1", "W1", "SPU-04", "雾霾蓝", "eu", "EU 42", 2, 0, 0, false)
	put("S1", "W1", "SPU-04", "雾霾蓝", "eu", "EU 44", 1, 0, 0, false)
	put("S2", "W2", "SPU-01", "黑色", "alpha", "S", 2, 0, 0, false)
	put("S2", "W2", "SPU-01", "黑色", "alpha", "M", 1, 0, 0, false)
	put("S2", "W2", "SPU-01", "黑色", "alpha", "L", 3, 0, 0, false)
	put("S2", "W2", "SPU-01", "黑色", "alpha", "XL", 0, 0, 0, false)
	return b
}

// MockAdapter implements ClearLedger semantics with physically isolated prod/demo state.
type MockAdapter struct {
	mu   sync.Mutex
	prod *bookState
	demo *bookState
}

func NewMockAdapter() *MockAdapter {
	return &MockAdapter{prod: seedBook(false), demo: seedBook(true)}
}

func (m *MockAdapter) book(mode string) *bookState {
	if mode == "demo" {
		return m.demo
	}
	return m.prod
}

func (m *MockAdapter) SetLockedDate(mode, date string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.book(mode).lockedDate = date
}

func (m *MockAdapter) ResetDemo(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.demo = seedBook(true)
	return nil
}

func (m *MockAdapter) ListStores(_ context.Context, _ string) ([]StoreOption, error) {
	return []StoreOption{
		{
			StoreID:            "S1",
			StoreCode:          "S1",
			StoreName:          "春熙店",
			WarehouseID:        "W1",
			WarehouseCode:      "W1",
			WarehouseName:      "春熙主仓",
			AllowNegativeStock: false,
			IsDefault:          true,
		},
		{
			StoreID:            "S2",
			StoreCode:          "S2",
			StoreName:          "荷花池",
			WarehouseID:        "W2",
			WarehouseCode:      "W2",
			WarehouseName:      "荷花池仓",
			AllowNegativeStock: false,
		},
	}, nil
}

func (m *MockAdapter) ListStyles(_ context.Context, mode, q string) ([]Style, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	q = strings.TrimSpace(q)
	out := make([]Style, 0, len(b.styles))
	for _, s := range b.styles {
		if q != "" && !strings.Contains(s.Name, q) && !strings.Contains(strings.Join(s.Aliases, ","), q) && !strings.Contains(s.Code, q) {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}

func (m *MockAdapter) GetMatrix(_ context.Context, mode, storeID, whID, spuID string) ([]InventoryCell, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	var style *Style
	for i := range b.styles {
		if b.styles[i].ID == spuID {
			style = &b.styles[i]
			break
		}
	}
	if style == nil {
		return nil, NewBizError(ErrInvalidInput, "款式不存在", map[string]any{"spuId": spuID})
	}
	// Paginated matrix build avoids ClearLedger inspect-matrix 40-cell hard cap.
	var cells []InventoryCell
	for _, col := range style.Colors {
		for _, sz := range style.Sizes {
			k := cellKey(storeID, whID, spuID, col, sz.SizeSystem, sz.SizeRaw)
			if c, ok := b.stock[k]; ok {
				recomputeCell(c)
				cells = append(cells, *c)
			} else {
				cells = append(cells, InventoryCell{
					StoreID: storeID, WarehouseID: whID, SpuID: spuID,
					Color: col, SizeSystem: sz.SizeSystem, SizeRaw: sz.SizeRaw,
					IsNewSku: sz.IsNew, Version: 1,
				})
			}
		}
	}
	return cells, nil
}

func (m *MockAdapter) ListParties(_ context.Context, mode string) ([]Party, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	out := make([]Party, len(b.parties))
	copy(out, b.parties)
	return out, nil
}

func (m *MockAdapter) IsPeriodLocked(_ context.Context, mode, _, bizDate string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ld := m.book(mode).lockedDate
	return ld != "" && bizDate != "" && bizDate <= ld, nil
}

func (m *MockAdapter) CommitInbound(_ context.Context, req InboundCommitRequest) (*InboundCommitResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(req.BookMode)
	if req.OperationID != "" {
		if prev, ok := b.seenOps[req.OperationID]; ok {
			cp := *prev
			return &cp, nil
		}
	}
	today := time.Now().Format("2006-01-02")
	if b.lockedDate != "" && today <= b.lockedDate {
		return nil, NewBizError(ErrPeriodLocked, "账期已锁定，禁止入库过账", map[string]any{"lockBeforeDate": b.lockedDate})
	}
	if len(req.Lines) == 0 {
		return nil, NewBizError(ErrInvalidInput, "入库明细不能为空", nil)
	}
	if len(req.Lines) > 50 {
		return nil, NewBizError(ErrBatchLimitExceeded, "单批明细超过 50 行上限，请拆批提交", map[string]any{"lineCount": len(req.Lines), "limit": 50})
	}
	if req.Simulate409 {
		return nil, NewBizError(ErrVersionConflict, "远端库存版本已变更，请重新核对", nil)
	}

	var totalQty int64
	for _, l := range req.Lines {
		if l.Qty <= 0 {
			return nil, NewBizError(ErrInvalidInput, "分款数量必须为正整数", nil)
		}
		totalQty += l.Qty
	}
	prefix := ""
	if req.BookMode == "demo" {
		prefix = "演-"
	}
	b.seq++
	poNo := req.PORef
	createdPO := false
	if poNo == "" || poNo == "NEW_PO" {
		poNo = fmt.Sprintf("%sPO-%d", prefix, b.seq)
		b.pos = append([]PurchaseOrder{{No: poNo, Supplier: "现采", Qty: totalQty, Status: "confirmed"}}, b.pos...)
		createdPO = true
	}
	var styleCost int64
	styleName := req.SpuID
	for _, s := range b.styles {
		if s.ID == req.SpuID {
			styleCost = s.CostPriceCents
			styleName = s.Name
			break
		}
	}
	for _, l := range req.Lines {
		k := cellKey(req.StoreID, req.WarehouseID, req.SpuID, l.Color, l.SizeSystem, l.SizeRaw)
		c, ok := b.stock[k]
		if !ok {
			c = &InventoryCell{StoreID: req.StoreID, WarehouseID: req.WarehouseID, SpuID: req.SpuID, Color: l.Color, SizeSystem: l.SizeSystem, SizeRaw: l.SizeRaw, Version: 1}
			b.stock[k] = c
		}
		c.OnHandGood += l.Qty
		if c.PurchaseInTransit >= l.Qty {
			c.PurchaseInTransit -= l.Qty
		} else {
			c.PurchaseInTransit = 0
		}
		c.IsNewSku = false
		c.Version++
		recomputeCell(c)
	}
	batchNo := fmt.Sprintf("%s入-%d", prefix, b.seq)
	b.history = append([]HistoryEntry{{
		No: batchNo, Kind: "入库", Summary: fmt.Sprintf("%s · %d 件", styleName, totalQty),
		AmountCents: totalQty * styleCost, Status: "已入库", Time: "刚刚",
	}}, b.history...)
	res := &InboundCommitResult{BatchNo: batchNo, PONo: poNo, TotalQty: totalQty, CreatedPO: createdPO}
	if req.OperationID != "" {
		b.seenOps[req.OperationID] = res
	}
	cp := *res
	return &cp, nil
}

func (m *MockAdapter) CommitSales(_ context.Context, req SalesCommitRequest) (*SalesCommitResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(req.BookMode)
	if len(req.Items) == 0 {
		return nil, NewBizError(ErrInvalidInput, "订单明细不能为空", nil)
	}
	if len(req.Items) > 50 {
		return nil, NewBizError(ErrBatchLimitExceeded, "单批明细超过 50 行上限", nil)
	}
	var party *Party
	for i := range b.parties {
		if b.parties[i].ID == req.PartyID {
			party = &b.parties[i]
			break
		}
	}
	if party == nil {
		return nil, NewBizError(ErrInvalidInput, "请先选定客户", nil)
	}
	// Precheck stock before any mutation.
	for _, it := range req.Items {
		k := cellKey(req.StoreID, req.WarehouseID, it.SpuID, it.Color, it.SizeSystem, it.SizeRaw)
		var avail int64
		if c, ok := b.stock[k]; ok {
			recomputeCell(c)
			avail = c.AvailableQty
		}
		if it.Qty > avail && !req.AllowNegativeStock {
			return nil, NewBizError(ErrNegativeStockBlocked, fmt.Sprintf("%s %s 可用 %d 不足", it.Color, it.SizeRaw, avail), map[string]any{"availableQty": avail, "requiredQty": it.Qty})
		}
	}
	unit := int64(29900)
	if req.CallerCanWholesale && (party.PriceTier == "wholesale_single" || party.PriceTier == "wholesale_pack") {
		unit = 16800
	}
	var gross int64
	for _, it := range req.Items {
		gross += it.Qty * unit
		k := cellKey(req.StoreID, req.WarehouseID, it.SpuID, it.Color, it.SizeSystem, it.SizeRaw)
		c, ok := b.stock[k]
		if !ok {
			c = &InventoryCell{StoreID: req.StoreID, WarehouseID: req.WarehouseID, SpuID: it.SpuID, Color: it.Color, SizeSystem: it.SizeSystem, SizeRaw: it.SizeRaw, Version: 1}
			b.stock[k] = c
		}
		c.ReservedQty += it.Qty
		if req.DispatchNow {
			if c.ReservedQty >= it.Qty {
				c.ReservedQty -= it.Qty
			} else {
				c.ReservedQty = 0
			}
			if c.OnHandGood >= it.Qty {
				c.OnHandGood -= it.Qty
			} else {
				c.OnHandGood = 0
			}
		}
		c.PendingShipQty = c.ReservedQty
		c.Version++
		recomputeCell(c)
	}
	net := gross - req.DiscountCents
	if net < 0 {
		net = 0
	}
	prefix := ""
	if req.BookMode == "demo" {
		prefix = "演-"
	}
	b.seq++
	soNo := fmt.Sprintf("%sSO-%d", prefix, b.seq)
	res := &SalesCommitResult{SoNo: soNo, NetCents: net, Dispatched: req.DispatchNow}
	if req.DispatchNow {
		shpNo := fmt.Sprintf("%s包-%d", prefix, b.seq)
		res.ShpNo = shpNo
		res.PrintSnapshot = &PrintSnapshot{
			SnapshotNo: fmt.Sprintf("PRT-%d", b.seq),
			SoNo:       soNo, ShpNo: shpNo,
			Party: fmt.Sprintf("%s · %s", party.Name, party.Tail),
			Items: req.Items, UnitCents: unit, NetCents: net,
		}
		b.history = append([]HistoryEntry{{No: shpNo, Kind: "出库", Summary: party.Name + " · 已发货", AmountCents: net, Status: "已发货", Time: "刚刚"}}, b.history...)
	} else {
		shpNo := fmt.Sprintf("%s包-%d", prefix, b.seq)
		first := req.Items[0]
		b.shipments = append([]Shipment{{
			ShpNo: shpNo, SoNo: soNo, Party: fmt.Sprintf("%s · %s", party.Name, party.Tail),
			SpuID: first.SpuID, Color: first.Color, SizeSystem: first.SizeSystem, SizeRaw: first.SizeRaw, Qty: first.Qty, Status: "picking",
		}}, b.shipments...)
		b.history = append([]HistoryEntry{{No: soNo, Kind: "占货", Summary: party.Name + " · 待仓库发", AmountCents: net, Status: "待发货", Time: "刚刚"}}, b.history...)
	}
	return res, nil
}

func (m *MockAdapter) ListPurchaseOrders(_ context.Context, mode string) ([]PurchaseOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PurchaseOrder, len(m.book(mode).pos))
	copy(out, m.book(mode).pos)
	return out, nil
}

func (m *MockAdapter) ConfirmPurchaseOrder(_ context.Context, mode, poNo string) (*PurchaseOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	for i := range b.pos {
		if b.pos[i].No == poNo {
			if b.pos[i].Status != "draft" {
				return nil, NewBizError(ErrInvalidState, "仅草稿采购单可确认", nil)
			}
			// purchaseOrder.confirm ONLY increases purchaseInTransit, never onHandGood.
			b.pos[i].Status = "confirmed"
			k := cellKey("S1", "W1", "SPU-01", "黑色", "alpha", "M")
			if c, ok := b.stock[k]; ok {
				c.PurchaseInTransit += b.pos[i].Qty
			}
			cp := b.pos[i]
			return &cp, nil
		}
	}
	return nil, NewBizError(ErrInvalidInput, "采购单不存在", nil)
}

func (m *MockAdapter) ListPendingPriceLines(_ context.Context, mode string) ([]PendingPriceLine, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PendingPriceLine, len(m.book(mode).pendingPol))
	copy(out, m.book(mode).pendingPol)
	return out, nil
}

func (m *MockAdapter) PatchUnitPrice(_ context.Context, mode, lineKey string, unitPriceCents int64) (*PendingPriceLine, error) {
	if unitPriceCents <= 0 {
		return nil, NewBizError(ErrInvalidInput, "核定进价必须大于 0", nil)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	for i := range b.pendingPol {
		if b.pendingPol[i].Key == lineKey {
			// Strategy B: updates moving average & records period delta without rewriting historical sales.
			oldAvg := b.pendingPol[i].MovingAvgCostCents
			newPrice := unitPriceCents
			b.pendingPol[i].UnitPriceCents = &newPrice
			b.pendingPol[i].MovingAvgCostCents = (oldAvg + unitPriceCents) / 2
			b.pendingPol[i].AdjustmentDeltaCents = (unitPriceCents - oldAvg) * b.pendingPol[i].Qty
			b.pendingPol[i].Status = "confirmed"
			cp := b.pendingPol[i]
			return &cp, nil
		}
	}
	return nil, NewBizError(ErrInvalidInput, "待补进价行不存在", nil)
}

func (m *MockAdapter) ChangeBarcode(_ context.Context, mode, spuID, newBarcode string) (*Style, error) {
	newBarcode = strings.TrimSpace(newBarcode)
	if newBarcode == "" {
		return nil, NewBizError(ErrInvalidInput, "条码不能为空", nil)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	for _, s := range b.styles {
		if s.ID != spuID && s.Barcode == newBarcode {
			return nil, NewBizError(ErrInvalidInput, "条码已被其他款式占用", nil)
		}
	}
	for i := range b.styles {
		if b.styles[i].ID == spuID {
			b.styles[i].Barcode = newBarcode // preserves leading zeros
			cp := b.styles[i]
			return &cp, nil
		}
	}
	return nil, NewBizError(ErrInvalidInput, "款式不存在", nil)
}

func (m *MockAdapter) ListShipments(_ context.Context, mode string) ([]Shipment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Shipment, len(m.book(mode).shipments))
	copy(out, m.book(mode).shipments)
	return out, nil
}

func (m *MockAdapter) PackShipment(_ context.Context, mode, shpNo string) (*Shipment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	for i := range b.shipments {
		if b.shipments[i].ShpNo == shpNo {
			if b.shipments[i].Status != "picking" {
				return nil, NewBizError(ErrInvalidState, "仅待拣包裹可打包", nil)
			}
			b.shipments[i].Status = "packed"
			cp := b.shipments[i]
			return &cp, nil
		}
	}
	return nil, NewBizError(ErrInvalidInput, "包裹不存在", nil)
}

func (m *MockAdapter) DispatchShipment(_ context.Context, mode, storeID, whID, shpNo string) (*Shipment, *PrintSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	for i := range b.shipments {
		if b.shipments[i].ShpNo == shpNo {
			sh := &b.shipments[i]
			if sh.Status != "packed" {
				return nil, nil, NewBizError(ErrInvalidState, "请先打包完成再出库发货", nil)
			}
			sh.Status = "dispatched"
			k := cellKey(storeID, whID, sh.SpuID, sh.Color, sh.SizeSystem, sh.SizeRaw)
			if c, ok := b.stock[k]; ok {
				if c.OnHandGood >= sh.Qty {
					c.OnHandGood -= sh.Qty
				} else {
					c.OnHandGood = 0
				}
				if c.ReservedQty >= sh.Qty {
					c.ReservedQty -= sh.Qty
				} else {
					c.ReservedQty = 0
				}
				c.PendingShipQty = c.ReservedQty
				c.Version++
				recomputeCell(c)
			}
			b.seq++
			snap := &PrintSnapshot{
				SnapshotNo: fmt.Sprintf("PRT-%d", b.seq),
				SoNo: sh.SoNo, ShpNo: sh.ShpNo, Party: sh.Party,
				Items:     []SalesLineInput{{SpuID: sh.SpuID, Color: sh.Color, SizeSystem: sh.SizeSystem, SizeRaw: sh.SizeRaw, Qty: sh.Qty}},
				UnitCents: 29900, NetCents: 29900 * sh.Qty,
			}
			b.history = append([]HistoryEntry{{No: sh.ShpNo, Kind: "出库", Summary: sh.Party + " · 已发货", AmountCents: snap.NetCents, Status: "已发货", Time: "刚刚"}}, b.history...)
			cp := *sh
			return &cp, snap, nil
		}
	}
	return nil, nil, NewBizError(ErrInvalidInput, "包裹不存在", nil)
}

func (m *MockAdapter) ListAfterSales(_ context.Context, mode string) ([]AfterSalesOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]AfterSalesOrder, len(m.book(mode).afterSales))
	copy(out, m.book(mode).afterSales)
	return out, nil
}

func (m *MockAdapter) CreateAfterSales(_ context.Context, mode string, as AfterSalesOrder) (*AfterSalesOrder, error) {
	if as.SoNo == "" {
		return nil, NewBizError(ErrInvalidInput, "退换单必须锚定原销售单", nil)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	b.seq++
	prefix := ""
	if mode == "demo" {
		prefix = "演-"
	}
	as.AsNo = fmt.Sprintf("%s退-%d", prefix, b.seq)
	if as.Type == "refund_only_allowance" {
		as.GoodsStatus = "not_required"
	} else {
		as.GoodsStatus = "requested"
	}
	as.FinanceStatus = "unsettled"
	b.afterSales = append([]AfterSalesOrder{as}, b.afterSales...)
	cp := as
	return &cp, nil
}

func (m *MockAdapter) InspectAfterSales(_ context.Context, mode, storeID, whID, asNo string, good bool) (*AfterSalesOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	for i := range b.afterSales {
		if b.afterSales[i].AsNo == asNo {
			as := &b.afterSales[i]
			if as.GoodsStatus != "requested" && as.GoodsStatus != "awaiting_return" {
				return nil, NewBizError(ErrInvalidState, "当前售后单无需再次验货", nil)
			}
			as.GoodsStatus = "inspected"
			k := cellKey(storeID, whID, as.SpuID, as.Color, as.SizeSystem, as.SizeRaw)
			if c, ok := b.stock[k]; ok {
				if good {
					c.OnHandGood += as.Qty
				} else {
					c.DefectiveQty += as.Qty
				}
				c.Version++
				recomputeCell(c)
			}
			cp := *as
			return &cp, nil
		}
	}
	return nil, NewBizError(ErrInvalidInput, "售后单不存在", nil)
}

func (m *MockAdapter) CloseAfterSales(_ context.Context, mode, asNo string) (*AfterSalesOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	for i := range b.afterSales {
		if b.afterSales[i].AsNo == asNo {
			as := &b.afterSales[i]
			if as.GoodsStatus != "inspected" && as.GoodsStatus != "not_required" {
				return nil, NewBizError(ErrInvalidState, "需仓库先验货后才可结单", nil)
			}
			as.GoodsStatus = "closed"
			as.FinanceStatus = "settled"
			cp := *as
			return &cp, nil
		}
	}
	return nil, NewBizError(ErrInvalidInput, "售后单不存在", nil)
}

func (m *MockAdapter) ListVouchers(_ context.Context, mode string) ([]PaymentVoucher, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]PaymentVoucher, len(m.book(mode).vouchers))
	copy(out, m.book(mode).vouchers)
	return out, nil
}

func (m *MockAdapter) ConfirmVoucher(_ context.Context, mode string, v PaymentVoucher) (*PaymentVoucher, error) {
	if v.AmountCents <= 0 {
		return nil, NewBizError(ErrInvalidInput, "凭证金额必须为正数（分）", nil)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	b.seq++
	prefix := ""
	if mode == "demo" {
		prefix = "演-"
	}
	v.No = fmt.Sprintf("%s收-%d", prefix, b.seq)
	v.Status = "confirmed"
	v.IsReversal = false
	if v.Direction == "" {
		v.Direction = "in_receipt"
	}
	b.vouchers = append([]PaymentVoucher{v}, b.vouchers...)
	cp := v
	return &cp, nil
}

func (m *MockAdapter) ReverseVoucher(_ context.Context, mode, voucherNo string) (*PaymentVoucher, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	for i := range b.vouchers {
		if b.vouchers[i].No == voucherNo {
			orig := &b.vouchers[i]
			if orig.Status != "confirmed" || orig.IsReversal {
				return nil, NewBizError(ErrDuplicateRefund, "该凭证不可重复冲销", nil)
			}
			orig.Status = "reversed"
			// Red-ink reversal appends a negative row; historical row is NEVER deleted.
			rev := PaymentVoucher{
				No: orig.No + "-冲", Ref: orig.Ref, Direction: orig.Direction,
				Channel: orig.Channel, AmountCents: -orig.AmountCents,
				Status: "confirmed", IsReversal: true,
			}
			b.vouchers = append([]PaymentVoucher{rev}, b.vouchers...)
			return &rev, nil
		}
	}
	return nil, NewBizError(ErrInvalidInput, "凭证不存在", nil)
}

func (m *MockAdapter) AuditHealth(_ context.Context, mode string) (*HealthAuditResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	neg := 0
	for _, c := range b.stock {
		recomputeCell(c)
		if c.NegativeDebtQty > 0 {
			neg++
		}
	}
	pendP := 0
	for _, l := range b.pendingPol {
		if l.Status == "pending" {
			pendP++
		}
	}
	pendAS := 0
	for _, a := range b.afterSales {
		if a.GoodsStatus == "requested" || a.GoodsStatus == "awaiting_return" {
			pendAS++
		}
	}
	return &HealthAuditResult{
		NegDebtCount: neg, PendingPriceCount: pendP,
		OpenBatchCount: b.openBatches, PendingASCount: pendAS,
	}, nil
}

func (m *MockAdapter) OpsOverview(ctx context.Context, mode string) (*OpsOverview, error) {
	health, err := m.AuditHealth(ctx, mode)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.book(mode)
	return &OpsOverview{
		PurchaseOrderCount: len(b.pos),
		HistoryCount:       len(b.history),
		ShipmentCount:      len(b.shipments),
		VoucherCount:       len(b.vouchers),
		NegDebtTodos:       health.NegDebtCount,
		OpenBatchTodos:     health.OpenBatchCount,
		PendingASTodos:     health.PendingASCount,
	}, nil
}

func (m *MockAdapter) ListHistory(_ context.Context, mode string) ([]HistoryEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]HistoryEntry, len(m.book(mode).history))
	copy(out, m.book(mode).history)
	return out, nil
}
