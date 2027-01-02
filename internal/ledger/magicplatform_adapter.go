package ledger

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultClearLedgerAppKey = "clearledger"
	defaultEntityPkgPath     = "/clearLedger"
	maxSourcePages           = 20
	panelSessionCookieName   = "magicpanel_app_session"
)

var (
	bizCodeExtractRe = regexp.MustCompile(`\b(ERR_[A-Z0-9_]{2,48})\b`)
	opIDHexRe        = regexp.MustCompile(`^[a-f0-9]{32}$`)
)

// MagicPlatformConfig configures the live ClearLedger runtime adapter.
type MagicPlatformConfig struct {
	ProdURL               string
	DemoURL               string
	ProdDeploymentID      string
	DemoDeploymentID      string
	AppKey                string
	InsecureTLS           bool
	FallbackSessionCookie string // optional test-only cookie value; never logged
	HTTPClient            *http.Client
}

// runtimeIdentity must preserve exact field order for X-Magic-Expected-Installation.
type runtimeIdentity struct {
	Namespace              string `json:"namespace"`
	DeploymentID           string `json:"deploymentId"`
	InstallationID         string `json:"installationId"`
	RuntimeApplicationUUID string `json:"runtimeApplicationUuid"`
	Generation             int64  `json:"generation"`
	ExecutionEpoch         int64  `json:"executionEpoch"`
	ArtifactDigest         string `json:"artifactDigest"`
}

type cachedRuntime struct {
	identity       runtimeIdentity
	expectedHeader string
	sourcePageSize map[string]int
	fetchedAt      time.Time
}

// MagicPlatformAdapter connects xijian-ai BFF to live ClearLedger model-driven instances
// via the platform runtime proxy API (/api/v1/web/proxy/apps/...).
type MagicPlatformAdapter struct {
	ProdURL          string
	DemoURL          string
	ProdDeploymentID string
	DemoDeploymentID string
	AppKey           string
	FallbackCookie   string
	Client           *http.Client

	mu       sync.RWMutex
	runtimes map[string]*cachedRuntime
	nowFunc  func() time.Time
}

// NewMagicPlatformAdapter creates an adapter with simple prod/demo URLs.
func NewMagicPlatformAdapter(prodURL, demoURL string) *MagicPlatformAdapter {
	return NewMagicPlatformAdapterWithConfig(MagicPlatformConfig{
		ProdURL: prodURL,
		DemoURL: demoURL,
	})
}

// NewMagicPlatformAdapterWithConfig creates a configured live ClearLedger adapter.
func NewMagicPlatformAdapterWithConfig(cfg MagicPlatformConfig) *MagicPlatformAdapter {
	appKey := strings.TrimSpace(cfg.AppKey)
	if appKey == "" {
		appKey = defaultClearLedgerAppKey
	}
	client := cfg.HTTPClient
	if client == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		if cfg.InsecureTLS {
			if tr.TLSClientConfig == nil {
				tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // controlled private-CA env flag
			} else {
				tr.TLSClientConfig.InsecureSkipVerify = true //nolint:gosec // controlled private-CA env flag
			}
		}
		client = &http.Client{Timeout: 15 * time.Second, Transport: tr}
	}
	return &MagicPlatformAdapter{
		ProdURL:          strings.TrimRight(strings.TrimSpace(cfg.ProdURL), "/"),
		DemoURL:          strings.TrimRight(strings.TrimSpace(cfg.DemoURL), "/"),
		ProdDeploymentID: strings.TrimSpace(cfg.ProdDeploymentID),
		DemoDeploymentID: strings.TrimSpace(cfg.DemoDeploymentID),
		AppKey:           appKey,
		FallbackCookie:   strings.TrimSpace(cfg.FallbackSessionCookie),
		Client:           client,
		runtimes:         map[string]*cachedRuntime{},
		nowFunc:          time.Now,
	}
}

func (a *MagicPlatformAdapter) targetForBook(bookMode string) (baseURL, depID string, err error) {
	if bookMode == "demo" {
		if a.DemoURL == "" {
			return "", "", NewBizError(ErrInvalidState, "未配置物理隔离的练习账 ClearLedger 实例，严禁写入正式账", nil)
		}
		return a.DemoURL, a.DemoDeploymentID, nil
	}
	if a.ProdURL == "" {
		return "", "", NewBizError(ErrInvalidState, "未配置正式账 ClearLedger 地址 (CLEARLEDGER_PROD_URL)", nil)
	}
	return a.ProdURL, a.ProdDeploymentID, nil
}

func (a *MagicPlatformAdapter) sessionCookie(ctx context.Context) string {
	raw := strings.TrimSpace(PanelSessionFromContext(ctx))
	if raw == "" {
		raw = a.FallbackCookie
	}
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "=") {
		return raw
	}
	return panelSessionCookieName + "=" + raw
}

func encodeExpectedHeader(id runtimeIdentity) (string, error) {
	raw, err := json.Marshal(id)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func opIDFromSeed(seed string) string {
	seed = strings.TrimSpace(seed)
	if opIDHexRe.MatchString(seed) {
		return seed
	}
	if seed == "" {
		buf := make([]byte, 16)
		_, _ = rand.Read(buf)
		return hex.EncodeToString(buf)
	}
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:16])
}

func (a *MagicPlatformAdapter) doJSON(ctx context.Context, method, fullURL string, reqBody any, extraHeaders map[string]string) (map[string]any, int, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		buf, err := json.Marshal(reqBody)
		if err != nil {
			return nil, 0, err
		}
		bodyReader = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// Never forward Authorization Bearer header to /api/v1/web/proxy/apps/... endpoints.
	if ck := a.sessionCookie(ctx); ck != "" {
		req.Header.Set("Cookie", ck)
	}
	for k, v := range extraHeaders {
		if v != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := a.Client.Do(req)
	if err != nil {
		return nil, 0, NewBizError(ErrInvalidState, "连接 ClearLedger 失败: "+err.Error(), nil)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return nil, resp.StatusCode, err
	}

	var env map[string]any
	if len(bytes.TrimSpace(raw)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&env); err != nil {
			if resp.StatusCode >= 400 {
				return nil, resp.StatusCode, mapHTTPError(resp.StatusCode, strings.TrimSpace(string(raw)), nil)
			}
			return nil, resp.StatusCode, fmt.Errorf("ClearLedger 响应 JSON 解析失败: %w", err)
		}
	}
	if resp.StatusCode >= 400 {
		return env, resp.StatusCode, extractEnvelopeError(resp.StatusCode, env, string(raw))
	}
	if env != nil {
		if errObj, has := env["error"]; has && errObj != nil {
			return env, resp.StatusCode, extractEnvelopeError(resp.StatusCode, env, string(raw))
		}
	}
	return env, resp.StatusCode, nil
}

func mapHTTPError(status int, msg string, details map[string]any) error {
	if msg == "" {
		msg = fmt.Sprintf("ClearLedger 请求失败 (HTTP %d)", status)
	}
	if m := bizCodeExtractRe.FindStringSubmatch(msg); len(m) > 1 {
		return NewBizError(m[1], msg, details)
	}
	switch status {
	case http.StatusUnauthorized:
		return NewBizError("ERR_UNAUTHORIZED", "平台会话已失效，请重新登录（ClearLedger HTTP 401）", details)
	case http.StatusForbidden:
		return NewBizError("ERR_FORBIDDEN", "当前平台账号缺少 ClearLedger 动作或数据权限: "+msg, details)
	case http.StatusConflict:
		return NewBizError(ErrVersionConflict, msg, details)
	default:
		return NewBizError(ErrInvalidState, msg, details)
	}
}

func extractEnvelopeError(status int, env map[string]any, fallback string) error {
	msg := strings.TrimSpace(fallback)
	var details map[string]any
	if env != nil {
		if eMap, ok := env["error"].(map[string]any); ok {
			if m := valString(eMap["message"]); m != "" {
				msg = m
			}
			if d, ok := eMap["details"].(map[string]any); ok {
				details = d
				if bc := valString(d["businessCode"]); bc != "" {
					return NewBizError(bc, msg, details)
				}
			}
			code := valInt64(eMap["code"])
			if code == 401 || code == 16 {
				return NewBizError("ERR_UNAUTHORIZED", msg, details)
			}
			if code == 403 || code == 5 {
				return NewBizError("ERR_FORBIDDEN", msg, details)
			}
			if code == 409 {
				return NewBizError(ErrVersionConflict, msg, details)
			}
		} else if m := valString(env["message"]); m != "" {
			msg = m
		}
		if bc := valString(env["businessCode"]); bc != "" {
			return NewBizError(bc, msg, details)
		}
	}
	return mapHTTPError(status, msg, details)
}

func (a *MagicPlatformAdapter) ensureRuntime(ctx context.Context, bookMode string, force bool) (*cachedRuntime, string, error) {
	baseURL, depID, err := a.targetForBook(bookMode)
	if err != nil {
		return nil, "", err
	}
	if !force {
		a.mu.RLock()
		rt, ok := a.runtimes[bookMode]
		a.mu.RUnlock()
		if ok && a.nowFunc().Sub(rt.fetchedAt) < 2*time.Minute {
			return rt, baseURL, nil
		}
	}
	q := ""
	if depID != "" {
		q = "?deploymentId=" + url.QueryEscape(depID)
	}
	endpoint := fmt.Sprintf("%s/api/v1/web/proxy/apps/application/runtimes/%s%s", baseURL, url.PathEscape(a.AppKey), q)
	env, _, err := a.doJSON(ctx, http.MethodGet, endpoint, nil, nil)
	if err != nil {
		return nil, "", err
	}
	val, ok := env["value"].(map[string]any)
	if !ok {
		return nil, "", NewBizError(ErrInvalidState, "ClearLedger 运行态元数据缺少 value 字段", nil)
	}
	riMap, ok := val["readIdentity"].(map[string]any)
	if !ok {
		return nil, "", NewBizError(ErrInvalidState, "ClearLedger 运行态元数据缺少 readIdentity", nil)
	}
	ri := runtimeIdentity{
		Namespace:              valString(riMap["namespace"]),
		DeploymentID:           valString(riMap["deploymentId"]),
		InstallationID:         valString(riMap["installationId"]),
		RuntimeApplicationUUID: valString(riMap["runtimeApplicationUuid"]),
		Generation:             valInt64(riMap["generation"]),
		ExecutionEpoch:         valInt64(riMap["executionEpoch"]),
		ArtifactDigest:         valString(riMap["artifactDigest"]),
	}
	if ri.DeploymentID == "" || ri.InstallationID == "" {
		return nil, "", NewBizError(ErrInvalidState, "ClearLedger readIdentity 身份不完整", nil)
	}
	expHdr, err := encodeExpectedHeader(ri)
	if err != nil {
		return nil, "", err
	}
	pageSizes := map[string]int{}
	if pagesMap, ok := val["pages"].(map[string]any); ok {
		if dsList, ok := pagesMap["dataSources"].([]any); ok {
			for _, rawDS := range dsList {
				ds, ok := rawDS.(map[string]any)
				if !ok {
					continue
				}
				k := valString(ds["key"])
				if pag, ok := ds["pagination"].(map[string]any); ok {
					ps := int(valInt64(pag["defaultPageSize"]))
					maxPS := int(valInt64(pag["maxPageSize"]))
					if ps <= 0 {
						ps = maxPS
					}
					if maxPS > 0 && ps > maxPS {
						ps = maxPS
					}
					if ps > 0 {
						pageSizes[k] = ps
					}
				}
			}
		}
	}
	rt := &cachedRuntime{
		identity:       ri,
		expectedHeader: expHdr,
		sourcePageSize: pageSizes,
		fetchedAt:      a.nowFunc(),
	}
	a.mu.Lock()
	a.runtimes[bookMode] = rt
	a.mu.Unlock()
	return rt, baseURL, nil
}

func (a *MagicPlatformAdapter) querySourceAll(ctx context.Context, bookMode, sourceKey string) ([]map[string]any, error) {
	rt, baseURL, err := a.ensureRuntime(ctx, bookMode, false)
	if err != nil {
		return nil, err
	}
	pageSize := rt.sourcePageSize[sourceKey]
	if pageSize <= 0 {
		pageSize = 50
	}
	endpoint := fmt.Sprintf("%s/api/v1/web/proxy/apps/page/sources/?application=%s&deploymentId=%s",
		baseURL, url.QueryEscape(a.AppKey), url.QueryEscape(rt.identity.DeploymentID))

	var allRows []map[string]any
	cursor := ""
	refreshed := false
	for page := 0; page < maxSourcePages; page++ {
		body := map[string]any{"sourceKey": sourceKey, "pageSize": pageSize}
		if cursor != "" {
			body["cursor"] = cursor
		}
		env, _, err := a.doJSON(ctx, http.MethodPost, endpoint, body, map[string]string{
			"X-Magic-Expected-Installation": rt.expectedHeader,
		})
		if err != nil {
			if !refreshed && isIdentityMismatch(err) {
				refreshed = true
				rt, baseURL, err = a.ensureRuntime(ctx, bookMode, true)
				if err != nil {
					return nil, err
				}
				endpoint = fmt.Sprintf("%s/api/v1/web/proxy/apps/page/sources/?application=%s&deploymentId=%s",
					baseURL, url.QueryEscape(a.AppKey), url.QueryEscape(rt.identity.DeploymentID))
				page--
				continue
			}
			return nil, err
		}
		outer, _ := env["value"].(map[string]any)
		if outer == nil {
			break
		}
		inner, _ := outer["value"].(map[string]any)
		if inner == nil {
			break
		}
		rawRows, _ := inner["rows"].([]any)
		for _, rr := range rawRows {
			rm, ok := rr.(map[string]any)
			if !ok {
				continue
			}
			allRows = append(allRows, decodePageSourceRow(rm))
		}
		hasMore, _ := outer["hasMore"].(bool)
		nextCursor := valString(outer["nextCursor"])
		if !hasMore || nextCursor == "" {
			break
		}
		cursor = nextCursor
	}
	return allRows, nil
}

func decodePageSourceRow(rm map[string]any) map[string]any {
	row := map[string]any{}
	if id := valString(rm["id"]); id != "" {
		row["id"] = id
	}
	if fields, ok := rm["fields"].([]any); ok {
		for _, f := range fields {
			fm, ok := f.(map[string]any)
			if !ok {
				continue
			}
			k := valString(fm["key"])
			if k == "" {
				continue
			}
			row[k] = decodeTypedScalar(fm["value"])
		}
	}
	return row
}

func decodeTypedScalar(raw any) any {
	m, ok := raw.(map[string]any)
	if !ok {
		return raw
	}
	switch valString(m["kind"]) {
	case "null":
		return nil
	case "string", "datetime":
		return valString(m["text"])
	case "boolean":
		b, _ := m["boolean"].(bool)
		return b
	case "integer", "decimal":
		return valString(m["number"])
	default:
		if s := valString(m["text"]); s != "" {
			return s
		}
		if n := valString(m["number"]); n != "" {
			return n
		}
		if b, ok := m["boolean"].(bool); ok {
			return b
		}
		return nil
	}
}

func isIdentityMismatch(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "版本不一致") ||
		strings.Contains(msg, "身份") ||
		strings.Contains(msg, "generation") ||
		strings.Contains(msg, "executionEpoch") ||
		strings.Contains(msg, "artifactDigest")
}

func (a *MagicPlatformAdapter) getEntity(ctx context.Context, bookMode, entityName, id string) (map[string]any, error) {
	rt, baseURL, err := a.ensureRuntime(ctx, bookMode, false)
	if err != nil {
		return nil, err
	}
	entityPath := entityName
	if !strings.HasPrefix(entityPath, "/") {
		entityPath = defaultEntityPkgPath + "/" + entityPath
	}
	endpoint := fmt.Sprintf("%s/api/v1/web/proxy/apps/entity/values/%s?application=%s&deploymentId=%s&entity=%s",
		baseURL, url.PathEscape(id), url.QueryEscape(a.AppKey), url.QueryEscape(rt.identity.DeploymentID), url.QueryEscape(entityPath))
	env, _, err := a.doJSON(ctx, http.MethodGet, endpoint, nil, map[string]string{
		"X-Magic-Expected-Installation": rt.expectedHeader,
	})
	if err != nil {
		return nil, err
	}
	v, _ := env["value"].(map[string]any)
	if v == nil {
		return nil, NewBizError(ErrInvalidInput, "记录不存在: "+entityName+"/"+id, nil)
	}
	return v, nil
}

type writeField struct {
	Name      string        `json:"name"`
	Value     any           `json:"value,omitempty"`
	HasValue  bool          `json:"-"`
	Reference *entityRefVal `json:"reference,omitempty"`
}

type entityRefVal struct {
	ID string `json:"id"`
}

func (wf writeField) MarshalJSON() ([]byte, error) {
	if wf.Reference != nil {
		return json.Marshal(map[string]any{"name": wf.Name, "reference": wf.Reference})
	}
	return json.Marshal(map[string]any{"name": wf.Name, "value": wf.Value})
}

func scalarField(name string, v any) writeField {
	return writeField{Name: name, Value: v, HasValue: true}
}

func refField(name, id string) writeField {
	return writeField{Name: name, Reference: &entityRefVal{ID: id}}
}

type writeReceipt struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

func (a *MagicPlatformAdapter) writeEntity(ctx context.Context, bookMode, entityName, operation, id, expectedVersion string, fields []writeField, opSeed string) (*writeReceipt, error) {
	rt, baseURL, err := a.ensureRuntime(ctx, bookMode, false)
	if err != nil {
		return nil, err
	}
	entityPath := entityName
	if !strings.HasPrefix(entityPath, "/") {
		entityPath = defaultEntityPkgPath + "/" + entityPath
	}
	if operation == "create" {
		id = ""
		expectedVersion = ""
	}
	payload := map[string]any{
		"apiVersion":      "magic.entity-value-write/v1",
		"operationId":     opIDFromSeed(opSeed),
		"identity":        rt.identity,
		"entity":          entityPath,
		"operation":       operation,
		"id":              id,
		"expectedVersion": expectedVersion,
		"fields":          fields,
	}
	endpoint := fmt.Sprintf("%s/api/v1/web/proxy/apps/entity/value/write/%s/execute/?application=%s&deploymentId=%s",
		baseURL, url.PathEscape(operation), url.QueryEscape(a.AppKey), url.QueryEscape(rt.identity.DeploymentID))
	env, _, err := a.doJSON(ctx, http.MethodPost, endpoint, payload, nil)
	if err != nil {
		return nil, err
	}
	v, _ := env["value"].(map[string]any)
	if v == nil {
		return nil, NewBizError(ErrInvalidState, "业务写入未返回回执", nil)
	}
	rec := &writeReceipt{
		ID:      valString(v["id"]),
		Version: valString(v["version"]),
	}
	if rec.Version == "" {
		rec.Version = "1"
	}
	return rec, nil
}

func (a *MagicPlatformAdapter) execEntityAction(ctx context.Context, bookMode, entityName, actionKey, id, expectedVersion string, directScript bool, fields []writeField, params map[string]any, opSeed string) (map[string]any, error) {
	rt, baseURL, err := a.ensureRuntime(ctx, bookMode, false)
	if err != nil {
		return nil, err
	}
	entityPath := entityName
	if !strings.HasPrefix(entityPath, "/") {
		entityPath = defaultEntityPkgPath + "/" + entityPath
	}
	if fields == nil {
		fields = []writeField{}
	}
	payload := map[string]any{
		"apiVersion":      "magic.entity-action/v1",
		"operationId":     opIDFromSeed(opSeed),
		"identity":        rt.identity,
		"entity":          entityPath,
		"action":          actionKey,
		"id":              id,
		"expectedVersion": expectedVersion,
		"fields":          fields,
	}
	if directScript {
		payload["directScript"] = true
	}
	if len(params) > 0 {
		payload["parameters"] = params
	}
	endpoint := fmt.Sprintf("%s/api/v1/web/proxy/apps/entity/action/execute/?application=%s&deploymentId=%s",
		baseURL, url.QueryEscape(a.AppKey), url.QueryEscape(rt.identity.DeploymentID))
	env, _, err := a.doJSON(ctx, http.MethodPost, endpoint, payload, nil)
	if err != nil {
		return nil, err
	}
	v, _ := env["value"].(map[string]any)
	if v == nil {
		return nil, NewBizError(ErrInvalidState, "业务动作未返回回执", nil)
	}
	return v, nil
}

func (a *MagicPlatformAdapter) execAppAction(ctx context.Context, bookMode, actionKey string, params map[string]any, opSeed string) (map[string]any, error) {
	rt, baseURL, err := a.ensureRuntime(ctx, bookMode, false)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"apiVersion":  "magic.application-action/v1",
		"operationId": opIDFromSeed(opSeed),
		"identity":    rt.identity,
		"action":      actionKey,
	}
	if len(params) > 0 {
		payload["parameters"] = params
	}
	endpoint := fmt.Sprintf("%s/api/v1/web/proxy/apps/application/action/execute/?application=%s&deploymentId=%s",
		baseURL, url.QueryEscape(a.AppKey), url.QueryEscape(rt.identity.DeploymentID))
	env, _, err := a.doJSON(ctx, http.MethodPost, endpoint, payload, nil)
	if err != nil {
		return nil, err
	}
	v, _ := env["value"].(map[string]any)
	if v == nil {
		return nil, NewBizError(ErrInvalidState, "应用动作未返回回执", nil)
	}
	return v, nil
}

func (a *MagicPlatformAdapter) queryObservation(ctx context.Context, bookMode, kind string) (int, error) {
	rt, baseURL, err := a.ensureRuntime(ctx, bookMode, false)
	if err != nil {
		return 0, err
	}
	endpoint := fmt.Sprintf("%s/api/v1/web/proxy/apps/application/%s/?application=%s&deploymentId=%s&pageNum=1&pageSize=50",
		baseURL, url.PathEscape(kind), url.QueryEscape(a.AppKey), url.QueryEscape(rt.identity.DeploymentID))
	env, _, err := a.doJSON(ctx, http.MethodGet, endpoint, nil, map[string]string{
		"X-Magic-Expected-Installation": rt.expectedHeader,
	})
	if err != nil {
		return 0, err
	}
	v, _ := env["value"].(map[string]any)
	if v == nil {
		return 0, nil
	}
	if pag, ok := v["pagination"].(map[string]any); ok {
		return int(valInt64(pag["total"])), nil
	}
	if vals, ok := v["values"].([]any); ok {
		return len(vals), nil
	}
	return 0, nil
}

// --- Value helpers (preserve 64-bit Snowflake ID precision) ---

func valString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatInt(int64(x), 10)
	case bool:
		return strconv.FormatBool(x)
	case map[string]any:
		if id, ok := x["id"]; ok {
			return valString(id)
		}
		if t, ok := x["text"]; ok {
			return valString(t)
		}
		if n, ok := x["number"]; ok {
			return valString(n)
		}
		return ""
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func valInt64(v any) int64 {
	switch x := v.(type) {
	case nil:
		return 0
	case int:
		return int64(x)
	case int64:
		return x
	case float64:
		return int64(x)
	case json.Number:
		n, err := x.Int64()
		if err == nil {
			return n
		}
		f, _ := x.Float64()
		return int64(f)
	case string:
		s := strings.TrimSpace(x)
		if s == "" || s == "—" {
			return 0
		}
		n, err := strconv.ParseInt(s, 10, 64)
		if err == nil {
			return n
		}
		f, _ := strconv.ParseFloat(s, 64)
		return int64(f)
	default:
		return valInt64(valString(v))
	}
}

func valBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return strings.EqualFold(strings.TrimSpace(x), "true")
	default:
		return false
	}
}

func refID(v any) string {
	return valString(v)
}

func todayStr() string {
	return time.Now().Format("2006-01-02")
}

func normalizeChannel(ch string) string {
	switch strings.TrimSpace(ch) {
	case "支付宝", "alipay":
		return "alipay"
	case "微信", "wechat":
		return "wechat"
	case "银行卡", "bank":
		return "bank"
	case "现金", "cash":
		return "cash"
	case "余额抵扣", "balance_offset":
		return "balance_offset"
	default:
		return "alipay"
	}
}

func displayChannel(ch string) string {
	switch strings.TrimSpace(ch) {
	case "alipay":
		return "支付宝"
	case "wechat":
		return "微信"
	case "bank":
		return "银行卡"
	case "cash":
		return "现金"
	case "balance_offset":
		return "余额抵扣"
	default:
		return ch
	}
}

func tierLabelOf(partyType, priceTier string) string {
	if partyType == "supplier" {
		return "供货商"
	}
	switch priceTier {
	case "wholesale_single":
		return "批发"
	case "wholesale_pack":
		return "拿货打包"
	case "vip":
		return "会员"
	default:
		return "零售"
	}
}

// --- 26 LedgerAdapter methods ---

func actionOutput(res map[string]any) map[string]any {
	if out, ok := res["output"].(map[string]any); ok {
		return out
	}
	if out, ok := res["result"].(map[string]any); ok {
		return out
	}
	return nil
}

func safePhoneTail(phone, explicitTail string) string {
	if t := strings.TrimSpace(explicitTail); t != "" && !strings.Contains(t, "*") {
		return t
	}
	p := strings.TrimSpace(phone)
	if p == "" || strings.Contains(p, "已脱敏") || strings.Contains(p, "*") {
		return ""
	}
	r := []rune(p)
	if len(r) >= 4 {
		return string(r[len(r)-4:])
	}
	return ""
}

func (a *MagicPlatformAdapter) ListStores(ctx context.Context, bookMode string) ([]StoreOption, error) {
	stores, err := a.querySourceAll(ctx, bookMode, "R-store")
	if err != nil {
		return nil, err
	}
	warehouses, err := a.querySourceAll(ctx, bookMode, "R-warehouse")
	if err != nil {
		return nil, err
	}
	bindings, _ := a.querySourceAll(ctx, bookMode, "R-storeWarehouseBinding")
	policies, _ := a.querySourceAll(ctx, bookMode, "R-storePolicy")

	storeMap := map[string]map[string]any{}
	for _, st := range stores {
		if valString(st["status"]) != "inactive" {
			storeMap[valString(st["id"])] = st
		}
	}
	whMap := map[string]map[string]any{}
	for _, wh := range warehouses {
		if valString(wh["status"]) != "inactive" {
			whMap[valString(wh["id"])] = wh
		}
	}
	allowNeg := map[string]bool{}
	for _, p := range policies {
		allowNeg[refID(p["storeId"])] = valBool(p["allowNegativeStock"])
	}

	out := make([]StoreOption, 0)
	for _, b := range bindings {
		if valString(b["status"]) == "inactive" {
			continue
		}
		sid := refID(b["storeId"])
		wid := refID(b["warehouseId"])
		st, okS := storeMap[sid]
		wh, okW := whMap[wid]
		if !okS || !okW {
			continue
		}
		out = append(out, StoreOption{
			StoreID:            sid,
			StoreCode:          valString(st["storeCode"]),
			StoreName:          valString(st["name"]),
			WarehouseID:        wid,
			WarehouseCode:      valString(wh["warehouseCode"]),
			WarehouseName:      valString(wh["name"]),
			AllowNegativeStock: allowNeg[sid],
			IsDefault:          valBool(b["isDefault"]),
		})
	}
	if len(out) == 0 && len(storeMap) > 0 && len(whMap) > 0 {
		var firstStore, firstWh map[string]any
		for _, s := range stores {
			if valString(s["status"]) != "inactive" {
				firstStore = s
				break
			}
		}
		for _, w := range warehouses {
			if valString(w["status"]) != "inactive" {
				firstWh = w
				break
			}
		}
		if firstStore != nil && firstWh != nil {
			sid := valString(firstStore["id"])
			out = append(out, StoreOption{
				StoreID:            sid,
				StoreCode:          valString(firstStore["storeCode"]),
				StoreName:          valString(firstStore["name"]),
				WarehouseID:        valString(firstWh["id"]),
				WarehouseCode:      valString(firstWh["warehouseCode"]),
				WarehouseName:      valString(firstWh["name"]),
				AllowNegativeStock: allowNeg[sid],
				IsDefault:          true,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsDefault != out[j].IsDefault {
			return out[i].IsDefault
		}
		return out[i].StoreCode < out[j].StoreCode
	})
	return out, nil
}

func (a *MagicPlatformAdapter) ListStyles(ctx context.Context, bookMode, q string) ([]Style, error) {
	spus, err := a.querySourceAll(ctx, bookMode, "R-spuStyle")
	if err != nil {
		return nil, err
	}
	skus, _ := a.querySourceAll(ctx, bookMode, "R-skuItem")
	aliases, _ := a.querySourceAll(ctx, bookMode, "R-styleAlias")
	prices, _ := a.querySourceAll(ctx, bookMode, "R-priceBook")
	parties, _ := a.querySourceAll(ctx, bookMode, "R-party")
	balances, _ := a.querySourceAll(ctx, bookMode, "R-inventoryBalance")

	partyName := map[string]string{}
	for _, p := range parties {
		partyName[valString(p["id"])] = valString(p["name"])
	}
	aliasBySpu := map[string][]string{}
	for _, al := range aliases {
		if valString(al["status"]) != "confirmed" {
			continue
		}
		sid := refID(al["spuId"])
		txt := valString(al["aliasText"])
		if sid != "" && txt != "" {
			aliasBySpu[sid] = append(aliasBySpu[sid], txt)
		}
	}
	costBySKU := map[string]int64{}
	for _, b := range balances {
		if c := valInt64(b["movingAvgCostCents"]); c > 0 {
			costBySKU[refID(b["skuId"])] = c
		}
	}
	retailBySKU := map[string]int64{}
	whsBySKU := map[string]int64{}
	for _, pr := range prices {
		if valString(pr["status"]) == "inactive" {
			continue
		}
		skuID := refID(pr["skuId"])
		amt := valInt64(pr["amountCents"])
		switch valString(pr["priceTier"]) {
		case "retail":
			if amt > 0 {
				retailBySKU[skuID] = amt
			}
		case "tag":
			if amt > 0 && retailBySKU[skuID] == 0 {
				retailBySKU[skuID] = amt
			}
		case "wholesale_single":
			if amt > 0 {
				whsBySKU[skuID] = amt
			}
		case "wholesale_pack":
			if amt > 0 && whsBySKU[skuID] == 0 {
				whsBySKU[skuID] = amt
			}
		}
	}

	skusBySpu := map[string][]map[string]any{}
	for _, sk := range skus {
		if valString(sk["status"]) == "archived" {
			continue
		}
		sid := refID(sk["spuId"])
		skusBySpu[sid] = append(skusBySpu[sid], sk)
	}

	kw := strings.TrimSpace(q)
	out := make([]Style, 0, len(spus))
	for _, sp := range spus {
		if valString(sp["status"]) == "archived" {
			continue
		}
		id := valString(sp["id"])
		if _, hasSup := sp["defaultSupplierId"]; !hasSup && len(spus) <= 50 {
			if detail, err := a.getEntity(ctx, bookMode, "spuStyle", id); err == nil && detail != nil {
				for _, k := range []string{"defaultSupplierId", "collar", "fabric", "silhouette"} {
					if sp[k] == nil && detail[k] != nil {
						sp[k] = detail[k]
					}
				}
			}
		}
		code := valString(sp["styleCode"])
		name := valString(sp["name"])
		alList := aliasBySpu[id]
		if alList == nil {
			alList = []string{}
		}
		if kw != "" &&
			!strings.Contains(name, kw) &&
			!strings.Contains(code, kw) &&
			!strings.Contains(strings.Join(alList, ","), kw) &&
			!strings.Contains(valString(sp["category"]), kw) {
			continue
		}

		colorSeen := map[string]bool{}
		colors := make([]string, 0)
		sizeSeen := map[string]bool{}
		sysSeen := map[string]bool{}
		sizes := make([]StyleSize, 0)
		barcode := ""
		var costCents, retailCents, wholesaleCents int64
		for _, sk := range skusBySpu[id] {
			skuID := valString(sk["id"])
			col := valString(sk["colorName"])
			if col != "" && !colorSeen[col] {
				colorSeen[col] = true
				colors = append(colors, col)
			}
			sys := valString(sk["sizeSystem"])
			sz := valString(sk["sizeRaw"])
			if sz != "" {
				sysSeen[sys] = true
				skKey := sys + "|" + sz
				if !sizeSeen[skKey] {
					sizeSeen[skKey] = true
					sizes = append(sizes, StyleSize{SizeSystem: sys, SizeRaw: sz})
				}
			}
			if barcode == "" {
				barcode = valString(sk["barcode"])
			}
			if costCents == 0 && costBySKU[skuID] > 0 {
				costCents = costBySKU[skuID]
			}
			if retailCents == 0 && retailBySKU[skuID] > 0 {
				retailCents = retailBySKU[skuID]
			}
			if wholesaleCents == 0 && whsBySKU[skuID] > 0 {
				wholesaleCents = whsBySKU[skuID]
			}
		}
		if len(colors) == 0 {
			colors = []string{"黑色"}
		}
		tag := valString(sp["collar"])
		if tag == "" {
			tag = valString(sp["fabric"])
		}
		if tag == "" {
			tag = valString(sp["category"])
		}
		diff := strings.Trim(valString(sp["collar"])+" · "+valString(sp["silhouette"]), " ·")
		supName := partyName[refID(sp["defaultSupplierId"])]
		if supName == "" {
			supName = "待指定供应商"
		}
		out = append(out, Style{
			ID:                  id,
			Code:                code,
			Name:                name,
			Aliases:             alList,
			Barcode:             barcode,
			Category:            valString(sp["category"]),
			Supplier:            supName,
			Tag:                 tag,
			MixedSize:           len(sysSeen) > 1,
			Diff:                diff,
			Supply:              supName + " · 在售",
			Status:              valString(sp["status"]),
			CostPriceCents:      costCents,
			RetailPriceCents:    retailCents,
			WholesalePriceCents: wholesaleCents,
			Colors:              colors,
			Sizes:               sizes,
		})
	}
	return out, nil
}

func (a *MagicPlatformAdapter) GetMatrix(ctx context.Context, bookMode, storeID, warehouseID, spuID string) ([]InventoryCell, error) {
	// Paginated read bypasses ClearLedger inspect-matrix 40-cell cap.
	skus, err := a.querySourceAll(ctx, bookMode, "R-skuItem")
	if err != nil {
		return nil, err
	}
	balances, err := a.querySourceAll(ctx, bookMode, "R-inventoryBalance")
	if err != nil {
		return nil, err
	}
	balBySKU := map[string]map[string]any{}
	for _, b := range balances {
		wh := refID(b["warehouseId"])
		if warehouseID != "" && wh != warehouseID {
			continue
		}
		if bin := valString(b["binCode"]); bin != "" && bin != "DEFAULT" {
			continue
		}
		balBySKU[refID(b["skuId"])] = b
	}
	cells := make([]InventoryCell, 0)
	for _, sk := range skus {
		if valString(sk["status"]) == "archived" {
			continue
		}
		if spuID != "" && refID(sk["spuId"]) != spuID {
			continue
		}
		skuID := valString(sk["id"])
		cell := InventoryCell{
			StoreID:     storeID,
			WarehouseID: warehouseID,
			SpuID:       refID(sk["spuId"]),
			Color:       valString(sk["colorName"]),
			SizeSystem:  valString(sk["sizeSystem"]),
			SizeRaw:     valString(sk["sizeRaw"]),
			IsNewSku:    true,
			Version:     1,
		}
		if b, ok := balBySKU[skuID]; ok {
			cell.IsNewSku = false
			cell.OnHandGood = valInt64(b["onHandGood"])
			cell.ReservedQty = valInt64(b["reservedQty"])
			cell.AvailableQty = valInt64(b["availableQty"])
			cell.PendingShipQty = valInt64(b["pendingShipQty"])
			cell.PurchaseInTransit = valInt64(b["purchaseInTransit"])
			cell.TransferInTransit = valInt64(b["transferInTransit"])
			cell.ReturnPendingInspect = valInt64(b["returnPendingInspect"])
			cell.DefectiveQty = valInt64(b["defectiveQty"])
			cell.BorrowedInQty = valInt64(b["borrowedInQty"])
			cell.LentOutQty = valInt64(b["lentOutQty"])
			cell.NegativeDebtQty = valInt64(b["negativeDebtQty"])
			cell.Version = valInt64(b["version"])
		}
		cells = append(cells, cell)
	}
	return cells, nil
}

func (a *MagicPlatformAdapter) ListParties(ctx context.Context, bookMode string) ([]Party, error) {
	parties, err := a.querySourceAll(ctx, bookMode, "R-party")
	if err != nil {
		return nil, err
	}
	orders, _ := a.querySourceAll(ctx, bookMode, "R-salesOrder")
	openByCustomer := map[string]string{}
	for _, so := range orders {
		st := valString(so["status"])
		if st == "confirmed" || st == "partial_shipped" {
			cid := refID(so["customerId"])
			if cid != "" && openByCustomer[cid] == "" {
				openByCustomer[cid] = "待发单 " + valString(so["soNo"])
			}
		}
	}
	out := make([]Party, 0, len(parties))
	for _, p := range parties {
		if valString(p["status"]) == "disabled" {
			continue
		}
		id := valString(p["id"])
		pt := valString(p["partyType"])
		tier := valString(p["priceTier"])
		if pt == "supplier" {
			tier = "supplier"
		}
		phone := valString(p["phone"])
		tail := safePhoneTail(phone, valString(p["phoneTail"]))
		out = append(out, Party{
			ID:        id,
			Name:      valString(p["name"]),
			Tail:      tail,
			Phone:     phone,
			PriceTier: tier,
			TierLabel: tierLabelOf(pt, tier),
			ARCents:   valInt64(p["arBalanceCents"]),
			APCents:   valInt64(p["apBalanceCents"]),
			OpenOrder: openByCustomer[id],
			Status:    valString(p["status"]),
		})
	}
	return out, nil
}

func (a *MagicPlatformAdapter) IsPeriodLocked(ctx context.Context, bookMode, storeID, bizDate string) (bool, error) {
	periods, err := a.querySourceAll(ctx, bookMode, "R-accountingPeriod")
	if err != nil {
		return false, err
	}
	for _, p := range periods {
		if storeID != "" && refID(p["storeId"]) != storeID {
			continue
		}
		if valString(p["status"]) != "locked" {
			continue
		}
		lockBefore := valString(p["lockBeforeDate"])
		if lockBefore != "" && bizDate != "" && bizDate <= lockBefore {
			return true, nil
		}
	}
	return false, nil
}

func (a *MagicPlatformAdapter) CommitInbound(ctx context.Context, req InboundCommitRequest) (*InboundCommitResult, error) {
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

	today := todayStr()
	spuRow, err := a.getEntity(ctx, req.BookMode, "spuStyle", req.SpuID)
	if err != nil {
		return nil, err
	}
	skus, err := a.querySourceAll(ctx, req.BookMode, "R-skuItem")
	if err != nil {
		return nil, err
	}
	skuByKey := map[string]string{}
	for _, sk := range skus {
		if refID(sk["spuId"]) != req.SpuID {
			continue
		}
		key := valString(sk["colorName"]) + "|" + valString(sk["sizeSystem"]) + "|" + valString(sk["sizeRaw"])
		skuByKey[key] = valString(sk["id"])
	}

	// Auto-create missing SKUs for new color/size entries before allocating stock.
	lineSKUIDs := make([]string, len(req.Lines))
	for i, l := range req.Lines {
		key := l.Color + "|" + l.SizeSystem + "|" + l.SizeRaw
		skuID := skuByKey[key]
		if skuID == "" {
			rec, err := a.writeEntity(ctx, req.BookMode, "skuItem", "create", "", "", []writeField{
				refField("spuId", req.SpuID),
				scalarField("colorName", l.Color),
				scalarField("sizeSystem", l.SizeSystem),
				scalarField("sizeRaw", l.SizeRaw),
				scalarField("unit", "件"),
				scalarField("supplierSupplyStatus", "available"),
				scalarField("status", "active"),
			}, fmt.Sprintf("%s:sku:%d:%s", req.OperationID, i, key))
			if err != nil {
				return nil, err
			}
			skuID = rec.ID
			skuByKey[key] = skuID
		}
		lineSKUIDs[i] = skuID
	}

	// Resolve or auto-create + confirm spot PO.
	var poID, poNo, poVersion, poStatus string
	createdPO := false
	if req.PORef != "" && req.PORef != "NEW_PO" {
		pos, err := a.querySourceAll(ctx, req.BookMode, "R-purchaseOrder")
		if err != nil {
			return nil, err
		}
		for _, p := range pos {
			if valString(p["poNo"]) == req.PORef || valString(p["id"]) == req.PORef {
				poID = valString(p["id"])
				poNo = valString(p["poNo"])
				poVersion = valString(p["version"])
				poStatus = valString(p["status"])
				break
			}
		}
	}
	if poID == "" {
		supplierID := refID(spuRow["defaultSupplierId"])
		if supplierID == "" {
			parties, _ := a.querySourceAll(ctx, req.BookMode, "R-party")
			for _, p := range parties {
				pt := valString(p["partyType"])
				if valString(p["status"]) != "disabled" && (pt == "supplier" || pt == "both") {
					supplierID = valString(p["id"])
					break
				}
			}
		}
		if supplierID == "" {
			return nil, NewBizError(ErrInvalidInput, "请先在 ClearLedger 维护至少一个启用状态的供应商档案", nil)
		}
		poRec, err := a.writeEntity(ctx, req.BookMode, "purchaseOrder", "create", "", "", []writeField{
			refField("storeId", req.StoreID),
			refField("warehouseId", req.WarehouseID),
			refField("supplierId", supplierID),
			scalarField("orderType", "spot"),
			scalarField("paymentTerms", "tbd"),
			scalarField("bizDate", today),
			scalarField("totalAmountCents", int64(0)),
			scalarField("settledCents", int64(0)),
		}, req.OperationID+":po")
		if err != nil {
			return nil, err
		}
		poID = poRec.ID
		poVersion = poRec.Version
		poStatus = "draft"
		createdPO = true
		for i, l := range req.Lines {
			_, err := a.writeEntity(ctx, req.BookMode, "purchaseLine", "create", "", "", []writeField{
				scalarField("lineKey", fmt.Sprintf("PL-%s-%d", opIDFromSeed(req.OperationID)[:12], i+1)),
				refField("purchaseOrderId", poID),
				scalarField("lineMode", "exact_sku"),
				refField("skuId", lineSKUIDs[i]),
				scalarField("orderedQty", l.Qty),
				scalarField("receivedQty", int64(0)),
				scalarField("lineAmountCents", int64(0)),
				scalarField("costStatus", "pending"),
			}, fmt.Sprintf("%s:pl:%d", req.OperationID, i))
			if err != nil {
				return nil, err
			}
		}
	}
	if poStatus == "draft" {
		actRes, err := a.execEntityAction(ctx, req.BookMode, "purchaseOrder", "confirm", poID, poVersion, false, nil, nil, req.OperationID+":po-confirm")
		if err != nil {
			return nil, err
		}
		poVersion = valString(actRes["version"])
		if poNo == "" {
			if poRow, err := a.getEntity(ctx, req.BookMode, "purchaseOrder", poID); err == nil {
				poNo = valString(poRow["poNo"])
			}
		}
	}

	// Create receiptBatch -> receiptAllocation rows -> receiptBatch.allocate (directScript=true).
	batchRec, err := a.writeEntity(ctx, req.BookMode, "receiptBatch", "create", "", "", []writeField{
		refField("purchaseOrderId", poID),
		refField("storeId", req.StoreID),
		refField("warehouseId", req.WarehouseID),
		scalarField("actualArrivedQty", totalQty),
		scalarField("bizDate", today),
	}, req.OperationID+":rb")
	if err != nil {
		return nil, err
	}
	for i, l := range req.Lines {
		_, err := a.writeEntity(ctx, req.BookMode, "receiptAllocation", "create", "", "", []writeField{
			scalarField("allocKey", fmt.Sprintf("RA-%s-%d", opIDFromSeed(req.OperationID)[:12], i+1)),
			refField("receiptBatchId", batchRec.ID),
			refField("spuId", req.SpuID),
			refField("skuId", lineSKUIDs[i]),
			scalarField("allocStatus", "good_stocked"),
			scalarField("qty", l.Qty),
			scalarField("stockedApplied", false),
		}, fmt.Sprintf("%s:ra:%d", req.OperationID, i))
		if err != nil {
			return nil, err
		}
	}
	allocRes, err := a.execEntityAction(ctx, req.BookMode, "receiptBatch", "allocate", batchRec.ID, batchRec.Version, true, nil, nil, req.OperationID+":rb-alloc")
	if err != nil {
		return nil, err
	}
	batchNo := ""
	if resMap := actionOutput(allocRes); resMap != nil {
		batchNo = valString(resMap["batchNo"])
	}
	if batchNo == "" {
		if row, err := a.getEntity(ctx, req.BookMode, "receiptBatch", batchRec.ID); err == nil {
			batchNo = valString(row["batchNo"])
		}
	}
	if batchNo == "" {
		batchNo = batchRec.ID
	}
	if poNo == "" {
		poNo = poID
	}
	return &InboundCommitResult{
		BatchNo:   batchNo,
		PONo:      poNo,
		TotalQty:  totalQty,
		CreatedPO: createdPO,
	}, nil
}

func (a *MagicPlatformAdapter) CommitSales(ctx context.Context, req SalesCommitRequest) (*SalesCommitResult, error) {
	if len(req.Items) == 0 {
		return nil, NewBizError(ErrInvalidInput, "订单明细不能为空", nil)
	}
	if len(req.Items) > 50 {
		return nil, NewBizError(ErrBatchLimitExceeded, "单批明细超过 50 行上限", nil)
	}
	partyRow, err := a.getEntity(ctx, req.BookMode, "party", req.PartyID)
	if err != nil {
		return nil, NewBizError(ErrInvalidInput, "请先选定客户", nil)
	}
	partyTier := valString(partyRow["priceTier"])
	if !req.CallerCanWholesale && (partyTier == "wholesale_single" || partyTier == "wholesale_pack") {
		partyTier = "retail"
	}

	skus, err := a.querySourceAll(ctx, req.BookMode, "R-skuItem")
	if err != nil {
		return nil, err
	}
	prices, _ := a.querySourceAll(ctx, req.BookMode, "R-priceBook")
	memories, _ := a.querySourceAll(ctx, req.BookMode, "R-partyPriceMemory")

	skuMap := map[string]string{}
	for _, sk := range skus {
		key := refID(sk["spuId"]) + "|" + valString(sk["colorName"]) + "|" + valString(sk["sizeSystem"]) + "|" + valString(sk["sizeRaw"])
		skuMap[key] = valString(sk["id"])
	}
	priceOf := func(skuID string) (int64, int64) {
		var listPrice, dealPrice int64
		for _, pr := range prices {
			if refID(pr["skuId"]) != skuID || valString(pr["status"]) == "inactive" {
				continue
			}
			st := refID(pr["storeId"])
			if st != "" && st != req.StoreID {
				continue
			}
			tier := valString(pr["priceTier"])
			amt := valInt64(pr["amountCents"])
			if tier == "retail" || tier == "tag" {
				if listPrice == 0 || st == req.StoreID {
					listPrice = amt
				}
			}
			if tier == partyTier && amt > 0 {
				if dealPrice == 0 || st == req.StoreID {
					dealPrice = amt
				}
			}
		}
		if req.CallerCanWholesale {
			for _, mr := range memories {
				if refID(mr["partyId"]) == req.PartyID && refID(mr["skuId"]) == skuID {
					if mp := valInt64(mr["lastUnitPriceCents"]); mp > 0 {
						dealPrice = mp
					}
				}
			}
		}
		if dealPrice == 0 {
			dealPrice = listPrice
		}
		if listPrice == 0 {
			listPrice = dealPrice
		}
		return listPrice, dealPrice
	}

	opSeed := fmt.Sprintf("sales:%s:%d", req.PartyID, time.Now().UnixNano())
	today := todayStr()
	resolvedSKU := make([]string, len(req.Items))
	var gross int64
	linePrices := make([][2]int64, len(req.Items))
	for i, it := range req.Items {
		key := it.SpuID + "|" + it.Color + "|" + it.SizeSystem + "|" + it.SizeRaw
		skuID := skuMap[key]
		if skuID == "" {
			return nil, NewBizError(ErrInvalidInput, fmt.Sprintf("未找到对应 SKU: %s %s %s", it.Color, it.SizeSystem, it.SizeRaw), nil)
		}
		resolvedSKU[i] = skuID
		lp, dp := priceOf(skuID)
		linePrices[i] = [2]int64{lp, dp}
		gross += it.Qty * dp
	}

	soRec, err := a.writeEntity(ctx, req.BookMode, "salesOrder", "create", "", "", []writeField{
		refField("storeId", req.StoreID),
		refField("warehouseId", req.WarehouseID),
		refField("customerId", req.PartyID),
		scalarField("orderSource", "pos"),
		scalarField("splitShipPolicy", "ship_ready"),
		scalarField("bizDate", today),
		scalarField("grossAmountCents", gross),
		scalarField("headerDiscountCents", req.DiscountCents),
		scalarField("settledCents", int64(0)),
	}, opSeed+":so")
	if err != nil {
		return nil, err
	}
	salesLineIDs := make([]string, len(req.Items))
	for i, it := range req.Items {
		slRec, err := a.writeEntity(ctx, req.BookMode, "salesLine", "create", "", "", []writeField{
			scalarField("lineKey", fmt.Sprintf("SL-%s-%d", opIDFromSeed(opSeed)[:12], i+1)),
			refField("salesOrderId", soRec.ID),
			refField("skuId", resolvedSKU[i]),
			scalarField("qty", it.Qty),
			scalarField("shippedQty", int64(0)),
			scalarField("cancelledQty", int64(0)),
			scalarField("returnedQty", int64(0)),
			scalarField("listPriceCents", linePrices[i][0]),
			scalarField("dealPriceCents", linePrices[i][1]),
			scalarField("allocatedNetCents", int64(0)),
			scalarField("unitCostSnapshotCents", int64(0)),
			scalarField("isGift", false),
			scalarField("isDropship", false),
			scalarField("negativeStockFlag", false),
		}, fmt.Sprintf("%s:sl:%d", opSeed, i))
		if err != nil {
			return nil, err
		}
		salesLineIDs[i] = slRec.ID
	}

	confirmRes, err := a.execEntityAction(ctx, req.BookMode, "salesOrder", "confirm", soRec.ID, soRec.Version, false, nil, nil, opSeed+":confirm")
	if err != nil {
		return nil, err
	}
	soNo := soRec.ID
	if rm := actionOutput(confirmRes); rm != nil {
		if s := valString(rm["soNo"]); s != "" {
			soNo = s
		}
	}
	netCents := gross - req.DiscountCents
	if netCents < 0 {
		netCents = 0
	}
	result := &SalesCommitResult{
		SoNo:       soNo,
		NetCents:   netCents,
		Dispatched: req.DispatchNow,
	}
	if !req.DispatchNow {
		return result, nil
	}

	// Dispatch now: shipment -> shipmentItem -> pack -> dispatch -> printSnapshot
	shRec, err := a.writeEntity(ctx, req.BookMode, "shipment", "create", "", "", []writeField{
		refField("storeId", req.StoreID),
		refField("warehouseId", req.WarehouseID),
		scalarField("estFreightCents", int64(0)),
		scalarField("actualFreightCents", int64(0)),
		scalarField("freightPayer", "seller"),
		scalarField("isDropship", false),
		scalarField("bizDate", today),
	}, opSeed+":shp")
	if err != nil {
		return nil, err
	}
	for i, it := range req.Items {
		_, err := a.writeEntity(ctx, req.BookMode, "shipmentItem", "create", "", "", []writeField{
			scalarField("itemKey", fmt.Sprintf("SI-%s-%d", opIDFromSeed(opSeed)[:12], i+1)),
			refField("shipmentId", shRec.ID),
			refField("salesLineId", salesLineIDs[i]),
			scalarField("qty", it.Qty),
		}, fmt.Sprintf("%s:si:%d", opSeed, i))
		if err != nil {
			return nil, err
		}
	}
	packRes, err := a.execEntityAction(ctx, req.BookMode, "shipment", "pack", shRec.ID, shRec.Version, false, nil, nil, opSeed+":pack")
	if err != nil {
		return nil, err
	}
	dispRes, err := a.execEntityAction(ctx, req.BookMode, "shipment", "dispatch", shRec.ID, valString(packRes["version"]), false, nil, nil, opSeed+":dispatch")
	if err != nil {
		return nil, err
	}
	shpNo := shRec.ID
	snapNo := ""
	if rm := actionOutput(dispRes); rm != nil {
		if s := valString(rm["shipmentNo"]); s != "" {
			shpNo = s
		}
		snapNo = valString(rm["snapshotNo"])
	}
	if snapNo == "" {
		if snaps, err := a.querySourceAll(ctx, req.BookMode, "R-printSnapshot"); err == nil {
			for _, sn := range snaps {
				if valString(sn["refCode"]) == shpNo || valString(sn["refCode"]) == shRec.ID {
					snapNo = valString(sn["snapshotNo"])
					break
				}
			}
		}
	}
	spuNames := map[string]string{}
	if spus, err := a.querySourceAll(ctx, req.BookMode, "R-spuStyle"); err == nil {
		for _, sp := range spus {
			spuNames[valString(sp["id"])] = valString(sp["name"])
		}
	}
	snapItems := make([]SalesLineInput, len(req.Items))
	copy(snapItems, req.Items)
	for i := range snapItems {
		if snapItems[i].Name == "" {
			snapItems[i].Name = spuNames[snapItems[i].SpuID]
		}
	}
	result.ShpNo = shpNo
	unit := int64(0)
	if len(linePrices) > 0 {
		unit = linePrices[0][1]
	}
	result.PrintSnapshot = &PrintSnapshot{
		SnapshotNo: snapNo,
		SoNo:       soNo,
		ShpNo:      shpNo,
		Party:      valString(partyRow["name"]),
		Items:      snapItems,
		UnitCents:  unit,
		NetCents:   netCents,
	}
	return result, nil
}

func (a *MagicPlatformAdapter) ListPurchaseOrders(ctx context.Context, bookMode string) ([]PurchaseOrder, error) {
	pos, err := a.querySourceAll(ctx, bookMode, "R-purchaseOrder")
	if err != nil {
		return nil, err
	}
	lines, _ := a.querySourceAll(ctx, bookMode, "R-purchaseLine")
	parties, _ := a.querySourceAll(ctx, bookMode, "R-party")
	partyName := map[string]string{}
	for _, p := range parties {
		partyName[valString(p["id"])] = valString(p["name"])
	}
	qtyByPO := map[string]int64{}
	for _, l := range lines {
		qtyByPO[refID(l["purchaseOrderId"])] += valInt64(l["orderedQty"])
	}
	out := make([]PurchaseOrder, 0, len(pos))
	for _, po := range pos {
		id := valString(po["id"])
		out = append(out, PurchaseOrder{
			No:          valString(po["poNo"]),
			Supplier:    partyName[refID(po["supplierId"])],
			Qty:         qtyByPO[id],
			Status:      valString(po["status"]),
			PricedCents: valInt64(po["totalAmountCents"]),
		})
	}
	return out, nil
}

func (a *MagicPlatformAdapter) ConfirmPurchaseOrder(ctx context.Context, bookMode, poNo string) (*PurchaseOrder, error) {
	pos, err := a.querySourceAll(ctx, bookMode, "R-purchaseOrder")
	if err != nil {
		return nil, err
	}
	var target map[string]any
	for _, po := range pos {
		if valString(po["poNo"]) == poNo || valString(po["id"]) == poNo {
			target = po
			break
		}
	}
	if target == nil {
		return nil, NewBizError(ErrInvalidInput, "采购单不存在: "+poNo, nil)
	}
	id := valString(target["id"])
	if _, err := a.execEntityAction(ctx, bookMode, "purchaseOrder", "confirm", id, valString(target["version"]), false, nil, nil, "po-confirm:"+id); err != nil {
		return nil, err
	}
	return &PurchaseOrder{
		No:          valString(target["poNo"]),
		Status:      "confirmed",
		PricedCents: valInt64(target["totalAmountCents"]),
	}, nil
}

func (a *MagicPlatformAdapter) ListPendingPriceLines(ctx context.Context, bookMode string) ([]PendingPriceLine, error) {
	lines, err := a.querySourceAll(ctx, bookMode, "R-purchaseLine")
	if err != nil {
		return nil, err
	}
	skus, _ := a.querySourceAll(ctx, bookMode, "R-skuItem")
	spus, _ := a.querySourceAll(ctx, bookMode, "R-spuStyle")
	bals, _ := a.querySourceAll(ctx, bookMode, "R-inventoryBalance")

	spuName := map[string]string{}
	for _, sp := range spus {
		spuName[valString(sp["id"])] = valString(sp["name"])
	}
	skuLabel := map[string]string{}
	for _, sk := range skus {
		skuLabel[valString(sk["id"])] = strings.TrimSpace(spuName[refID(sk["spuId"])] + " " + valString(sk["colorName"]) + " " + valString(sk["sizeRaw"]))
	}
	avgBySKU := map[string]int64{}
	for _, b := range bals {
		avgBySKU[refID(b["skuId"])] = valInt64(b["movingAvgCostCents"])
	}
	out := make([]PendingPriceLine, 0)
	for _, l := range lines {
		skuID := refID(l["skuId"])
		lbl := skuLabel[skuID]
		if lbl == "" {
			lbl = valString(l["description"])
		}
		item := PendingPriceLine{
			Key:                valString(l["lineKey"]),
			Style:              lbl,
			Qty:                valInt64(l["orderedQty"]),
			Status:             valString(l["costStatus"]),
			MovingAvgCostCents: avgBySKU[skuID],
		}
		if p := valInt64(l["unitPriceCents"]); p > 0 {
			cp := p
			item.UnitPriceCents = &cp
		}
		out = append(out, item)
	}
	return out, nil
}

func (a *MagicPlatformAdapter) PatchUnitPrice(ctx context.Context, bookMode, lineKey string, unitPriceCents int64) (*PendingPriceLine, error) {
	if unitPriceCents <= 0 {
		return nil, NewBizError(ErrInvalidInput, "核定进价必须大于 0", nil)
	}
	lines, err := a.querySourceAll(ctx, bookMode, "R-purchaseLine")
	if err != nil {
		return nil, err
	}
	var target map[string]any
	for _, l := range lines {
		if valString(l["lineKey"]) == lineKey || valString(l["id"]) == lineKey {
			target = l
			break
		}
	}
	if target == nil {
		return nil, NewBizError(ErrInvalidInput, "待补进价行不存在: "+lineKey, nil)
	}
	id := valString(target["id"])
	res, err := a.execEntityAction(ctx, bookMode, "purchaseLine", "patch-unit-price", id, valString(target["version"]), true, nil, map[string]any{
		"unitPriceCents": unitPriceCents,
		"bizDate":        todayStr(),
	}, fmt.Sprintf("patch-price:%s:%d", id, unitPriceCents))
	if err != nil {
		return nil, err
	}
	out := &PendingPriceLine{
		Key:            valString(target["lineKey"]),
		Qty:            valInt64(target["orderedQty"]),
		Status:         "confirmed",
		UnitPriceCents: &unitPriceCents,
	}
	if rm := actionOutput(res); rm != nil {
		out.MovingAvgCostCents = valInt64(rm["movingAvgCostCents"])
		out.AdjustmentDeltaCents = valInt64(rm["adjustmentDeltaCents"])
	}
	return out, nil
}

func (a *MagicPlatformAdapter) ChangeBarcode(ctx context.Context, bookMode, spuOrSkuID, newBarcode string) (*Style, error) {
	newBarcode = strings.TrimSpace(newBarcode)
	if newBarcode == "" {
		return nil, NewBizError(ErrInvalidInput, "条码不能为空", nil)
	}
	skus, err := a.querySourceAll(ctx, bookMode, "R-skuItem")
	if err != nil {
		return nil, err
	}
	var target map[string]any
	for _, sk := range skus {
		if valString(sk["id"]) == spuOrSkuID {
			target = sk
			break
		}
	}
	if target == nil {
		for _, sk := range skus {
			if refID(sk["spuId"]) == spuOrSkuID && valString(sk["status"]) != "archived" {
				target = sk
				break
			}
		}
	}
	if target == nil {
		return nil, NewBizError(ErrInvalidInput, "未找到目标 SKU", nil)
	}
	id := valString(target["id"])
	if _, err := a.execEntityAction(ctx, bookMode, "skuItem", "change-barcode", id, valString(target["version"]), true, nil, map[string]any{
		"barcode": newBarcode,
	}, "barcode:"+id+":"+newBarcode); err != nil {
		return nil, err
	}
	return &Style{ID: refID(target["spuId"]), Barcode: newBarcode}, nil
}

func (a *MagicPlatformAdapter) ListShipments(ctx context.Context, bookMode string) ([]Shipment, error) {
	ships, err := a.querySourceAll(ctx, bookMode, "R-shipment")
	if err != nil {
		return nil, err
	}
	items, _ := a.querySourceAll(ctx, bookMode, "R-shipmentItem")
	sLines, _ := a.querySourceAll(ctx, bookMode, "R-salesLine")
	orders, _ := a.querySourceAll(ctx, bookMode, "R-salesOrder")
	parties, _ := a.querySourceAll(ctx, bookMode, "R-party")
	skus, _ := a.querySourceAll(ctx, bookMode, "R-skuItem")

	slMap := map[string]map[string]any{}
	for _, sl := range sLines {
		slMap[valString(sl["id"])] = sl
	}
	soMap := map[string]map[string]any{}
	for _, so := range orders {
		soMap[valString(so["id"])] = so
	}
	partyMap := map[string]string{}
	for _, p := range parties {
		partyMap[valString(p["id"])] = valString(p["name"])
	}
	skuMap := map[string]map[string]any{}
	for _, sk := range skus {
		skuMap[valString(sk["id"])] = sk
	}
	firstItem := map[string]map[string]any{}
	for _, it := range items {
		sid := refID(it["shipmentId"])
		if firstItem[sid] == nil {
			firstItem[sid] = it
		}
	}

	out := make([]Shipment, 0, len(ships))
	for _, sh := range ships {
		id := valString(sh["id"])
		rec := Shipment{
			ShpNo:  valString(sh["shipmentNo"]),
			Status: valString(sh["status"]),
		}
		if it := firstItem[id]; it != nil {
			rec.Qty = valInt64(it["qty"])
			if sl := slMap[refID(it["salesLineId"])]; sl != nil {
				if so := soMap[refID(sl["salesOrderId"])]; so != nil {
					rec.SoNo = valString(so["soNo"])
					rec.Party = partyMap[refID(so["customerId"])]
				}
				if sk := skuMap[refID(sl["skuId"])]; sk != nil {
					rec.SpuID = refID(sk["spuId"])
					rec.Color = valString(sk["colorName"])
					rec.SizeSystem = valString(sk["sizeSystem"])
					rec.SizeRaw = valString(sk["sizeRaw"])
				}
			}
		}
		out = append(out, rec)
	}
	return out, nil
}

func (a *MagicPlatformAdapter) findShipment(ctx context.Context, bookMode, shpNo string) (map[string]any, error) {
	ships, err := a.querySourceAll(ctx, bookMode, "R-shipment")
	if err != nil {
		return nil, err
	}
	for _, sh := range ships {
		if valString(sh["shipmentNo"]) == shpNo || valString(sh["id"]) == shpNo {
			return sh, nil
		}
	}
	return nil, NewBizError(ErrInvalidInput, "包裹不存在: "+shpNo, nil)
}

func (a *MagicPlatformAdapter) PackShipment(ctx context.Context, bookMode, shpNo string) (*Shipment, error) {
	target, err := a.findShipment(ctx, bookMode, shpNo)
	if err != nil {
		return nil, err
	}
	id := valString(target["id"])
	if _, err := a.execEntityAction(ctx, bookMode, "shipment", "pack", id, valString(target["version"]), false, nil, nil, "pack:"+id); err != nil {
		return nil, err
	}
	return &Shipment{ShpNo: valString(target["shipmentNo"]), Status: "packed"}, nil
}

func (a *MagicPlatformAdapter) DispatchShipment(ctx context.Context, bookMode, _, _, shpNo string) (*Shipment, *PrintSnapshot, error) {
	target, err := a.findShipment(ctx, bookMode, shpNo)
	if err != nil {
		return nil, nil, err
	}
	id := valString(target["id"])
	realNo := valString(target["shipmentNo"])
	res, err := a.execEntityAction(ctx, bookMode, "shipment", "dispatch", id, valString(target["version"]), false, nil, nil, "dispatch:"+id)
	if err != nil {
		return nil, nil, err
	}
	snapNo := "PRT-" + realNo
	if rm := actionOutput(res); rm != nil {
		if s := valString(rm["snapshotNo"]); s != "" {
			snapNo = s
		}
	}
	snaps, _ := a.querySourceAll(ctx, bookMode, "R-printSnapshot")
	snap := &PrintSnapshot{SnapshotNo: snapNo, ShpNo: realNo}
	for _, sn := range snaps {
		if valString(sn["snapshotNo"]) == snapNo || valString(sn["refCode"]) == realNo {
			snap.SnapshotNo = valString(sn["snapshotNo"])
			break
		}
	}
	return &Shipment{ShpNo: realNo, Status: "dispatched"}, snap, nil
}

func (a *MagicPlatformAdapter) ListAfterSales(ctx context.Context, bookMode string) ([]AfterSalesOrder, error) {
	orders, err := a.querySourceAll(ctx, bookMode, "R-afterSalesOrder")
	if err != nil {
		return nil, err
	}
	lines, _ := a.querySourceAll(ctx, bookMode, "R-afterSaleLine")
	salesOrders, _ := a.querySourceAll(ctx, bookMode, "R-salesOrder")
	skus, _ := a.querySourceAll(ctx, bookMode, "R-skuItem")

	soNoMap := map[string]string{}
	for _, so := range salesOrders {
		soNoMap[valString(so["id"])] = valString(so["soNo"])
	}
	skuMap := map[string]map[string]any{}
	for _, sk := range skus {
		skuMap[valString(sk["id"])] = sk
	}
	firstLine := map[string]map[string]any{}
	for _, l := range lines {
		aid := refID(l["afterSalesOrderId"])
		if firstLine[aid] == nil {
			firstLine[aid] = l
		}
	}
	out := make([]AfterSalesOrder, 0, len(orders))
	for _, as := range orders {
		id := valString(as["id"])
		item := AfterSalesOrder{
			AsNo:          valString(as["asNo"]),
			SoNo:          soNoMap[refID(as["originSalesOrderId"])],
			Type:          valString(as["afterSalesType"]),
			GoodsStatus:   valString(as["goodsStatus"]),
			FinanceStatus: valString(as["financeStatus"]),
		}
		if l := firstLine[id]; l != nil {
			item.Qty = valInt64(l["qty"])
			if sk := skuMap[refID(l["skuId"])]; sk != nil {
				item.SpuID = refID(sk["spuId"])
				item.Color = valString(sk["colorName"])
				item.SizeSystem = valString(sk["sizeSystem"])
				item.SizeRaw = valString(sk["sizeRaw"])
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func (a *MagicPlatformAdapter) CreateAfterSales(ctx context.Context, bookMode string, as AfterSalesOrder) (*AfterSalesOrder, error) {
	if as.SoNo == "" {
		return nil, NewBizError(ErrInvalidInput, "退换单必须锚定原销售单", nil)
	}
	orders, err := a.querySourceAll(ctx, bookMode, "R-salesOrder")
	if err != nil {
		return nil, err
	}
	var originSO map[string]any
	for _, so := range orders {
		if valString(so["soNo"]) == as.SoNo || valString(so["id"]) == as.SoNo {
			originSO = so
			break
		}
	}
	if originSO == nil {
		return nil, NewBizError(ErrInvalidInput, "未找到原销售单: "+as.SoNo, nil)
	}
	soID := valString(originSO["id"])
	opSeed := fmt.Sprintf("as:%s:%d", soID, time.Now().UnixNano())
	reqRecv := as.Type != "refund_only_allowance"
	asRec, err := a.writeEntity(ctx, bookMode, "afterSalesOrder", "create", "", "", []writeField{
		refField("storeId", refID(originSO["storeId"])),
		refField("warehouseId", refID(originSO["warehouseId"])),
		refField("originSalesOrderId", soID),
		scalarField("afterSalesType", as.Type),
		scalarField("bizDate", todayStr()),
		scalarField("internalOffsetCents", int64(0)),
		scalarField("refundDueCents", int64(0)),
		scalarField("refundPaidCents", int64(0)),
		scalarField("requireReceiveFirst", reqRecv),
	}, opSeed+":hdr")
	if err != nil {
		return nil, err
	}
	if reqRecv && as.Qty > 0 {
		sLines, _ := a.querySourceAll(ctx, bookMode, "R-salesLine")
		var originSL map[string]any
		for _, sl := range sLines {
			if refID(sl["salesOrderId"]) == soID {
				originSL = sl
				break
			}
		}
		if originSL != nil {
			_, err = a.writeEntity(ctx, bookMode, "afterSaleLine", "create", "", "", []writeField{
				scalarField("lineKey", "ASL-"+opIDFromSeed(opSeed)[:12]),
				refField("afterSalesOrderId", asRec.ID),
				scalarField("direction", "return_in"),
				refField("originSalesLineId", valString(originSL["id"])),
				refField("skuId", refID(originSL["skuId"])),
				scalarField("qty", as.Qty),
				scalarField("unitRefundCents", int64(0)),
				scalarField("lineRefundCents", int64(0)),
				scalarField("inspectCondition", "good"),
			}, opSeed+":line")
			if err != nil {
				return nil, err
			}
		}
	}
	created, err := a.getEntity(ctx, bookMode, "afterSalesOrder", asRec.ID)
	if err == nil {
		as.AsNo = valString(created["asNo"])
		as.GoodsStatus = valString(created["goodsStatus"])
		as.FinanceStatus = valString(created["financeStatus"])
	} else {
		as.AsNo = asRec.ID
		as.GoodsStatus = "requested"
		as.FinanceStatus = "unsettled"
	}
	return &as, nil
}

func (a *MagicPlatformAdapter) findAfterSales(ctx context.Context, bookMode, asNo string) (map[string]any, error) {
	orders, err := a.querySourceAll(ctx, bookMode, "R-afterSalesOrder")
	if err != nil {
		return nil, err
	}
	for _, as := range orders {
		if valString(as["asNo"]) == asNo || valString(as["id"]) == asNo {
			return as, nil
		}
	}
	return nil, NewBizError(ErrInvalidInput, "售后单不存在: "+asNo, nil)
}

func (a *MagicPlatformAdapter) InspectAfterSales(ctx context.Context, bookMode, _, _, asNo string, good bool) (*AfterSalesOrder, error) {
	target, err := a.findAfterSales(ctx, bookMode, asNo)
	if err != nil {
		return nil, err
	}
	id := valString(target["id"])
	ver := valString(target["version"])
	st := valString(target["goodsStatus"])
	if st == "requested" {
		awRes, err := a.execEntityAction(ctx, bookMode, "afterSalesOrder", "await-return", id, ver, false, nil, nil, "as-await:"+id)
		if err != nil {
			return nil, err
		}
		ver = valString(awRes["version"])
	}
	if !good {
		// afterSaleLine closes HTTP update; inspect-goods reads afterSaleLine.inspectCondition.
		lines, _ := a.querySourceAll(ctx, bookMode, "R-afterSaleLine")
		hasDefect := false
		for _, l := range lines {
			if refID(l["afterSalesOrderId"]) == id && valString(l["inspectCondition"]) == "defective" {
				hasDefect = true
				break
			}
		}
		if !hasDefect {
			return nil, NewBizError(ErrInvalidState, "残次验货需售后明细预先标记为 defective（请在 ClearLedger 工作台核定明细品相）", nil)
		}
	}
	if _, err := a.execEntityAction(ctx, bookMode, "afterSalesOrder", "inspect-goods", id, ver, false, nil, nil, "as-inspect:"+id); err != nil {
		return nil, err
	}
	return &AfterSalesOrder{
		AsNo:          valString(target["asNo"]),
		Type:          valString(target["afterSalesType"]),
		GoodsStatus:   "inspected",
		FinanceStatus: valString(target["financeStatus"]),
	}, nil
}

func (a *MagicPlatformAdapter) CloseAfterSales(ctx context.Context, bookMode, asNo string) (*AfterSalesOrder, error) {
	target, err := a.findAfterSales(ctx, bookMode, asNo)
	if err != nil {
		return nil, err
	}
	id := valString(target["id"])
	if _, err := a.execEntityAction(ctx, bookMode, "afterSalesOrder", "close", id, valString(target["version"]), false, nil, nil, "as-close:"+id); err != nil {
		return nil, err
	}
	return &AfterSalesOrder{
		AsNo:          valString(target["asNo"]),
		Type:          valString(target["afterSalesType"]),
		GoodsStatus:   "closed",
		FinanceStatus: valString(target["financeStatus"]),
	}, nil
}

func (a *MagicPlatformAdapter) ListVouchers(ctx context.Context, bookMode string) ([]PaymentVoucher, error) {
	vouchers, err := a.querySourceAll(ctx, bookMode, "R-paymentVoucher")
	if err != nil {
		return nil, err
	}
	settlements, _ := a.querySourceAll(ctx, bookMode, "R-arApSettlement")
	salesOrders, _ := a.querySourceAll(ctx, bookMode, "R-salesOrder")
	soNoByID := map[string]string{}
	for _, so := range salesOrders {
		soNoByID[valString(so["id"])] = valString(so["soNo"])
	}
	refByVoucher := map[string]string{}
	hasReversal := map[string]bool{}
	for _, s := range settlements {
		vid := refID(s["voucherId"])
		if valBool(s["isReversal"]) {
			hasReversal[vid] = true
		}
		if refByVoucher[vid] == "" {
			if sid := refID(s["salesOrderId"]); sid != "" {
				refByVoucher[vid] = soNoByID[sid]
			} else {
				refByVoucher[vid] = valString(s["targetType"])
			}
		}
	}
	out := make([]PaymentVoucher, 0, len(vouchers))
	for _, v := range vouchers {
		id := valString(v["id"])
		out = append(out, PaymentVoucher{
			No:          valString(v["voucherNo"]),
			Ref:         refByVoucher[id],
			Direction:   valString(v["direction"]),
			Channel:     displayChannel(valString(v["channel"])),
			AmountCents: valInt64(v["amountCents"]),
			Status:      valString(v["status"]),
			IsReversal:  hasReversal[id] && valString(v["status"]) == "reversed",
			EvidenceURI: valString(v["evidenceUri"]),
		})
	}
	return out, nil
}

func (a *MagicPlatformAdapter) ConfirmVoucher(ctx context.Context, bookMode string, v PaymentVoucher) (*PaymentVoucher, error) {
	if v.AmountCents <= 0 {
		return nil, NewBizError(ErrInvalidInput, "凭证金额必须为正数（分）", nil)
	}
	if v.Ref == "" {
		return nil, NewBizError(ErrInvalidInput, "请指定关联销售单号", nil)
	}
	orders, err := a.querySourceAll(ctx, bookMode, "R-salesOrder")
	if err != nil {
		return nil, err
	}
	var targetSO map[string]any
	for _, so := range orders {
		if valString(so["soNo"]) == v.Ref || valString(so["id"]) == v.Ref {
			targetSO = so
			break
		}
	}
	if targetSO == nil {
		return nil, NewBizError(ErrInvalidInput, "未找到关联销售单: "+v.Ref, nil)
	}
	dir := v.Direction
	if dir == "" {
		dir = "in_receipt"
	}
	today := todayStr()
	opSeed := fmt.Sprintf("pay:%s:%d:%d", valString(targetSO["id"]), v.AmountCents, time.Now().UnixNano())
	pvRec, err := a.writeEntity(ctx, bookMode, "paymentVoucher", "create", "", "", []writeField{
		refField("storeId", refID(targetSO["storeId"])),
		refField("partyId", refID(targetSO["customerId"])),
		scalarField("direction", dir),
		scalarField("channel", normalizeChannel(v.Channel)),
		scalarField("amountCents", v.AmountCents),
		scalarField("unallocatedCents", v.AmountCents),
		scalarField("bizDate", today),
	}, opSeed+":pv")
	if err != nil {
		return nil, err
	}
	_, err = a.writeEntity(ctx, bookMode, "arApSettlement", "create", "", "", []writeField{
		scalarField("settlementNo", "STL-"+opIDFromSeed(opSeed)[:12]),
		refField("voucherId", pvRec.ID),
		scalarField("targetType", "sales_order"),
		refField("salesOrderId", valString(targetSO["id"])),
		scalarField("settledCents", v.AmountCents),
		scalarField("isInternalOffset", false),
		scalarField("isReversal", false),
		scalarField("applied", false),
		scalarField("bizDate", today),
	}, opSeed+":stl")
	if err != nil {
		return nil, err
	}
	pvVer := pvRec.Version
	if freshPV, fErr := a.getEntity(ctx, bookMode, "paymentVoucher", pvRec.ID); fErr == nil {
		if fv := valString(freshPV["version"]); fv != "" {
			pvVer = fv
		}
	}
	res, err := a.execEntityAction(ctx, bookMode, "paymentVoucher", "confirm", pvRec.ID, pvVer, false, nil, nil, opSeed+":confirm")
	if err != nil {
		return nil, err
	}
	vNo := pvRec.ID
	if rm := actionOutput(res); rm != nil {
		if s := valString(rm["voucherNo"]); s != "" {
			vNo = s
		}
	}
	v.No = vNo
	v.Status = "confirmed"
	v.Direction = dir
	v.Channel = displayChannel(normalizeChannel(v.Channel))
	return &v, nil
}

func (a *MagicPlatformAdapter) ReverseVoucher(ctx context.Context, bookMode, voucherNo string) (*PaymentVoucher, error) {
	vouchers, err := a.querySourceAll(ctx, bookMode, "R-paymentVoucher")
	if err != nil {
		return nil, err
	}
	var target map[string]any
	for _, v := range vouchers {
		if valString(v["voucherNo"]) == voucherNo || valString(v["id"]) == voucherNo {
			target = v
			break
		}
	}
	if target == nil {
		return nil, NewBizError(ErrInvalidInput, "凭证不存在: "+voucherNo, nil)
	}
	id := valString(target["id"])
	if _, err := a.execEntityAction(ctx, bookMode, "paymentVoucher", "reverse", id, valString(target["version"]), false, nil, nil, "pv-rev:"+id); err != nil {
		return nil, err
	}
	return &PaymentVoucher{
		No:          valString(target["voucherNo"]) + "-冲",
		Direction:   valString(target["direction"]),
		Channel:     displayChannel(valString(target["channel"])),
		AmountCents: -valInt64(target["amountCents"]),
		Status:      "reversed",
		IsReversal:  true,
	}, nil
}

func (a *MagicPlatformAdapter) AuditHealth(ctx context.Context, bookMode string) (*HealthAuditResult, error) {
	res, err := a.execAppAction(ctx, bookMode, "audit-ledger-health", nil, fmt.Sprintf("audit:%d", time.Now().UnixNano()))
	if err != nil {
		return nil, err
	}
	rm := actionOutput(res)
	if rm == nil {
		return &HealthAuditResult{}, nil
	}
	return &HealthAuditResult{
		NegDebtCount:      int(valInt64(rm["negativeDebtCount"])),
		PendingPriceCount: int(valInt64(rm["pendingPurchaseLines"])),
		OpenBatchCount:    int(valInt64(rm["openReceiptBatches"])),
		PendingASCount:    int(valInt64(rm["pendingAfterSales"])),
	}, nil
}

func (a *MagicPlatformAdapter) OpsOverview(ctx context.Context, bookMode string) (*OpsOverview, error) {
	ov := &OpsOverview{}
	if pos, err := a.querySourceAll(ctx, bookMode, "R-purchaseOrder"); err == nil {
		ov.PurchaseOrderCount = len(pos)
	}
	if led, err := a.querySourceAll(ctx, bookMode, "R-inventoryLedger"); err == nil {
		ov.HistoryCount = len(led)
	}
	if ships, err := a.querySourceAll(ctx, bookMode, "R-shipment"); err == nil {
		ov.ShipmentCount = len(ships)
	}
	if vs, err := a.querySourceAll(ctx, bookMode, "R-paymentVoucher"); err == nil {
		ov.VoucherCount = len(vs)
	}
	if bals, err := a.querySourceAll(ctx, bookMode, "R-inventoryBalance"); err == nil {
		for _, b := range bals {
			if valInt64(b["negativeDebtQty"]) > 0 {
				ov.NegDebtTodos++
			}
		}
	}
	if rbs, err := a.querySourceAll(ctx, bookMode, "R-receiptBatch"); err == nil {
		for _, r := range rbs {
			if s := valString(r["status"]); s == "open" || s == "partial" {
				ov.OpenBatchTodos++
			}
		}
	}
	if ass, err := a.querySourceAll(ctx, bookMode, "R-afterSalesOrder"); err == nil {
		for _, as := range ass {
			if s := valString(as["goodsStatus"]); s == "requested" || s == "awaiting_return" {
				ov.PendingASTodos++
			}
		}
	}
	// Best-effort observation API check (does not block overview if role omits observation perms).
	_, _ = a.queryObservation(ctx, bookMode, "todos")
	return ov, nil
}

func (a *MagicPlatformAdapter) ListHistory(ctx context.Context, bookMode string) ([]HistoryEntry, error) {
	out := make([]HistoryEntry, 0)
	if sos, err := a.querySourceAll(ctx, bookMode, "R-salesOrder"); err == nil {
		for _, so := range sos {
			out = append(out, HistoryEntry{
				No:          valString(so["soNo"]),
				Kind:        "销售",
				Summary:     "销售单 " + valString(so["soNo"]),
				AmountCents: valInt64(so["grossAmountCents"]) - valInt64(so["headerDiscountCents"]),
				Status:      valString(so["status"]),
				Time:        valString(so["bizDate"]),
			})
		}
	}
	if rbs, err := a.querySourceAll(ctx, bookMode, "R-receiptBatch"); err == nil {
		for _, rb := range rbs {
			out = append(out, HistoryEntry{
				No:          valString(rb["batchNo"]),
				Kind:        "入库",
				Summary:     fmt.Sprintf("实到 %d 件", valInt64(rb["actualArrivedQty"])),
				AmountCents: 0,
				Status:      valString(rb["status"]),
				Time:        valString(rb["bizDate"]),
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].No > out[j].No
	})
	return out, nil
}

func (a *MagicPlatformAdapter) ResetDemo(_ context.Context) error {
	return NewBizError(ErrInvalidState, "远程 ClearLedger 练习实例不支持直接清空，请通过平台部署重建练习账实例", nil)
}

func isBizErrorCode(err error, code string) bool {
	var be *BizError
	return errors.As(err, &be) && be.Code == code
}
