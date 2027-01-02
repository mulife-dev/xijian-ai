package ledger

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestMagicPlatformAdapter_ContractAndFlows(t *testing.T) {
	var mu sync.Mutex
	var gotAuthHeader bool
	var gotExpectedHeader string
	var actionCalls []string
	var writeSeq int64 = 2000000000000000

	makeRow := func(fields map[string]any) map[string]any {
		arr := make([]map[string]any, 0, len(fields))
		for k, v := range fields {
			switch x := v.(type) {
			case bool:
				arr = append(arr, map[string]any{"key": k, "value": map[string]any{"kind": "boolean", "boolean": x}})
			case int64:
				arr = append(arr, map[string]any{"key": k, "value": map[string]any{"kind": "integer", "number": valString(x)}})
			case nil:
				arr = append(arr, map[string]any{"key": k, "value": map[string]any{"kind": "null"}})
			default:
				arr = append(arr, map[string]any{"key": k, "value": map[string]any{"kind": "string", "text": valString(x)}})
			}
		}
		return map[string]any{"fields": arr}
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			mu.Lock()
			gotAuthHeader = true
			mu.Unlock()
			http.Error(w, "bearer forbidden on proxy", http.StatusBadRequest)
			return
		}
		if !strings.Contains(r.Header.Get("Cookie"), "magicpanel_app_session=sess-ok") {
			http.Error(w, "missing cookie", http.StatusUnauthorized)
			return
		}

		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v1/web/proxy/apps/application/runtimes/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": map[string]any{
					"readIdentity": map[string]any{
						"namespace":              "panel",
						"deploymentId":           "93dc42b3a94fd6809ccde5e22739840d",
						"installationId":         "1049002226643200",
						"runtimeApplicationUuid": "b3a8a4d5d7b73a96a071a4c36a26ff8a",
						"generation":             2,
						"executionEpoch":         1,
						"artifactDigest":         "sha256:e551c4dbb97f6f27d9edf67aba72974d276cbaed3013ca8240ab3a226ab52246",
					},
					"pages": map[string]any{
						"dataSources": []any{
							map[string]any{"key": "R-store", "pagination": map[string]any{"defaultPageSize": 20, "maxPageSize": 50}},
						},
					},
				},
			})
		case r.URL.Path == "/api/v1/web/proxy/apps/page/sources/":
			mu.Lock()
			gotExpectedHeader = r.Header.Get("X-Magic-Expected-Installation")
			mu.Unlock()
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			sk := valString(req["sourceKey"])
			rows := []map[string]any{}
			hasMore := false
			nextCursor := ""
			switch sk {
			case "R-store":
				rows = append(rows, makeRow(map[string]any{"id": int64(1049002299000001), "storeCode": "STR-1001", "name": "春熙店", "status": "active"}))
			case "R-warehouse":
				rows = append(rows, makeRow(map[string]any{"id": int64(1049002299000002), "warehouseCode": "WH-1001", "name": "春熙主仓", "status": "active"}))
			case "R-storeWarehouseBinding":
				rows = append(rows, makeRow(map[string]any{"id": int64(1049002299000003), "storeId": int64(1049002299000001), "warehouseId": int64(1049002299000002), "isDefault": true, "status": "active"}))
			case "R-storePolicy":
				rows = append(rows, makeRow(map[string]any{"id": int64(1049002299000004), "storeId": int64(1049002299000001), "allowNegativeStock": false}))
			case "R-spuStyle":
				rows = append(rows, makeRow(map[string]any{"id": int64(1049002299000010), "styleCode": "SPU-01", "name": "立领单盘扣连衣裙", "category": "连衣裙", "collar": "金色单盘扣", "defaultSupplierId": int64(1049002299000099), "status": "active"}))
			case "R-skuItem":
				if valString(req["cursor"]) == "" {
					rows = append(rows, makeRow(map[string]any{"id": int64(1049002299000020), "spuId": int64(1049002299000010), "colorName": "黑色", "sizeSystem": "alpha", "sizeRaw": "M", "barcode": "001234", "status": "active"}))
					hasMore = true
					nextCursor = "p2"
				} else {
					rows = append(rows, makeRow(map[string]any{"id": int64(1049002299000021), "spuId": int64(1049002299000010), "colorName": "黑色", "sizeSystem": "alpha", "sizeRaw": "L", "barcode": "001235", "status": "active"}))
				}
			case "R-styleAlias":
				rows = append(rows, makeRow(map[string]any{"spuId": int64(1049002299000010), "aliasText": "盘扣黑裙", "status": "confirmed"}))
				rows = append(rows, makeRow(map[string]any{"spuId": int64(1049002299000010), "aliasText": "临时别名", "status": "temp"}))
			case "R-priceBook":
				rows = append(rows, makeRow(map[string]any{"skuId": int64(1049002299000020), "priceTier": "retail", "amountCents": int64(29900), "status": "active"}))
				rows = append(rows, makeRow(map[string]any{"skuId": int64(1049002299000020), "priceTier": "wholesale_single", "amountCents": int64(16800), "status": "active"}))
			case "R-inventoryBalance":
				rows = append(rows, makeRow(map[string]any{"id": int64(1049002299000030), "warehouseId": int64(1049002299000002), "skuId": int64(1049002299000020), "binCode": "DEFAULT", "onHandGood": int64(5), "reservedQty": int64(1), "availableQty": int64(4), "movingAvgCostCents": int64(11800), "version": int64(3)}))
			case "R-party":
				rows = append(rows, makeRow(map[string]any{"id": int64(1049002299000099), "partyType": "supplier", "name": "杭州素屿", "status": "active", "apBalanceCents": int64(20000)}))
				rows = append(rows, makeRow(map[string]any{"id": int64(1049002299000100), "partyType": "customer", "name": "王姐", "phone": "13800008812", "priceTier": "wholesale_single", "status": "active", "arBalanceCents": int64(50000)}))
			case "R-accountingPeriod":
				rows = append(rows, makeRow(map[string]any{"storeId": int64(1049002299000001), "lockBeforeDate": "2026-12-31", "status": "locked"}))
			case "R-salesOrder":
				rows = append(rows, makeRow(map[string]any{"id": int64(1049002299000200), "soNo": "SO-20270102-1001", "storeId": int64(1049002299000001), "customerId": int64(1049002299000100), "grossAmountCents": int64(29900), "headerDiscountCents": int64(0), "status": "confirmed", "bizDate": "2027-01-02"}))
			case "R-printSnapshot":
				rows = append(rows, makeRow(map[string]any{"snapshotNo": "PRT-SHP-1", "refCode": "SHP-1"}))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": map[string]any{
					"hasMore":    hasMore,
					"nextCursor": nextCursor,
					"value":      map[string]any{"rows": rows},
				},
			})
		case strings.HasPrefix(r.URL.Path, "/api/v1/web/proxy/apps/entity/values/"):
			id := strings.TrimPrefix(r.URL.Path, "/api/v1/web/proxy/apps/entity/values/")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": map[string]any{
					"id":                id,
					"poNo":              "PO-20270102-1001",
					"batchNo":           "RB-20270102-1001",
					"name":              "王姐",
					"priceTier":         "wholesale_single",
					"defaultSupplierId": "1049002299000099",
				},
			})
		case strings.Contains(r.URL.Path, "/entity/value/write/create/execute/"):
			mu.Lock()
			writeSeq++
			nid := valString(writeSeq)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{"id": nid, "version": "1"}})
		case r.URL.Path == "/api/v1/web/proxy/apps/entity/action/execute/":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			actionCalls = append(actionCalls, valString(req["entity"])+":"+valString(req["action"]))
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": map[string]any{
					"version": "2",
					"output": map[string]any{
						"batchNo":    "RB-20270102-1001",
						"soNo":       "SO-20270102-1002",
						"shipmentNo": "SHP-1",
						"snapshotNo": "PRT-SHP-1",
						"voucherNo":  "PAY-20270102-1001",
					},
				},
			})
		case r.URL.Path == "/api/v1/web/proxy/apps/application/action/execute/":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			actionCalls = append(actionCalls, "app:"+valString(req["action"]))
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": map[string]any{
					"output": map[string]any{
						"negativeDebtCount":    1,
						"pendingPurchaseLines": 2,
						"openReceiptBatches":   3,
						"pendingAfterSales":    4,
					},
				},
			})
		case strings.HasPrefix(r.URL.Path, "/api/v1/web/proxy/apps/application/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{"pagination": map[string]any{"total": 2}, "values": []any{}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	adapter := NewMagicPlatformAdapterWithConfig(MagicPlatformConfig{
		ProdURL:          ts.URL,
		ProdDeploymentID: "93dc42b3a94fd6809ccde5e22739840d",
	})
	ctx := WithPanelSession(context.Background(), "sess-ok")

	// 1. Demo isolation blocks fallback to prod
	if _, err := adapter.ListStores(ctx, "demo"); !isBizErrorCode(err, ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState when demo URL unset, got %v", err)
	}

	// 2. Stores preserves exact 16-digit Snowflake IDs
	stores, err := adapter.ListStores(ctx, "prod")
	if err != nil || len(stores) != 1 || stores[0].StoreID != "1049002299000001" || stores[0].WarehouseID != "1049002299000002" {
		t.Fatalf("unexpected stores: %+v err=%v", stores, err)
	}

	// 3. Expected header uses base64url(no-pad) ordered 7-field JSON
	decBytes, err := base64.RawURLEncoding.DecodeString(gotExpectedHeader)
	if err != nil || !strings.HasPrefix(string(decBytes), `{"namespace":"panel","deploymentId":"93dc42b3a94fd6809ccde5e22739840d","installationId":"1049002226643200"`) {
		t.Fatalf("invalid X-Magic-Expected-Installation header: %q err=%v", string(decBytes), err)
	}

	// 4. Styles pagination + confirmed-only alias
	styles, err := adapter.ListStyles(ctx, "prod", "")
	if err != nil || len(styles) != 1 || len(styles[0].Sizes) != 2 || len(styles[0].Aliases) != 1 || styles[0].Aliases[0] != "盘扣黑裙" {
		t.Fatalf("unexpected styles: %+v err=%v", styles, err)
	}

	// 5. Matrix reads exact onHand/reserved/available
	cells, err := adapter.GetMatrix(ctx, "prod", stores[0].StoreID, stores[0].WarehouseID, "1049002299000010")
	if err != nil || len(cells) != 2 || cells[0].OnHandGood != 5 || cells[1].IsNewSku != true {
		t.Fatalf("unexpected matrix: %+v err=%v", cells, err)
	}

	// 6. Period lock check
	if locked, err := adapter.IsPeriodLocked(ctx, "prod", stores[0].StoreID, "2026-12-31"); err != nil || !locked {
		t.Fatalf("expected locked=true on 2026-12-31, got %v err=%v", locked, err)
	}

	// 7. Inbound commit executes PO confirm + receiptBatch.allocate
	inRes, err := adapter.CommitInbound(ctx, InboundCommitRequest{
		BookMode: "prod", StoreID: stores[0].StoreID, WarehouseID: stores[0].WarehouseID,
		SpuID: "1049002299000010", PORef: "NEW_PO", OperationID: "op-in-1",
		Lines: []InboundLineInput{{Color: "黑色", SizeSystem: "alpha", SizeRaw: "M", Qty: 3}},
	})
	if err != nil || inRes.BatchNo != "RB-20270102-1001" || !inRes.CreatedPO {
		t.Fatalf("inbound failed: %+v err=%v", inRes, err)
	}

	// 8. Sales commit (dispatch now) executes confirm -> pack -> dispatch
	sRes, err := adapter.CommitSales(ctx, SalesCommitRequest{
		BookMode: "prod", StoreID: stores[0].StoreID, WarehouseID: stores[0].WarehouseID,
		PartyID: "1049002299000100", DispatchNow: true, CallerCanWholesale: true,
		Items: []SalesLineInput{{SpuID: "1049002299000010", Color: "黑色", SizeSystem: "alpha", SizeRaw: "M", Qty: 1}},
	})
	if err != nil || !sRes.Dispatched || sRes.PrintSnapshot == nil || sRes.PrintSnapshot.SnapshotNo != "PRT-SHP-1" {
		t.Fatalf("sales dispatch failed: %+v err=%v", sRes, err)
	}

	// 9. Payment confirm + health audit
	pv, err := adapter.ConfirmVoucher(ctx, "prod", PaymentVoucher{Ref: "SO-20270102-1001", Channel: "支付宝", AmountCents: 29900})
	if err != nil || pv.No != "PAY-20270102-1001" {
		t.Fatalf("voucher failed: %+v err=%v", pv, err)
	}
	audit, err := adapter.AuditHealth(ctx, "prod")
	if err != nil || audit.NegDebtCount != 1 || audit.PendingPriceCount != 2 || audit.OpenBatchCount != 3 || audit.PendingASCount != 4 {
		t.Fatalf("audit failed: %+v err=%v", audit, err)
	}

	if gotAuthHeader {
		t.Fatal("proxy request must never include Authorization header")
	}
	var wantSeq = []string{
		"/clearLedger/purchaseOrder:confirm",
		"/clearLedger/receiptBatch:allocate",
		"/clearLedger/salesOrder:confirm",
		"/clearLedger/shipment:pack",
		"/clearLedger/shipment:dispatch",
		"/clearLedger/paymentVoucher:confirm",
		"app:audit-ledger-health",
	}
	if strings.Join(actionCalls, ",") != strings.Join(wantSeq, ",") {
		t.Fatalf("unexpected action call sequence:\ngot:  %v\nwant: %v", actionCalls, wantSeq)
	}

	// 10. Structured business error extraction
	var be *BizError
	errBiz := extractEnvelopeError(200, map[string]any{
		"error": map[string]any{
			"code":    400,
			"message": "ERR_NEGATIVE_STOCK_BLOCKED: SKU 库存不足",
			"details": map[string]any{"businessCode": "ERR_NEGATIVE_STOCK_BLOCKED"},
		},
	}, "")
	if !errors.As(errBiz, &be) || be.Code != ErrNegativeStockBlocked {
		t.Fatalf("expected ERR_NEGATIVE_STOCK_BLOCKED, got %v", errBiz)
	}
}
