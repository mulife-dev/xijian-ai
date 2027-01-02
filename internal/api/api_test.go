package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/mulife-dev/xijian-ai/internal/ai"
	"github.com/mulife-dev/xijian-ai/internal/auth"
	"github.com/mulife-dev/xijian-ai/internal/ledger"
	"github.com/mulife-dev/xijian-ai/internal/service"
	"github.com/mulife-dev/xijian-ai/internal/store"
)

func newTestServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	ds, err := store.OpenDualStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ds.Close() })
	ml := ledger.NewMockAdapter()
	srv := &Server{
		Sessions:  auth.NewSessionManager(),
		Store:     ds,
		Ledger:    ml,
		CommitSvc: &service.CommitService{Store: ds, Ledger: ml},
		Media:     service.NewMediaBridge(t.TempDir()),
		Quota:     ai.NewQuotaGuard(ai.DefaultQuotaConfig()),
		Embedder:  ai.MockVisualEmbedder{},
		VLM:       ai.MockVLMComparator{},
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts
}

func login(t *testing.T, baseURL, user string) string {
	t.Helper()
	body := `{"username":"` + user + `","password":"123456"}`
	resp, err := http.Post(baseURL+"/api/xijian/v1/auth/login", "application/json", strings.NewReader(body))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("login %s failed: status=%v err=%v", user, resp, err)
	}
	defer resp.Body.Close()
	var data map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&data)
	return data["token"].(string)
}

func doReq(t *testing.T, method, url, token, body string, extra map[string]string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	buf := new(bytes.Buffer)
	_, _ = buf.ReadFrom(resp.Body)
	_ = resp.Body.Close()
	return resp, buf.String()
}

func TestT15_CostIsolationAndRole403(t *testing.T) {
	_, ts := newTestServer(t)

	// Unauthenticated blocked
	resp, _ := doReq(t, "GET", ts.URL+"/api/xijian/v1/catalog", "", "", nil)
	if resp.StatusCode != 401 {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}

	salesTok := login(t, ts.URL, "sales")
	resp, body := doReq(t, "GET", ts.URL+"/api/xijian/v1/catalog", salesTok, "", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200, got %d %s", resp.StatusCode, body)
	}
	if strings.Contains(body, "costPriceCents") || strings.Contains(body, "wholesalePriceCents") {
		t.Fatalf("T15 FAILED: retail-sales leaked cost/wholesale: %s", body)
	}

	// Cross-role 403 enforcement
	resp, _ = doReq(t, "POST", ts.URL+"/api/xijian/v1/drafts/DRF-1/commit", salesTok, `{"confirmToken":"x"}`, map[string]string{"X-Idempotency-Key": "k"})
	if resp.StatusCode != 403 {
		t.Fatalf("retail-sales commit inbound must be 403, got %d", resp.StatusCode)
	}
	resp, _ = doReq(t, "POST", ts.URL+"/api/xijian/v1/sales/commit", salesTok, `{"partyId":"PTY-01","dispatchNow":true,"items":[{"spuId":"SPU-01","color":"黑色","sizeSystem":"alpha","sizeRaw":"S","qty":1}]}`, nil)
	if resp.StatusCode != 403 {
		t.Fatalf("retail-sales dispatchNow must be 403, got %d", resp.StatusCode)
	}

	opsTok := login(t, ts.URL, "ops")
	resp, _ = doReq(t, "GET", ts.URL+"/api/xijian/v1/catalog", opsTok, "", nil)
	if resp.StatusCode != 403 {
		t.Fatalf("observation-ops catalog must be 403, got %d", resp.StatusCode)
	}
	resp, _ = doReq(t, "GET", ts.URL+"/api/xijian/v1/ops/overview", opsTok, "", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("observation-ops overview must be 200, got %d", resp.StatusCode)
	}
}

func TestEndToEndInboundAndDemoIsolation(t *testing.T) {
	_, ts := newTestServer(t)
	ownerTok := login(t, ts.URL, "owner")

	_, draftBody := doReq(t, "GET", ts.URL+"/api/xijian/v1/drafts/active", ownerTok, "", nil)
	var draft map[string]any
	_ = json.Unmarshal([]byte(draftBody), &draft)
	did := draft["draftId"].(string)

	// Validate-preview -> commit
	resp, pvBody := doReq(t, "POST", ts.URL+"/api/xijian/v1/drafts/"+did+"/validate-preview", ownerTok, "{}", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("preview failed: %d %s", resp.StatusCode, pvBody)
	}
	var pv map[string]any
	_ = json.Unmarshal([]byte(pvBody), &pv)
	tok := pv["confirmToken"].(string)

	resp, cBody := doReq(t, "POST", ts.URL+"/api/xijian/v1/drafts/"+did+"/commit", ownerTok, `{"confirmToken":"`+tok+`"}`, map[string]string{"X-Idempotency-Key": "e2e-k1"})
	if resp.StatusCode != 200 {
		t.Fatalf("commit failed: %d %s", resp.StatusCode, cBody)
	}

	// Demo reset does not touch prod history
	resp, prodBefore := doReq(t, "GET", ts.URL+"/api/xijian/v1/history", ownerTok, "", map[string]string{"X-Book-Mode": "prod"})
	if resp.StatusCode != 200 {
		t.Fatalf("history failed")
	}
	_, _ = doReq(t, "POST", ts.URL+"/api/xijian/v1/demo/reset", ownerTok, "{}", map[string]string{"X-Book-Mode": "demo"})
	_, prodAfter := doReq(t, "GET", ts.URL+"/api/xijian/v1/history", ownerTok, "", map[string]string{"X-Book-Mode": "prod"})
	if prodBefore != prodAfter {
		t.Fatalf("demo reset affected prod history")
	}
}

func TestVoiceWebSocketProtocolAndFence(t *testing.T) {
	_, ts := newTestServer(t)
	salesTok := login(t, ts.URL, "sales")
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/xijian/v1/voice/ws?token=" + salesTok
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}
	defer conn.Close()

	_ = conn.WriteJSON(map[string]any{"type": "session_start", "draft_id": "D1", "draft_rev": 3, "view_context": "sales"})
	var ready map[string]any
	if err := conn.ReadJSON(&ready); err != nil || ready["type"] != "session_ready" {
		t.Fatalf("expected session_ready, got %v err=%v", ready, err)
	}

	// Retail sales speaking inbound edit must receive CAS error
	_ = conn.WriteJSON(map[string]any{"type": "utterance", "seq": 1, "text": "M 再加 2 件"})
	var gotErr bool
	for i := 0; i < 4; i++ {
		var msg map[string]any
		if err := conn.ReadJSON(&msg); err != nil {
			break
		}
		if msg["type"] == "error" && msg["code"] == "CAS_DENIED_ACTION" {
			gotErr = true
			break
		}
	}
	if !gotErr {
		t.Fatalf("expected CAS_DENIED_ACTION for retail-sales inbound voice command")
	}
}

func TestReadinessSubPathAndSSOConfig(t *testing.T) {
	srv, ts := newTestServer(t)

	// Root readiness & liveness
	for _, p := range []string{"/health/ready", "/health/live", "/xijian/health/ready", "/xijian/api/xijian/v1/health"} {
		resp, body := doReq(t, "GET", ts.URL+p, "", "", nil)
		if resp.StatusCode != 200 || !strings.Contains(body, `"status":"ok"`) {
			t.Fatalf("GET %s expected 200 ok, got %d %s", p, resp.StatusCode, body)
		}
	}

	// /xijian redirects 301 to /xijian/ preserving query string
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noRedirect.Get(ts.URL + "/xijian?foo=1")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMovedPermanently || resp.Header.Get("Location") != "/xijian/?foo=1" {
		t.Fatalf("expected 301 to /xijian/?foo=1, got %d Location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}

	// SSO disabled by default
	resp, body := doReq(t, "GET", ts.URL+"/api/xijian/v1/auth/sso-config", "", "", nil)
	if resp.StatusCode != 200 || !strings.Contains(body, `"ssoEnabled":false`) {
		t.Fatalf("expected ssoEnabled:false, got %d %s", resp.StatusCode, body)
	}

	// SSO enabled when issuer and client ID are configured
	srv.SSO = SSOConfig{
		OAuthIssuer:     "https://auth.example.invalid",
		OAuthClientID:   "client-xijian-spa",
		TargetNamespace: "store-alpha",
		BasePath:        "/xijian",
	}
	resp, body = doReq(t, "GET", ts.URL+"/xijian/api/xijian/v1/auth/sso-config", "", "", nil)
	if resp.StatusCode != 200 || !strings.Contains(body, `"ssoEnabled":true`) || !strings.Contains(body, `"oauthClientNamespace":"store-alpha"`) {
		t.Fatalf("expected ssoEnabled:true with namespace, got %d %s", resp.StatusCode, body)
	}

	// Dynamic stores endpoint
	tok := login(t, ts.URL, "owner")
	resp, body = doReq(t, "GET", ts.URL+"/api/xijian/v1/stores", tok, "", nil)
	if resp.StatusCode != 200 || !strings.Contains(body, `"storeId":"S1"`) || !strings.Contains(body, `"ledgerMode":"mock"`) {
		t.Fatalf("expected stores response, got %d %s", resp.StatusCode, body)
	}
}
