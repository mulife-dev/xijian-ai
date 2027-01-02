package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mulife-dev/xijian-ai/internal/ai"
	"github.com/mulife-dev/xijian-ai/internal/auth"
	"github.com/mulife-dev/xijian-ai/internal/ledger"
	"github.com/mulife-dev/xijian-ai/internal/nlu"
	"github.com/mulife-dev/xijian-ai/internal/service"
	"github.com/mulife-dev/xijian-ai/internal/store"
	"github.com/mulife-dev/xijian-ai/internal/webembed"
)

// SSOConfig holds non-secret platform OAuth2 PKCE and sub-path Ingress settings.
type SSOConfig struct {
	OAuthIssuer     string
	OAuthClientID   string
	TargetNamespace string
	CASEndpoint     string
	BasePath        string
}

// Server wires all BFF services and exposes /api/xijian/v1/* plus embedded SPA.
type Server struct {
	Sessions     *auth.SessionManager
	OIDC         *auth.OIDCVerifier
	Store        *store.DualStore
	Ledger       ledger.LedgerAdapter
	LedgerMode   string // mock | remote
	CommitSvc    *service.CommitService
	Media        *service.MediaBridge
	Quota        *ai.QuotaGuard
	Embedder     ai.VisionEmbedProvider
	VLM          ai.VLMProvider
	CookieSecure bool
	SSO          SSOConfig
}

func (s *Server) ssoEnabled() bool {
	return s.OIDC != nil || (s.SSO.OAuthIssuer != "" && s.SSO.OAuthClientID != "")
}

func (s *Server) effectiveLedgerMode() string {
	if s.LedgerMode == "remote" {
		return "remote"
	}
	return "mock"
}

func (s *Server) normalizedBasePath() string {
	bp := strings.TrimSpace(s.SSO.BasePath)
	if bp == "" {
		return "/xijian"
	}
	if !strings.HasPrefix(bp, "/") {
		bp = "/" + bp
	}
	return strings.TrimRight(bp, "/")
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/ready", s.handleReady)
	mux.HandleFunc("GET /health/live", s.handleReady)
	mux.HandleFunc("GET /api/xijian/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/xijian/v1/auth/sso-config", s.handleSSOConfig)
	mux.HandleFunc("POST /api/xijian/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/xijian/v1/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/xijian/v1/auth/me", s.requireAuth(s.handleMe))
	mux.HandleFunc("GET /api/xijian/v1/stores", s.requireAuth(s.handleStores))

	mux.HandleFunc("GET /api/xijian/v1/catalog", s.requireAuth(s.handleCatalog))
	mux.HandleFunc("POST /api/xijian/v1/lookup/photo", s.requireAuth(s.handlePhotoLookup))
	mux.HandleFunc("GET /api/xijian/v1/inventory/matrix", s.requireAuth(s.handleMatrix))

	mux.HandleFunc("GET /api/xijian/v1/drafts/active", s.requireAuth(s.handleGetActiveDraft))
	mux.HandleFunc("PUT /api/xijian/v1/drafts/active", s.requireAuth(s.handlePutActiveDraft))
	mux.HandleFunc("POST /api/xijian/v1/drafts/{id}/patch", s.requireAuth(s.handlePatchDraft))
	mux.HandleFunc("POST /api/xijian/v1/drafts/{id}/undo", s.requireAuth(s.handleUndoDraft))
	mux.HandleFunc("POST /api/xijian/v1/drafts/{id}/redo", s.requireAuth(s.handleRedoDraft))
	mux.HandleFunc("POST /api/xijian/v1/drafts/{id}/validate-preview", s.requireAuth(s.handleValidatePreview))
	mux.HandleFunc("POST /api/xijian/v1/drafts/{id}/commit", s.requireAuth(s.handleCommitInbound))

	mux.HandleFunc("POST /api/xijian/v1/nlu/parse", s.requireAuth(s.handleNLUParse))
	mux.HandleFunc("GET /api/xijian/v1/voice/ws", s.handleVoiceWS)

	mux.HandleFunc("GET /api/xijian/v1/parties", s.requireAuth(s.handleParties))
	mux.HandleFunc("POST /api/xijian/v1/sales/commit", s.requireAuth(s.handleSalesCommit))
	mux.HandleFunc("GET /api/xijian/v1/after-sales", s.requireAuth(s.handleListAfterSales))
	mux.HandleFunc("POST /api/xijian/v1/after-sales", s.requireAuth(s.handleCreateAfterSales))
	mux.HandleFunc("POST /api/xijian/v1/after-sales/{id}/inspect", s.requireAuth(s.handleInspectAfterSales))
	mux.HandleFunc("POST /api/xijian/v1/after-sales/{id}/close", s.requireAuth(s.handleCloseAfterSales))

	mux.HandleFunc("GET /api/xijian/v1/purchase-orders", s.requireAuth(s.handleListPO))
	mux.HandleFunc("POST /api/xijian/v1/purchase-orders/{no}/confirm", s.requireAuth(s.handleConfirmPO))
	mux.HandleFunc("GET /api/xijian/v1/purchase-lines/pending-price", s.requireAuth(s.handlePendingPrice))
	mux.HandleFunc("POST /api/xijian/v1/purchase-lines/{key}/patch-price", s.requireAuth(s.handlePatchPrice))
	mux.HandleFunc("POST /api/xijian/v1/skus/{id}/barcode", s.requireAuth(s.handleChangeBarcode))

	mux.HandleFunc("GET /api/xijian/v1/shipments", s.requireAuth(s.handleListShipments))
	mux.HandleFunc("POST /api/xijian/v1/shipments/{no}/pack", s.requireAuth(s.handlePackShipment))
	mux.HandleFunc("POST /api/xijian/v1/shipments/{no}/dispatch", s.requireAuth(s.handleDispatchShipment))

	mux.HandleFunc("GET /api/xijian/v1/vouchers", s.requireAuth(s.handleListVouchers))
	mux.HandleFunc("POST /api/xijian/v1/vouchers/confirm", s.requireAuth(s.handleConfirmVoucher))
	mux.HandleFunc("POST /api/xijian/v1/vouchers/{no}/reverse", s.requireAuth(s.handleReverseVoucher))

	mux.HandleFunc("GET /api/xijian/v1/audit/health", s.requireAuth(s.handleAuditHealth))
	mux.HandleFunc("GET /api/xijian/v1/ops/overview", s.requireAuth(s.handleOpsOverview))
	mux.HandleFunc("GET /api/xijian/v1/history", s.requireAuth(s.handleHistory))
	mux.HandleFunc("GET /api/xijian/v1/quota", s.requireAuth(s.handleQuota))
	mux.HandleFunc("POST /api/xijian/v1/quota/simulate", s.requireAuth(s.handleQuotaSimulate))
	mux.HandleFunc("POST /api/xijian/v1/demo/reset", s.requireAuth(s.handleDemoReset))
	mux.HandleFunc("GET /api/xijian/v1/traces", s.requireAuth(s.handleTraces))

	// Embedded React SPA
	mux.Handle("/", webembed.Handler())

	return s.basePathMiddleware(s.traceMiddleware(mux))
}

func (s *Server) basePathMiddleware(next http.Handler) http.Handler {
	bp := s.normalizedBasePath()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bp != "" && bp != "/" {
			if r.URL.Path == bp {
				target := bp + "/"
				if r.URL.RawQuery != "" {
					target += "?" + r.URL.RawQuery
				}
				http.Redirect(w, r, target, http.StatusMovedPermanently)
				return
			}
			if strings.HasPrefix(r.URL.Path, bp+"/") {
				r2 := r.Clone(r.Context())
				u := *r.URL
				u.Path = strings.TrimPrefix(r.URL.Path, bp)
				if u.Path == "" {
					u.Path = "/"
				}
				if r.URL.RawPath != "" && strings.HasPrefix(r.URL.RawPath, bp+"/") {
					u.RawPath = strings.TrimPrefix(r.URL.RawPath, bp)
					if u.RawPath == "" {
						u.RawPath = "/"
					}
				}
				r2.URL = &u
				next.ServeHTTP(w, r2)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) traceMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tid := r.Header.Get("X-Trace-Id")
		if tid == "" {
			tid = "tr-" + uuid.NewString()[:8]
		}
		w.Header().Set("X-Trace-Id", tid)
		w.Header().Set("X-Client-App", "xijian-ai")
		r.Header.Set("X-Trace-Id", tid)
		next.ServeHTTP(w, r)
	})
}

type authedHandler func(http.ResponseWriter, *http.Request, *auth.Session)

func (s *Server) extractBearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	}
	return ""
}

func (s *Server) extractToken(r *http.Request) string {
	if tok := s.extractBearer(r); tok != "" {
		return tok
	}
	if c, err := r.Cookie(auth.CookieName); err == nil && c.Value != "" {
		return c.Value
	}
	return ""
}

func (s *Server) extractPanelSessionCookie(r *http.Request) string {
	if c, err := r.Cookie("magicpanel_app_session"); err == nil && c.Value != "" {
		return c.Value
	}
	return ""
}

func (s *Server) authenticateRequest(r *http.Request, queryToken string) (*auth.Session, *http.Request, int, string, string) {
	ctx := r.Context()
	if ck := s.extractPanelSessionCookie(r); ck != "" {
		ctx = ledger.WithPanelSession(ctx, ck)
	}
	bearer := s.extractBearer(r)
	if bearer == "" && queryToken != "" {
		bearer = queryToken
	}
	if bearer != "" {
		ctx = ledger.WithBearerToken(ctx, bearer)
		if s.OIDC != nil {
			sess, err := s.OIDC.VerifyAccessToken(ctx, bearer)
			if err == nil {
				return sess, r.WithContext(ctx), 0, "", ""
			}
			if errors.Is(err, auth.ErrForbiddenRole) {
				return nil, r.WithContext(ctx), http.StatusForbidden, "ERR_FORBIDDEN", err.Error()
			}
			// Allow prototype token only when mock ledger mode is active (local dev / tests).
			if s.effectiveLedgerMode() == "mock" && !strings.Contains(bearer, ".") {
				if sess, lErr := s.Sessions.Validate(bearer); lErr == nil {
					return sess, r.WithContext(ctx), 0, "", ""
				}
			}
			return nil, r.WithContext(ctx), http.StatusUnauthorized, "ERR_UNAUTHORIZED", "平台令牌校验失败或已过期"
		}
		if sess, err := s.Sessions.Validate(bearer); err == nil {
			return sess, r.WithContext(ctx), 0, "", ""
		}
		return nil, r.WithContext(ctx), http.StatusUnauthorized, "ERR_UNAUTHORIZED", "未登录或会话已失效"
	}

	if s.ssoEnabled() && s.OIDC != nil {
		return nil, r.WithContext(ctx), http.StatusUnauthorized, "ERR_UNAUTHORIZED", "请先通过平台单点登录"
	}
	tok := s.extractToken(r)
	if tok == "" {
		tok = queryToken
	}
	sess, err := s.Sessions.Validate(tok)
	if err != nil {
		return nil, r.WithContext(ctx), http.StatusUnauthorized, "ERR_UNAUTHORIZED", "未登录或会话已失效"
	}
	return sess, r.WithContext(ctx), 0, "", ""
}

func (s *Server) requireAuth(next authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess, r2, errStatus, errCode, errMsg := s.authenticateRequest(r, "")
		if errStatus != 0 {
			writeErr(w, errStatus, errCode, errMsg)
			return
		}
		next(w, r2, sess)
	}
}

func bookOf(r *http.Request) string {
	if b := r.Header.Get("X-Book-Mode"); b == "demo" {
		return "demo"
	}
	if r.URL.Query().Get("book") == "demo" {
		return "demo"
	}
	return "prod"
}

func (s *Server) storeWhOf(r *http.Request) (string, string) {
	st := strings.TrimSpace(r.Header.Get("X-Store-Id"))
	wh := strings.TrimSpace(r.Header.Get("X-Warehouse-Id"))
	if s.effectiveLedgerMode() == "remote" {
		return st, wh
	}
	if st == "" {
		st = "S1"
	}
	if wh == "" {
		wh = "W1"
	}
	return st, wh
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeSanitized(w http.ResponseWriter, role string, status int, data any) {
	writeJSON(w, status, auth.SanitizeDTOForRole(data, role))
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"businessCode": code, "message": msg})
}

func writeLedgerErr(w http.ResponseWriter, err error) {
	var be *ledger.BizError
	if errors.As(err, &be) {
		status := http.StatusBadRequest
		if be.Code == ledger.ErrVersionConflict || be.Code == ledger.ErrScopeStale {
			status = http.StatusConflict
		}
		writeJSON(w, status, be)
		return
	}
	writeErr(w, http.StatusInternalServerError, "ERR_INTERNAL", err.Error())
}

func (s *Server) logTrace(r *http.Request, role, tag, detail string) {
	safe := auth.SanitizeString(fmt.Sprintf("[%s] %s", role, detail))
	_ = s.Store.AppendTrace(bookOf(r), r.Header.Get("X-Trace-Id"), tag, safe)
}

func (s *Server) handleReady(w http.ResponseWriter, _ *http.Request) {
	if s.Store == nil {
		writeErr(w, http.StatusServiceUnavailable, "ERR_NOT_READY", "存储未就绪")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "app": "xijian-ai", "version": "0.1.0"})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "app": "xijian-ai", "version": "0.1.0"})
}

func (s *Server) handleSSOConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ssoEnabled":           s.ssoEnabled(),
		"ledgerMode":           s.effectiveLedgerMode(),
		"resourceAudience":     "api://xijian-ai",
		"oauthIssuer":          s.SSO.OAuthIssuer,
		"oauthClientId":        s.SSO.OAuthClientID,
		"oauthClientNamespace": s.SSO.TargetNamespace,
		"oauthAuthorizePath":   "/oauth/authorize",
		"oauthTokenPath":       "/oauth/token",
		"oauthScopes": []string{
			"openid",
			"profile",
			"xijian-ai.usage.read",
			"xijian-ai.usage.sales.write",
			"xijian-ai.usage.warehouse.write",
			"xijian-ai.usage.buyer.write",
			"xijian-ai.usage.finance.write",
			"xijian-ai.operations.observe.read",
			"xijian-ai.management.admin.read",
			"xijian-ai.management.admin.write",
		},
		"basePath": s.normalizedBasePath(),
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, ledger.ErrInvalidInput, "请求体格式错误")
		return
	}
	sess, err := s.Sessions.Login(req.Username, req.Password)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "ERR_AUTH_FAILED", err.Error())
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: auth.CookieName, Value: sess.Token, Path: "/",
		HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode,
		MaxAge: int(auth.SessionTTL.Seconds()),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"session": sess,
		"token":   sess.Token,
		"profile": auth.GetRoleProfile(sess.Role),
		"roles":   s.orderedProfiles(),
	})
}

func (s *Server) orderedProfiles() []auth.RoleProfile {
	out := make([]auth.RoleProfile, 0, len(auth.OrderedRoleKeys))
	for _, k := range auth.OrderedRoleKeys {
		out = append(out, auth.RoleProfiles[k])
	}
	return out
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.Sessions.Revoke(s.extractToken(r))
	http.SetCookie(w, &http.Cookie{Name: auth.CookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, _ *http.Request, sess *auth.Session) {
	writeJSON(w, http.StatusOK, map[string]any{
		"session":    sess,
		"profile":    auth.GetRoleProfile(sess.Role),
		"roles":      s.orderedProfiles(),
		"ssoEnabled": s.ssoEnabled(),
		"ledgerMode": s.effectiveLedgerMode(),
	})
}

func (s *Server) handleStores(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	items, err := s.Ledger.ListStores(r.Context(), bookOf(r))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":      items,
		"ledgerMode": s.effectiveLedgerMode(),
		"ssoEnabled": s.ssoEnabled(),
	})
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if sess.Role == "observation-ops" {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "观察账号无商品档案读取权限")
		return
	}
	styles, err := s.Ledger.ListStyles(r.Context(), bookOf(r), r.URL.Query().Get("q"))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeSanitized(w, sess.Role, http.StatusOK, map[string]any{"items": styles})
}

func (s *Server) handlePhotoLookup(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if sess.Role == "observation-ops" {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "观察账号无看图找款权限")
		return
	}
	var req struct {
		SHA256       string `json:"sha256"`
		Hint         string `json:"hint"` // similar | blur | empty
		EmptyGallery bool   `json:"emptyGallery"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	book := bookOf(r)
	if req.EmptyGallery {
		s.logTrace(r, sess.Role, "LOOKUP_COLD", "空图库冷启动降级")
		writeJSON(w, http.StatusOK, map[string]any{"mode": "cold_start", "message": "图库还没有款图，先按文字找款"})
		return
	}
	if req.Hint == "blur" {
		s.logTrace(r, sess.Role, "LOOKUP_BLUR", "证据不足")
		writeJSON(w, http.StatusOK, map[string]any{"mode": "uncertain", "message": "这张图没看准，补拍领口或细节再试试"})
		return
	}
	if req.SHA256 != "" {
		if cached, hit, err := s.Store.GetMediaCache(book, req.SHA256); err == nil && hit {
			s.logTrace(r, sess.Role, "CACHE_HIT", "SHA-256 命中缓存")
			var data map[string]any
			if json.Unmarshal([]byte(cached), &data) == nil {
				data["cacheHit"] = true
				writeSanitized(w, sess.Role, http.StatusOK, data)
				return
			}
		}
	}
	if ok, reason := s.Quota.Reserve("vlm", 1); !ok {
		writeJSON(w, http.StatusOK, map[string]any{"mode": "fallback_metadata", "reason": reason, "message": "识图额度已暂停，请用文字找款"})
		return
	}
	styles, err := s.Ledger.ListStyles(r.Context(), book, "")
	if err != nil || len(styles) == 0 {
		s.logTrace(r, sess.Role, "LOOKUP_COLD", "空图库冷启动降级")
		writeJSON(w, http.StatusOK, map[string]any{"mode": "cold_start", "message": "图库还没有款图，先按文字找款"})
		return
	}
	var ids []string
	for i := 0; i < len(styles) && i < 2; i++ {
		ids = append(ids, styles[i].ID)
	}
	diffs, _ := s.VLM.CompareStyles(r.Context(), ids)
	s.Quota.Settle("vlm", 1, 1)
	var candidates []map[string]any
	for i := 0; i < len(styles) && i < 2; i++ {
		st := styles[i]
		diff := diffs[st.ID]
		if diff == "" {
			diff = st.Diff
		}
		candidates = append(candidates, map[string]any{"style": st, "diff": diff})
	}
	payload := map[string]any{"mode": "compare", "cacheHit": false, "candidates": candidates}
	if req.SHA256 != "" {
		if raw, err := json.Marshal(payload); err == nil {
			_ = s.Store.SetMediaCache(book, req.SHA256, s.VLM.Name(), string(raw))
		}
	}
	s.logTrace(r, sess.Role, "VLM_COMPARE", "按需对比候选款")
	writeSanitized(w, sess.Role, http.StatusOK, payload)
}

func (s *Server) handleMatrix(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if sess.Role == "observation-ops" {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "观察账号无库存读取权限")
		return
	}
	stID, whID := s.storeWhOf(r)
	spuID := strings.TrimSpace(r.URL.Query().Get("spuId"))
	if spuID == "" {
		if s.effectiveLedgerMode() == "remote" {
			writeJSON(w, http.StatusOK, map[string]any{"spuId": "", "storeId": stID, "warehouseId": whID, "cells": []any{}})
			return
		}
		spuID = "SPU-01"
	}
	cells, err := s.Ledger.GetMatrix(r.Context(), bookOf(r), stID, whID, spuID)
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeSanitized(w, sess.Role, http.StatusOK, map[string]any{"spuId": spuID, "storeId": stID, "warehouseId": whID, "cells": cells})
}

func (s *Server) loadOrInitDraft(r *http.Request, draftID string) (nlu.InboundDraft, error) {
	book := bookOf(r)
	rec, err := s.Store.GetDraft(book, draftID)
	if err != nil {
		return nlu.InboundDraft{}, err
	}
	if rec == nil {
		if s.effectiveLedgerMode() == "remote" {
			styles, _ := s.Ledger.ListStyles(r.Context(), book, "")
			if len(styles) > 0 {
				col := "黑色"
				if len(styles[0].Colors) > 0 {
					col = styles[0].Colors[0]
				}
				return nlu.NewInboundDraft(draftID, styles[0].ID, col, "NEW_PO"), nil
			}
			return nlu.NewInboundDraft(draftID, "", "黑色", "NEW_PO"), nil
		}
		d := nlu.NewInboundDraft(draftID, "SPU-01", "黑色", "PO-1001")
		d.Deltas["黑色|alpha|M"] = 2
		d.Deltas["黑色|alpha|XL"] = 1
		return d, nil
	}
	var d nlu.InboundDraft
	if err := json.Unmarshal([]byte(rec.PayloadJSON), &d); err != nil {
		if s.effectiveLedgerMode() == "remote" {
			return nlu.NewInboundDraft(draftID, "", "黑色", "NEW_PO"), nil
		}
		return nlu.NewInboundDraft(draftID, "SPU-01", "黑色", "PO-1001"), nil
	}
	if d.Deltas == nil {
		d.Deltas = map[string]int64{}
	}
	if d.Unallocated == nil {
		d.Unallocated = map[string]int64{}
	}
	return d, nil
}

func (s *Server) saveDraft(r *http.Request, sess *auth.Session, d nlu.InboundDraft) error {
	stID, whID := s.storeWhOf(r)
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return s.Store.UpsertDraft(bookOf(r), store.DraftRecord{
		DraftID: d.DraftID, BookMode: bookOf(r), StoreID: stID, WarehouseID: whID,
		Role: sess.Role, Kind: "inbound", PayloadJSON: string(raw),
		DraftRev: d.DraftRev, ConfirmToken: d.ConfirmToken, UpdatedAt: time.Now().Unix(),
	})
}

func (s *Server) activeDraftID(r *http.Request) string {
	stID, whID := s.storeWhOf(r)
	if stID == "" {
		stID = "default"
	}
	if whID == "" {
		whID = "default"
	}
	return fmt.Sprintf("DRF-IN-%s-%s", stID, whID)
}

func (s *Server) handleGetActiveDraft(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	id := s.activeDraftID(r)
	d, err := s.loadOrInitDraft(r, id)
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	_ = s.saveDraft(r, sess, d)
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handlePutActiveDraft(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "inbound.allocate") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "当前角色无入库草稿修改权限")
		return
	}
	var d nlu.InboundDraft
	if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
		writeErr(w, http.StatusBadRequest, ledger.ErrInvalidInput, "草稿格式非法")
		return
	}
	if d.DraftID == "" {
		d.DraftID = s.activeDraftID(r)
	}
	if d.Deltas == nil {
		d.Deltas = map[string]int64{}
	}
	if d.Unallocated == nil {
		d.Unallocated = map[string]int64{}
	}
	d.ConfirmToken = ""
	d.FSM = "DRAFT_EDITING"
	if err := s.saveDraft(r, sess, d); err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handlePatchDraft(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "inbound.allocate") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "当前角色无入库数量修改权限")
		return
	}
	id := r.PathValue("id")
	var env nlu.PatchEnvelope
	if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
		writeErr(w, http.StatusBadRequest, ledger.ErrInvalidInput, "补丁格式非法")
		return
	}
	if env.DraftID == "" {
		env.DraftID = id
	}
	d, err := s.loadOrInitDraft(r, id)
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	res := nlu.ApplyWithFence(d, env)
	if res.Applied {
		_ = s.saveDraft(r, sess, res.Draft)
		s.logTrace(r, sess.Role, "PATCH", fmt.Sprintf("rev=%d", res.Draft.DraftRev))
	} else {
		s.logTrace(r, sess.Role, "FENCE_DROP", res.Reason)
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUndoDraft(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "inbound.allocate") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无权限")
		return
	}
	d, _ := s.loadOrInitDraft(r, r.PathValue("id"))
	next, ok := nlu.Undo(d)
	if ok {
		_ = s.saveDraft(r, sess, next)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": ok, "draft": next})
}

func (s *Server) handleRedoDraft(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "inbound.allocate") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无权限")
		return
	}
	d, _ := s.loadOrInitDraft(r, r.PathValue("id"))
	next, ok := nlu.Redo(d)
	if ok {
		_ = s.saveDraft(r, sess, next)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": ok, "draft": next})
}

func (s *Server) handleValidatePreview(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "inbound.allocate") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "当前角色无入库预检权限")
		return
	}
	id := r.PathValue("id")
	stID, whID := s.storeWhOf(r)
	d, err := s.loadOrInitDraft(r, id)
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	pv, err := s.CommitSvc.ValidatePreview(r.Context(), bookOf(r), stID, whID, d)
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	d.ConfirmToken = pv.ConfirmToken
	d.FSM = "AWAITING_CONFIRM"
	_ = s.saveDraft(r, sess, d)
	s.logTrace(r, sess.Role, "PREVIEW", pv.ConfirmToken)
	writeSanitized(w, sess.Role, http.StatusOK, pv)
}

func (s *Server) handleCommitInbound(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "inbound.allocate") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "当前角色无入库过账权限")
		return
	}
	id := r.PathValue("id")
	stID, whID := s.storeWhOf(r)
	var req struct {
		ConfirmToken string `json:"confirmToken"`
		Simulate409  bool   `json:"simulate409"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	d, err := s.loadOrInitDraft(r, id)
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	idem := r.Header.Get("X-Idempotency-Key")
	if idem == "" {
		idem = "idem-" + uuid.NewString()[:12]
	}
	res, err := s.CommitSvc.CommitInbound(r.Context(), bookOf(r), stID, whID, idem, req.ConfirmToken, sess.Username, d, req.Simulate409)
	if err != nil {
		s.logTrace(r, sess.Role, "COMMIT_ERR", err.Error())
		writeLedgerErr(w, err)
		return
	}
	// Reset draft & undo stack after commit.
	cleared := nlu.NewInboundDraft(id, d.SpuID, d.Color, d.PORef)
	cleared.DraftRev = d.DraftRev + 1
	_ = s.saveDraft(r, sess, cleared)
	s.logTrace(r, sess.Role, "COMMIT_OK", fmt.Sprintf("%s +%d", res.BatchNo, res.TotalQty))
	writeJSON(w, http.StatusOK, map[string]any{"result": res, "draft": cleared})
}

func (s *Server) handleNLUParse(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var req struct {
		Text    string           `json:"text"`
		CurView string           `json:"curView"`
		Context nlu.ParseContext `json:"context"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, ledger.ErrInvalidInput, "请求体非法")
		return
	}
	parsed := nlu.ParseLocalNLU(req.Text, req.Context)
	vops := make([]auth.VoiceOp, len(parsed.Ops))
	for i, o := range parsed.Ops {
		vops[i] = auth.VoiceOp{Op: o.Op, TargetView: o.TargetView, Field: o.Field}
	}
	perm := auth.CheckVoicePermission(sess.Role, vops, req.CurView)
	if !perm.Allowed {
		s.logTrace(r, sess.Role, perm.Code, perm.Message)
		writeJSON(w, http.StatusForbidden, map[string]any{"allowed": false, "businessCode": perm.Code, "message": perm.Message})
		return
	}
	s.logTrace(r, sess.Role, "NLU_RULE", parsed.MatchedRule)
	writeJSON(w, http.StatusOK, map[string]any{"allowed": true, "parsed": parsed})
}

func (s *Server) handleParties(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if sess.Role == "observation-ops" {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "观察账号无客户读取权限")
		return
	}
	list, err := s.Ledger.ListParties(r.Context(), bookOf(r))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeSanitized(w, sess.Role, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleSalesCommit(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "sales.confirm") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无销售开单权限")
		return
	}
	var req struct {
		PartyID            string                  `json:"partyId"`
		Items              []ledger.SalesLineInput `json:"items"`
		DiscountCents      int64                   `json:"discountCents"`
		DispatchNow        bool                    `json:"dispatchNow"`
		AllowNegativeStock bool                    `json:"allowNegativeStock"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, ledger.ErrInvalidInput, "请求体非法")
		return
	}
	if req.DispatchNow && !auth.CanPerformAction(sess.Role, "shipment.dispatch") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "当前角色无出库发货权限，请仅占货并通知仓库")
		return
	}
	stID, whID := s.storeWhOf(r)
	res, err := s.Ledger.CommitSales(r.Context(), ledger.SalesCommitRequest{
		BookMode: bookOf(r), StoreID: stID, WarehouseID: whID,
		PartyID: req.PartyID, Items: req.Items, DiscountCents: req.DiscountCents,
		DispatchNow: req.DispatchNow, AllowNegativeStock: req.AllowNegativeStock,
		CallerCanWholesale: auth.GetRoleProfile(sess.Role).CanSeeWholesale, Actor: sess.Username,
	})
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	s.logTrace(r, sess.Role, "SALES_OK", res.SoNo)
	writeSanitized(w, sess.Role, http.StatusOK, res)
}

func (s *Server) handleListAfterSales(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if sess.Role == "observation-ops" {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "观察账号无权限")
		return
	}
	list, err := s.Ledger.ListAfterSales(r.Context(), bookOf(r))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeSanitized(w, sess.Role, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleCreateAfterSales(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "after_sales.apply") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无售后申请权限")
		return
	}
	var as ledger.AfterSalesOrder
	if err := json.NewDecoder(r.Body).Decode(&as); err != nil {
		writeErr(w, http.StatusBadRequest, ledger.ErrInvalidInput, "请求体非法")
		return
	}
	created, err := s.Ledger.CreateAfterSales(r.Context(), bookOf(r), as)
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	s.logTrace(r, sess.Role, "AS_CREATE", created.AsNo)
	writeJSON(w, http.StatusOK, created)
}

func (s *Server) handleInspectAfterSales(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "after_sales.inspect") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无退货验货权限")
		return
	}
	var req struct {
		Good bool `json:"good"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	stID, whID := s.storeWhOf(r)
	as, err := s.Ledger.InspectAfterSales(r.Context(), bookOf(r), stID, whID, r.PathValue("id"), req.Good)
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	s.logTrace(r, sess.Role, "AS_INSPECT", as.AsNo)
	writeJSON(w, http.StatusOK, as)
}

func (s *Server) handleCloseAfterSales(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "after_sales.close") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无售后结单权限")
		return
	}
	as, err := s.Ledger.CloseAfterSales(r.Context(), bookOf(r), r.PathValue("id"))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	s.logTrace(r, sess.Role, "AS_CLOSE", as.AsNo)
	writeJSON(w, http.StatusOK, as)
}

func (s *Server) handleListPO(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.GetRoleProfile(sess.Role).CanSeeCost && sess.Role != "store-owner" && sess.Role != "buyer" {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无采购单查看权限")
		return
	}
	list, err := s.Ledger.ListPurchaseOrders(r.Context(), bookOf(r))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeSanitized(w, sess.Role, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleConfirmPO(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "purchase.confirm") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无采购确认权限")
		return
	}
	po, err := s.Ledger.ConfirmPurchaseOrder(r.Context(), bookOf(r), r.PathValue("no"))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	s.logTrace(r, sess.Role, "PO_CONFIRM", po.No)
	writeJSON(w, http.StatusOK, po)
}

func (s *Server) handlePendingPrice(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "purchase.patch_price") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无后补进价权限")
		return
	}
	list, err := s.Ledger.ListPendingPriceLines(r.Context(), bookOf(r))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeSanitized(w, sess.Role, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handlePatchPrice(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "purchase.patch_price") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无后补进价权限")
		return
	}
	var req struct {
		UnitPriceCents int64  `json:"unitPriceCents"`
		Yuan           string `json:"yuan"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	cents := req.UnitPriceCents
	if cents <= 0 && req.Yuan != "" {
		var err error
		cents, err = nlu.ParseYuanToCents(req.Yuan)
		if err != nil {
			writeErr(w, http.StatusBadRequest, ledger.ErrInvalidInput, "金额格式非法")
			return
		}
	}
	res, err := s.Ledger.PatchUnitPrice(r.Context(), bookOf(r), r.PathValue("key"), cents)
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	s.logTrace(r, sess.Role, "PRICE_PATCH", res.Key)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleChangeBarcode(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "sku.change_barcode") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无条码变更权限")
		return
	}
	var req struct {
		Barcode string `json:"barcode"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	st, err := s.Ledger.ChangeBarcode(r.Context(), bookOf(r), r.PathValue("id"), req.Barcode)
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	s.logTrace(r, sess.Role, "BARCODE", st.Barcode)
	writeSanitized(w, sess.Role, http.StatusOK, st)
}

func (s *Server) handleListShipments(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "shipment.dispatch") && sess.Role != "readonly-auditor" {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无发货包裹查看权限")
		return
	}
	list, err := s.Ledger.ListShipments(r.Context(), bookOf(r))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handlePackShipment(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "shipment.dispatch") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无打包权限")
		return
	}
	sh, err := s.Ledger.PackShipment(r.Context(), bookOf(r), r.PathValue("no"))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sh)
}

func (s *Server) handleDispatchShipment(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "shipment.dispatch") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无出库发货权限")
		return
	}
	stID, whID := s.storeWhOf(r)
	sh, snap, err := s.Ledger.DispatchShipment(r.Context(), bookOf(r), stID, whID, r.PathValue("no"))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	s.logTrace(r, sess.Role, "DISPATCH", sh.ShpNo)
	writeJSON(w, http.StatusOK, map[string]any{"shipment": sh, "printSnapshot": snap})
}

func (s *Server) handleListVouchers(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "payment.confirm") && sess.Role != "readonly-auditor" {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无收付凭证查看权限")
		return
	}
	list, err := s.Ledger.ListVouchers(r.Context(), bookOf(r))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleConfirmVoucher(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "payment.confirm") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无收付核销权限")
		return
	}
	var v ledger.PaymentVoucher
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		writeErr(w, http.StatusBadRequest, ledger.ErrInvalidInput, "请求体非法")
		return
	}
	res, err := s.Ledger.ConfirmVoucher(r.Context(), bookOf(r), v)
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	s.logTrace(r, sess.Role, "PAY_CONFIRM", res.No)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleReverseVoucher(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "payment.reverse") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无红字冲销权限")
		return
	}
	res, err := s.Ledger.ReverseVoucher(r.Context(), bookOf(r), r.PathValue("no"))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	s.logTrace(r, sess.Role, "PAY_REVERSE", res.No)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAuditHealth(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "ledger.audit") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无账实巡检权限")
		return
	}
	res, err := s.Ledger.AuditHealth(r.Context(), bookOf(r))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleOpsOverview(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if !auth.CanPerformAction(sess.Role, "obs.read") {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "无运行观察权限")
		return
	}
	res, err := s.Ledger.OpsOverview(r.Context(), bookOf(r))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	if sess.Role == "observation-ops" {
		writeErr(w, http.StatusForbidden, "ERR_FORBIDDEN", "观察账号无业务单据明细权限")
		return
	}
	list, err := s.Ledger.ListHistory(r.Context(), bookOf(r))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeSanitized(w, sess.Role, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleQuota(w http.ResponseWriter, _ *http.Request, _ *auth.Session) {
	writeJSON(w, http.StatusOK, s.Quota.AllStatuses())
}

func (s *Server) handleQuotaSimulate(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	var req struct {
		Provider     string `json:"provider"`
		RemainingPct *int   `json:"remainingPct"`
		Trip429      bool   `json:"trip429"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Provider == "" {
		req.Provider = "asr"
	}
	if req.Trip429 {
		s.Quota.TripOn429(req.Provider)
		s.logTrace(r, sess.Role, "QUOTA_429", req.Provider)
	} else if req.RemainingPct != nil {
		s.Quota.SetRemainingPct(req.Provider, *req.RemainingPct)
	}
	writeJSON(w, http.StatusOK, s.Quota.AllStatuses())
}

func (s *Server) handleDemoReset(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	_ = s.Ledger.ResetDemo(r.Context())
	_ = s.Store.ResetDemo()
	s.logTrace(r, sess.Role, "DEMO_RESET", "练习实例与 demo_bff.db 已重置")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleTraces(w http.ResponseWriter, r *http.Request, sess *auth.Session) {
	list, err := s.Store.ListTraces(bookOf(r))
	if err != nil {
		writeLedgerErr(w, err)
		return
	}
	writeSanitized(w, sess.Role, http.StatusOK, map[string]any{"items": list})
}
