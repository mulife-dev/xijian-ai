package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/mulife-dev/xijian-ai/internal/ledger"
	"github.com/mulife-dev/xijian-ai/internal/nlu"
	"github.com/mulife-dev/xijian-ai/internal/store"
)

// PreviewSummary is returned by zero-remote-write precheck validate-preview.
type PreviewSummary struct {
	DraftID        string                   `json:"draftId"`
	DraftRev       int64                    `json:"draftRev"`
	TotalQty       int64                    `json:"totalQty"`
	EstimatedCents int64                    `json:"estimatedCents"`
	CostStatus     string                   `json:"costStatus"` // confirmed | pending
	Lines          []ledger.InboundLineInput `json:"lines"`
	ConfirmToken   string                   `json:"confirmToken"`
	ExpiresAt      int64                    `json:"expiresAt"`
}

// CommitService orchestrates zero-write precheck, confirm_token scoping, and Outbox idempotency.
type CommitService struct {
	Store  *store.DualStore
	Ledger ledger.LedgerAdapter
}

func draftHash(bookMode, storeID, whID string, d nlu.InboundDraft) string {
	keys := make([]string, 0, len(d.Deltas))
	for k, v := range d.Deltas {
		if v > 0 {
			keys = append(keys, fmt.Sprintf("%s=%d", k, v))
		}
	}
	sort.Strings(keys)
	raw := fmt.Sprintf("%s|%s|%s|%s|%s|%s|%d|%s", bookMode, storeID, whID, d.DraftID, d.SpuID, d.PORef, d.DraftRev, strings.Join(keys, ","))
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:8])
}

func extractLines(d nlu.InboundDraft) ([]ledger.InboundLineInput, int64) {
	keys := make([]string, 0, len(d.Deltas))
	for k, v := range d.Deltas {
		if v > 0 {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	lines := make([]ledger.InboundLineInput, 0, len(keys))
	var sum int64
	for _, k := range keys {
		parts := strings.Split(k, "|")
		if len(parts) != 3 {
			continue
		}
		q := d.Deltas[k]
		lines = append(lines, ledger.InboundLineInput{Color: parts[0], SizeSystem: parts[1], SizeRaw: parts[2], Qty: q})
		sum += q
	}
	return lines, sum
}

// ValidatePreview performs zero-remote-write precheck and issues a scoped confirm_token.
func (s *CommitService) ValidatePreview(ctx context.Context, bookMode, storeID, whID string, d nlu.InboundDraft) (*PreviewSummary, error) {
	today := time.Now().Format("2006-01-02")
	locked, err := s.Ledger.IsPeriodLocked(ctx, bookMode, storeID, today)
	if err != nil {
		return nil, err
	}
	if locked {
		return nil, ledger.NewBizError(ledger.ErrPeriodLocked, "账期已锁定，禁止入库", nil)
	}
	var unalloc int64
	for _, v := range d.Unallocated {
		unalloc += v
	}
	if unalloc > 0 {
		return nil, ledger.NewBizError(ledger.ErrInvalidInput, fmt.Sprintf("还有 %d 件待分码，请先归属尺码", unalloc), nil)
	}
	lines, total := extractLines(d)
	if total <= 0 {
		return nil, ledger.NewBizError(ledger.ErrInvalidInput, "本次新增件数为 0", nil)
	}
	if len(lines) > 50 {
		return nil, ledger.NewBizError(ledger.ErrBatchLimitExceeded, "单批超过 50 行上限，请拆批提交", map[string]any{"lineCount": len(lines), "limit": 50})
	}
	styles, _ := s.Ledger.ListStyles(ctx, bookMode, "")
	var unitCost int64
	costStatus := "pending"
	for _, st := range styles {
		if st.ID == d.SpuID && st.CostPriceCents > 0 {
			unitCost = st.CostPriceCents
			costStatus = "confirmed"
			break
		}
	}
	nonce := make([]byte, 4)
	_, _ = rand.Read(nonce)
	tok := fmt.Sprintf("ct-%s-%s", draftHash(bookMode, storeID, whID, d), hex.EncodeToString(nonce))
	exp := time.Now().Add(5 * time.Minute).Unix()
	return &PreviewSummary{
		DraftID: d.DraftID, DraftRev: d.DraftRev, TotalQty: total,
		EstimatedCents: total * unitCost, CostStatus: costStatus,
		Lines: lines, ConfirmToken: tok, ExpiresAt: exp,
	}, nil
}

// CommitInbound verifies confirm_token scope, enforces Outbox idempotency, and posts to ClearLedger.
func (s *CommitService) CommitInbound(ctx context.Context, bookMode, storeID, whID, idemKey, confirmToken, actor string, d nlu.InboundDraft, simulate409 bool) (*ledger.InboundCommitResult, error) {
	if idemKey == "" {
		return nil, ledger.NewBizError(ledger.ErrInvalidInput, "缺少 X-Idempotency-Key", nil)
	}
	// Replay idempotent committed result directly without re-creating remote docs.
	if existing, err := s.Store.GetOutbox(bookMode, idemKey); err == nil && existing != nil && existing.Status == "COMMITTED" && existing.ResultJSON != "" {
		var res ledger.InboundCommitResult
		if json.Unmarshal([]byte(existing.ResultJSON), &res) == nil {
			return &res, nil
		}
	}
	expectedPrefix := "ct-" + draftHash(bookMode, storeID, whID, d) + "-"
	if confirmToken == "" || !strings.HasPrefix(confirmToken, expectedPrefix) || (d.ConfirmToken != "" && d.ConfirmToken != confirmToken) {
		return nil, ledger.NewBizError(ledger.ErrScopeStale, "确认令牌已失效或草稿内容已变动，请重新核对", nil)
	}
	lines, _ := extractLines(d)
	_ = s.Store.SaveOutbox(bookMode, store.OutboxRecord{
		IdempotencyKey: idemKey, DraftID: d.DraftID, Status: "COMMITTING",
	})
	res, err := s.Ledger.CommitInbound(ctx, ledger.InboundCommitRequest{
		BookMode: bookMode, StoreID: storeID, WarehouseID: whID,
		SpuID: d.SpuID, PORef: d.PORef, Lines: lines,
		OperationID: idemKey, Actor: actor, Simulate409: simulate409,
	})
	if err != nil {
		code := ledger.ErrInvalidState
		if be, ok := err.(*ledger.BizError); ok {
			code = be.Code
		}
		_ = s.Store.SaveOutbox(bookMode, store.OutboxRecord{
			IdempotencyKey: idemKey, DraftID: d.DraftID, Status: "NEED_RECOVERY", ErrorCode: code,
		})
		return nil, err
	}
	rj, _ := json.Marshal(res)
	_ = s.Store.SaveOutbox(bookMode, store.OutboxRecord{
		IdempotencyKey: idemKey, DraftID: d.DraftID, Status: "COMMITTED",
		RemoteDocID: res.BatchNo, ResultJSON: string(rj),
	})
	return res, nil
}
