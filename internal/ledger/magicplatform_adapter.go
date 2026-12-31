package ledger

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// MagicPlatformAdapter is the production remote adapter skeleton for ClearLedger
// running on magicPlatform / magicRunner. It forwards account-level CAS credentials,
// X-Client-App: xijian-ai, expectedVersion, and platform operationID.
// Enable by configuring CLEARLEDGER_PROD_URL / CLEARLEDGER_DEMO_URL once panel/biz
// exposes action:<key> endpoints.
type MagicPlatformAdapter struct {
	ProdURL string
	DemoURL string
	Client  *http.Client
}

func NewMagicPlatformAdapter(prodURL, demoURL string) *MagicPlatformAdapter {
	return &MagicPlatformAdapter{
		ProdURL: strings.TrimRight(prodURL, "/"),
		DemoURL: strings.TrimRight(demoURL, "/"),
		Client:  &http.Client{Timeout: 8 * time.Second},
	}
}

func (a *MagicPlatformAdapter) notWired(op string) error {
	return NewBizError(ErrInvalidState, "MagicPlatformAdapter 尚未接线运行时端点: "+op+"（待 magicRunner/panel/biz 暴露 action:*）", nil)
}

func (a *MagicPlatformAdapter) ListStyles(context.Context, string, string) ([]Style, error) {
	return nil, a.notWired("ListStyles")
}
func (a *MagicPlatformAdapter) GetMatrix(context.Context, string, string, string, string) ([]InventoryCell, error) {
	return nil, a.notWired("GetMatrix")
}
func (a *MagicPlatformAdapter) ListParties(context.Context, string) ([]Party, error) {
	return nil, a.notWired("ListParties")
}
func (a *MagicPlatformAdapter) IsPeriodLocked(context.Context, string, string, string) (bool, error) {
	return false, a.notWired("IsPeriodLocked")
}
func (a *MagicPlatformAdapter) CommitInbound(context.Context, InboundCommitRequest) (*InboundCommitResult, error) {
	return nil, a.notWired("CommitInbound")
}
func (a *MagicPlatformAdapter) CommitSales(context.Context, SalesCommitRequest) (*SalesCommitResult, error) {
	return nil, a.notWired("CommitSales")
}
func (a *MagicPlatformAdapter) ListPurchaseOrders(context.Context, string) ([]PurchaseOrder, error) {
	return nil, a.notWired("ListPurchaseOrders")
}
func (a *MagicPlatformAdapter) ConfirmPurchaseOrder(context.Context, string, string) (*PurchaseOrder, error) {
	return nil, a.notWired("ConfirmPurchaseOrder")
}
func (a *MagicPlatformAdapter) ListPendingPriceLines(context.Context, string) ([]PendingPriceLine, error) {
	return nil, a.notWired("ListPendingPriceLines")
}
func (a *MagicPlatformAdapter) PatchUnitPrice(context.Context, string, string, int64) (*PendingPriceLine, error) {
	return nil, a.notWired("PatchUnitPrice")
}
func (a *MagicPlatformAdapter) ChangeBarcode(context.Context, string, string, string) (*Style, error) {
	return nil, a.notWired("ChangeBarcode")
}
func (a *MagicPlatformAdapter) ListShipments(context.Context, string) ([]Shipment, error) {
	return nil, a.notWired("ListShipments")
}
func (a *MagicPlatformAdapter) PackShipment(context.Context, string, string) (*Shipment, error) {
	return nil, a.notWired("PackShipment")
}
func (a *MagicPlatformAdapter) DispatchShipment(context.Context, string, string, string, string) (*Shipment, *PrintSnapshot, error) {
	return nil, nil, a.notWired("DispatchShipment")
}
func (a *MagicPlatformAdapter) ListAfterSales(context.Context, string) ([]AfterSalesOrder, error) {
	return nil, a.notWired("ListAfterSales")
}
func (a *MagicPlatformAdapter) CreateAfterSales(context.Context, string, AfterSalesOrder) (*AfterSalesOrder, error) {
	return nil, a.notWired("CreateAfterSales")
}
func (a *MagicPlatformAdapter) InspectAfterSales(context.Context, string, string, string, string, bool) (*AfterSalesOrder, error) {
	return nil, a.notWired("InspectAfterSales")
}
func (a *MagicPlatformAdapter) CloseAfterSales(context.Context, string, string) (*AfterSalesOrder, error) {
	return nil, a.notWired("CloseAfterSales")
}
func (a *MagicPlatformAdapter) ListVouchers(context.Context, string) ([]PaymentVoucher, error) {
	return nil, a.notWired("ListVouchers")
}
func (a *MagicPlatformAdapter) ConfirmVoucher(context.Context, string, PaymentVoucher) (*PaymentVoucher, error) {
	return nil, a.notWired("ConfirmVoucher")
}
func (a *MagicPlatformAdapter) ReverseVoucher(context.Context, string, string) (*PaymentVoucher, error) {
	return nil, a.notWired("ReverseVoucher")
}
func (a *MagicPlatformAdapter) AuditHealth(context.Context, string) (*HealthAuditResult, error) {
	return nil, a.notWired("AuditHealth")
}
func (a *MagicPlatformAdapter) OpsOverview(context.Context, string) (*OpsOverview, error) {
	return nil, a.notWired("OpsOverview")
}
func (a *MagicPlatformAdapter) ListHistory(context.Context, string) ([]HistoryEntry, error) {
	return nil, a.notWired("ListHistory")
}
func (a *MagicPlatformAdapter) ResetDemo(context.Context) error {
	return a.notWired("ResetDemo")
}
