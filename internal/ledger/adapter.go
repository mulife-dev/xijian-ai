package ledger

import (
	"context"
	"fmt"
)

// ClearLedger canonical business error codes (exact parity with clearledger Go blocks).
const (
	ErrInvalidInput         = "ERR_INVALID_INPUT"
	ErrInvalidState         = "ERR_INVALID_STATE"
	ErrPeriodLocked         = "ERR_PERIOD_LOCKED"
	ErrNegativeStockBlocked = "ERR_NEGATIVE_STOCK_BLOCKED"
	ErrOverAllocation       = "ERR_OVER_ALLOCATION"
	ErrBatchLimitExceeded   = "ERR_BATCH_LIMIT_EXCEEDED"
	ErrRefundExceedsNet     = "ERR_REFUND_EXCEEDS_NET"
	ErrDuplicateRefund      = "ERR_DUPLICATE_REFUND"
	ErrVersionConflict      = "ERR_VERSION_CONFLICT"
	ErrScopeStale           = "ERR_SCOPE_STALE" // xijian-ai BFF confirm_token scope mismatch
)

// BizError represents a structured business rejection.
type BizError struct {
	Code    string         `json:"businessCode"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func (e *BizError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func NewBizError(code, msg string, details map[string]any) *BizError {
	return &BizError{Code: code, Message: msg, Details: details}
}

// StyleSize describes one concrete size option under an SPU.
type StyleSize struct {
	SizeSystem string `json:"sizeSystem"`
	SizeRaw    string `json:"sizeRaw"`
	IsNew      bool   `json:"isNew,omitempty"`
}

// Style represents an spuStyle + aggregated retail/cost/wholesale info (pruned by auth.SanitizeDTOForRole).
type Style struct {
	ID                  string      `json:"id"`
	Code                string      `json:"code"`
	Name                string      `json:"name"`
	Aliases             []string    `json:"aliases"`
	Barcode             string      `json:"barcode"`
	Category            string      `json:"category"`
	Supplier            string      `json:"supplier"`
	Tag                 string      `json:"tag"`
	MixedSize           bool        `json:"mixedSize,omitempty"`
	Diff                string      `json:"diff,omitempty"`
	Supply              string      `json:"supply,omitempty"`
	Status              string      `json:"status"`
	CostPriceCents      int64       `json:"costPriceCents"`
	RetailPriceCents    int64       `json:"retailPriceCents"`
	WholesalePriceCents int64       `json:"wholesalePriceCents"`
	Colors              []string    `json:"colors"`
	Sizes               []StyleSize `json:"sizes"`
}

// InventoryCell models ClearLedger's 11-dimension inventory formula per (warehouse, spu, color, sizeSystem, sizeRaw).
type InventoryCell struct {
	StoreID              string `json:"storeId"`
	WarehouseID          string `json:"warehouseId"`
	SpuID                string `json:"spuId"`
	Color                string `json:"color"`
	SizeSystem           string `json:"sizeSystem"`
	SizeRaw              string `json:"sizeRaw"`
	OnHandGood           int64  `json:"onHandGood"`
	ReservedQty          int64  `json:"reservedQty"`
	AvailableQty         int64  `json:"availableQty"`
	PendingShipQty       int64  `json:"pendingShipQty"`
	PurchaseInTransit    int64  `json:"purchaseInTransit"`
	TransferInTransit    int64  `json:"transferInTransit"`
	ReturnPendingInspect int64  `json:"returnPendingInspect"`
	DefectiveQty         int64  `json:"defectiveQty"`
	BorrowedInQty        int64  `json:"borrowedInQty"`
	LentOutQty           int64  `json:"lentOutQty"`
	NegativeDebtQty      int64  `json:"negativeDebtQty"`
	IsNewSku             bool   `json:"isNewSku,omitempty"`
	Version              int64  `json:"version"`
}

// Party represents a masked customer/supplier record.
type Party struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Tail      string `json:"tail"`
	Phone     string `json:"phone"`
	PriceTier string `json:"priceTier"` // retail | wholesale_single | wholesale_pack | supplier
	TierLabel string `json:"tierLabel"`
	ARCents   int64  `json:"arCents"`
	APCents   int64  `json:"apCents"`
	OpenOrder string `json:"openOrder,omitempty"`
	Status    string `json:"status"`
}

type PurchaseOrder struct {
	No          string `json:"no"`
	Supplier    string `json:"supplier"`
	Qty         int64  `json:"qty"`
	Status      string `json:"status"` // draft | confirmed | closed | cancelled
	PricedCents int64  `json:"pricedCents"`
}

type PendingPriceLine struct {
	Key                  string `json:"key"`
	Style                string `json:"style"`
	Qty                  int64  `json:"qty"`
	Status               string `json:"status"` // pending | confirmed
	UnitPriceCents       *int64 `json:"unitPriceCents,omitempty"`
	MovingAvgCostCents   int64  `json:"movingAvgCostCents"`
	AdjustmentDeltaCents int64  `json:"adjustmentDeltaCents"`
}

type SalesLineInput struct {
	SpuID      string `json:"spuId"`
	Name       string `json:"name"`
	Color      string `json:"color"`
	SizeSystem string `json:"sizeSystem"`
	SizeRaw    string `json:"sizeRaw"`
	Qty        int64  `json:"qty"`
}

type PrintSnapshot struct {
	SnapshotNo string           `json:"snapshotNo"`
	SoNo       string           `json:"soNo"`
	ShpNo      string           `json:"shpNo"`
	Party      string           `json:"party"`
	Items      []SalesLineInput `json:"items"`
	UnitCents  int64            `json:"unitCents"`
	NetCents   int64            `json:"netCents"`
}

type Shipment struct {
	ShpNo      string `json:"shpNo"`
	SoNo       string `json:"soNo"`
	Party      string `json:"party"`
	SpuID      string `json:"spuId"`
	Color      string `json:"color"`
	SizeSystem string `json:"sizeSystem"`
	SizeRaw    string `json:"sizeRaw"`
	Qty        int64  `json:"qty"`
	Status     string `json:"status"` // picking | packed | dispatched | signed
}

type AfterSalesOrder struct {
	AsNo          string `json:"asNo"`
	SoNo          string `json:"soNo"`
	Type          string `json:"type"`          // return_goods | exchange | refund_only_allowance
	GoodsStatus   string `json:"goodsStatus"`   // requested | awaiting_return | inspected | not_required | closed
	FinanceStatus string `json:"financeStatus"` // unsettled | partial_settled | settled
	Qty           int64  `json:"qty"`
	SpuID         string `json:"spuId"`
	Color         string `json:"color"`
	SizeSystem    string `json:"sizeSystem"`
	SizeRaw       string `json:"sizeRaw"`
}

type PaymentVoucher struct {
	No          string `json:"no"`
	Ref         string `json:"ref"`
	Direction   string `json:"direction"`
	Channel     string `json:"channel"`
	AmountCents int64  `json:"amountCents"`
	Status      string `json:"status"` // draft | confirmed | reversed
	IsReversal  bool   `json:"isReversal"`
	EvidenceURI string `json:"evidenceUri,omitempty"`
}

type HistoryEntry struct {
	No          string `json:"no"`
	Kind        string `json:"kind"`
	Summary     string `json:"summary"`
	AmountCents int64  `json:"amountCents"`
	Status      string `json:"status"`
	Time        string `json:"time"`
}

type InboundLineInput struct {
	Color      string `json:"color"`
	SizeSystem string `json:"sizeSystem"`
	SizeRaw    string `json:"sizeRaw"`
	Qty        int64  `json:"qty"`
}

type InboundCommitRequest struct {
	BookMode      string
	StoreID       string
	WarehouseID   string
	SpuID         string
	PORef         string
	Lines         []InboundLineInput
	OperationID   string
	Actor         string
	Simulate409   bool
}

type InboundCommitResult struct {
	BatchNo   string `json:"batchNo"`
	PONo      string `json:"poNo"`
	TotalQty  int64  `json:"totalQty"`
	CreatedPO bool   `json:"createdPo"`
}

type SalesCommitRequest struct {
	BookMode           string
	StoreID            string
	WarehouseID        string
	PartyID            string
	Items              []SalesLineInput
	DiscountCents      int64
	DispatchNow        bool
	AllowNegativeStock bool
	CallerCanWholesale bool
	Actor              string
}

type SalesCommitResult struct {
	SoNo          string         `json:"soNo"`
	ShpNo         string         `json:"shpNo,omitempty"`
	NetCents      int64          `json:"netCents"`
	Dispatched    bool           `json:"dispatched"`
	PrintSnapshot *PrintSnapshot `json:"printSnapshot,omitempty"`
}

type HealthAuditResult struct {
	NegDebtCount      int `json:"negDebtCount"`
	PendingPriceCount int `json:"pendingPriceCount"`
	OpenBatchCount    int `json:"openBatchCount"`
	PendingASCount    int `json:"pendingAsCount"`
}

type OpsOverview struct {
	PurchaseOrderCount int `json:"purchaseOrderCount"`
	HistoryCount       int `json:"historyCount"`
	ShipmentCount      int `json:"shipmentCount"`
	VoucherCount       int `json:"voucherCount"`
	NegDebtTodos       int `json:"negDebtTodos"`
	OpenBatchTodos     int `json:"openBatchTodos"`
	PendingASTodos     int `json:"pendingAsTodos"`
}

// StoreOption describes one active store + bound warehouse option (dynamic Snowflake IDs in remote mode).
type StoreOption struct {
	StoreID            string `json:"storeId"`
	StoreCode          string `json:"storeCode"`
	StoreName          string `json:"storeName"`
	WarehouseID        string `json:"warehouseId"`
	WarehouseCode      string `json:"warehouseCode"`
	WarehouseName      string `json:"warehouseName"`
	AllowNegativeStock bool   `json:"allowNegativeStock"`
	IsDefault          bool   `json:"isDefault,omitempty"`
}

// LedgerAdapter abstracts ClearLedger communication (Contract Mock or live magicPlatform).
type LedgerAdapter interface {
	ListStores(ctx context.Context, bookMode string) ([]StoreOption, error)
	ListStyles(ctx context.Context, bookMode, q string) ([]Style, error)
	GetMatrix(ctx context.Context, bookMode, storeID, warehouseID, spuID string) ([]InventoryCell, error)
	ListParties(ctx context.Context, bookMode string) ([]Party, error)
	IsPeriodLocked(ctx context.Context, bookMode, storeID, bizDate string) (bool, error)

	CommitInbound(ctx context.Context, req InboundCommitRequest) (*InboundCommitResult, error)
	CommitSales(ctx context.Context, req SalesCommitRequest) (*SalesCommitResult, error)

	ListPurchaseOrders(ctx context.Context, bookMode string) ([]PurchaseOrder, error)
	ConfirmPurchaseOrder(ctx context.Context, bookMode, poNo string) (*PurchaseOrder, error)
	ListPendingPriceLines(ctx context.Context, bookMode string) ([]PendingPriceLine, error)
	PatchUnitPrice(ctx context.Context, bookMode, lineKey string, unitPriceCents int64) (*PendingPriceLine, error)
	ChangeBarcode(ctx context.Context, bookMode, spuID, newBarcode string) (*Style, error)

	ListShipments(ctx context.Context, bookMode string) ([]Shipment, error)
	PackShipment(ctx context.Context, bookMode, shpNo string) (*Shipment, error)
	DispatchShipment(ctx context.Context, bookMode, storeID, warehouseID, shpNo string) (*Shipment, *PrintSnapshot, error)

	ListAfterSales(ctx context.Context, bookMode string) ([]AfterSalesOrder, error)
	CreateAfterSales(ctx context.Context, bookMode string, as AfterSalesOrder) (*AfterSalesOrder, error)
	InspectAfterSales(ctx context.Context, bookMode, storeID, warehouseID, asNo string, good bool) (*AfterSalesOrder, error)
	CloseAfterSales(ctx context.Context, bookMode, asNo string) (*AfterSalesOrder, error)

	ListVouchers(ctx context.Context, bookMode string) ([]PaymentVoucher, error)
	ConfirmVoucher(ctx context.Context, bookMode string, v PaymentVoucher) (*PaymentVoucher, error)
	ReverseVoucher(ctx context.Context, bookMode, voucherNo string) (*PaymentVoucher, error)

	AuditHealth(ctx context.Context, bookMode string) (*HealthAuditResult, error)
	OpsOverview(ctx context.Context, bookMode string) (*OpsOverview, error)
	ListHistory(ctx context.Context, bookMode string) ([]HistoryEntry, error)
	ResetDemo(ctx context.Context) error
}
