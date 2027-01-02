package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

var (
	// ErrForbiddenRole indicates a valid platform token has no usable xijian-ai role scope.
	ErrForbiddenRole = errors.New("当前平台账号未获授细简AI访问权限")
)

const (
	defaultAudience    = "api://xijian-ai"
	jwksCacheTTL       = 5 * time.Minute
	clockSkewTolerance = 30 * time.Second
)

// OIDCConfig configures platform OAuth2 RS256 JWKS verification.
type OIDCConfig struct {
	Issuer          string
	ClientID        string
	CASEndpoint     string
	TargetNamespace string
	Audience        string
	InsecureTLS     bool
	HTTPClient      *http.Client
}

// OIDCVerifier verifies platform RS256 access tokens against JWKS with zero external dependencies.
type OIDCVerifier struct {
	issuer          string
	clientID        string
	targetNamespace string
	audience        string
	jwksURLs        []string
	client          *http.Client
	nowFunc         func() time.Time

	mu        sync.RWMutex
	keys      map[string]*rsa.PublicKey
	fetchedAt time.Time
}

// NewOIDCVerifier constructs an RS256 JWKS token verifier.
func NewOIDCVerifier(cfg OIDCConfig) *OIDCVerifier {
	issuer := strings.TrimRight(strings.TrimSpace(cfg.Issuer), "/")
	casEP := strings.TrimRight(strings.TrimSpace(cfg.CASEndpoint), "/")
	aud := strings.TrimSpace(cfg.Audience)
	if aud == "" {
		aud = defaultAudience
	}

	var urls []string
	addURL := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" {
			return
		}
		for _, ex := range urls {
			if ex == u {
				return
			}
		}
		urls = append(urls, u)
	}
	if casEP != "" {
		addURL(casEP + "/api/v1/cas/oauth/jwks")
		addURL(casEP + "/oauth/jwks")
	}
	if issuer != "" {
		addURL(issuer + "/oauth/jwks")
		addURL(issuer + "/api/v1/cas/oauth/jwks")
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
		client = &http.Client{Timeout: 8 * time.Second, Transport: tr}
	}

	return &OIDCVerifier{
		issuer:          issuer,
		clientID:        strings.TrimSpace(cfg.ClientID),
		targetNamespace: strings.TrimSpace(cfg.TargetNamespace),
		audience:        aud,
		jwksURLs:        urls,
		client:          client,
		nowFunc:         time.Now,
		keys:            map[string]*rsa.PublicKey{},
	}
}

type jwkSet struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}

type authGrant struct {
	Owner  string   `json:"owner"`
	Scopes []string `json:"scopes"`
}

type accessTokenClaims struct {
	Iss                 string      `json:"iss"`
	Sub                 string      `json:"sub"`
	Aud                 any         `json:"aud"`
	Exp                 int64       `json:"exp"`
	Nbf                 int64       `json:"nbf"`
	Iat                 int64       `json:"iat"`
	Scope               string      `json:"scope"`
	TokenUse            string      `json:"token_use"`
	Namespace           string      `json:"namespace"`
	ActiveNamespace     string      `json:"active_namespace"`
	PreferredUsername   string      `json:"preferred_username"`
	Name                string      `json:"name"`
	AuthorizationGrants []authGrant `json:"authorization_grants"`
}

func (v *OIDCVerifier) getKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	now := v.nowFunc()
	v.mu.RLock()
	fresh := len(v.keys) > 0 && now.Sub(v.fetchedAt) < jwksCacheTTL
	pub, ok := v.keys[kid]
	v.mu.RUnlock()
	if fresh && ok {
		return pub, nil
	}
	if fresh && kid == "" && len(v.keys) == 1 {
		v.mu.RLock()
		for _, k := range v.keys {
			v.mu.RUnlock()
			return k, nil
		}
		v.mu.RUnlock()
	}

	if err := v.refreshJWKS(ctx); err != nil {
		// Fall back to stale cached key if available during transient outage.
		v.mu.RLock()
		stale, staleOK := v.keys[kid]
		v.mu.RUnlock()
		if staleOK {
			return stale, nil
		}
		return nil, err
	}

	v.mu.RLock()
	defer v.mu.RUnlock()
	if pub, ok = v.keys[kid]; ok {
		return pub, nil
	}
	if kid == "" && len(v.keys) == 1 {
		for _, k := range v.keys {
			return k, nil
		}
	}
	return nil, fmt.Errorf("%w: 未知签名密钥 kid=%q", ErrUnauthorized, kid)
}

func (v *OIDCVerifier) refreshJWKS(ctx context.Context) error {
	if len(v.jwksURLs) == 0 {
		return fmt.Errorf("%w: 未配置 JWKS 地址", ErrUnauthorized)
	}
	var lastErr error
	for _, u := range v.jwksURLs {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			lastErr = err
			continue
		}
		// Never attach Authorization header to OAuth metadata / JWKS endpoints.
		req.Header.Set("Accept", "application/json")
		resp, err := v.client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		var set jwkSet
		decodeErr := json.NewDecoder(resp.Body).Decode(&set)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("JWKS %s returned HTTP %d", u, resp.StatusCode)
			continue
		}
		if decodeErr != nil {
			lastErr = fmt.Errorf("JWKS decode %s: %w", u, decodeErr)
			continue
		}
		parsed := make(map[string]*rsa.PublicKey, len(set.Keys))
		for _, k := range set.Keys {
			if k.Kty != "RSA" || k.N == "" || k.E == "" {
				continue
			}
			if k.Use != "" && k.Use != "sig" {
				continue
			}
			pub, err := parseRSAPublicJWK(k.N, k.E)
			if err != nil {
				continue
			}
			parsed[k.Kid] = pub
		}
		if len(parsed) == 0 {
			lastErr = fmt.Errorf("JWKS %s contained no usable RSA keys", u)
			continue
		}
		v.mu.Lock()
		v.keys = parsed
		v.fetchedAt = v.nowFunc()
		v.mu.Unlock()
		return nil
	}
	if lastErr == nil {
		lastErr = errors.New("JWKS unavailable")
	}
	return fmt.Errorf("%w: %v", ErrUnauthorized, lastErr)
}

func parseRSAPublicJWK(nStr, eStr string) (*rsa.PublicKey, error) {
	nb, err := base64.RawURLEncoding.DecodeString(nStr)
	if err != nil {
		return nil, err
	}
	eb, err := base64.RawURLEncoding.DecodeString(eStr)
	if err != nil {
		return nil, err
	}
	n := new(big.Int).SetBytes(nb)
	e := 0
	for _, b := range eb {
		e = (e << 8) | int(b)
	}
	if n.Sign() <= 0 || e < 3 {
		return nil, errors.New("invalid RSA modulus or exponent")
	}
	return &rsa.PublicKey{N: n, E: e}, nil
}

// VerifyAccessToken validates an RS256 OAuth2 access token and maps platform scopes to a xijian-ai role.
func (v *OIDCVerifier) VerifyAccessToken(ctx context.Context, rawJWT string) (*Session, error) {
	parts := strings.Split(strings.TrimSpace(rawJWT), ".")
	if len(parts) != 3 {
		return nil, ErrUnauthorized
	}

	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrUnauthorized
	}
	var hdr jwtHeader
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return nil, ErrUnauthorized
	}
	if hdr.Alg != "RS256" {
		return nil, fmt.Errorf("%w: 不支持的算法 %q", ErrUnauthorized, hdr.Alg)
	}

	pub, err := v.getKey(ctx, hdr.Kid)
	if err != nil {
		return nil, err
	}

	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrUnauthorized
	}
	signedInput := parts[0] + "." + parts[1]
	sum := sha256.Sum256([]byte(signedInput))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
		return nil, fmt.Errorf("%w: 签名校验失败", ErrUnauthorized)
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrUnauthorized
	}
	var claims accessTokenClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, ErrUnauthorized
	}

	if claims.TokenUse != "" && claims.TokenUse != "access_token" {
		return nil, fmt.Errorf("%w: token_use 非 access_token", ErrUnauthorized)
	}

	nowUnix := v.nowFunc().Unix()
	if claims.Exp <= 0 || nowUnix > claims.Exp+int64(clockSkewTolerance.Seconds()) {
		return nil, fmt.Errorf("%w: 令牌已过期", ErrUnauthorized)
	}
	if claims.Nbf > 0 && nowUnix+int64(clockSkewTolerance.Seconds()) < claims.Nbf {
		return nil, fmt.Errorf("%w: 令牌尚未生效", ErrUnauthorized)
	}

	if v.issuer != "" && strings.TrimRight(claims.Iss, "/") != v.issuer {
		return nil, fmt.Errorf("%w: iss 不匹配", ErrUnauthorized)
	}
	if !audienceContains(claims.Aud, v.audience) {
		return nil, fmt.Errorf("%w: aud 不包含 %s", ErrUnauthorized, v.audience)
	}

	ns := strings.TrimSpace(claims.ActiveNamespace)
	if ns == "" {
		ns = strings.TrimSpace(claims.Namespace)
	}
	if v.targetNamespace != "" && ns != "" && ns != v.targetNamespace {
		return nil, fmt.Errorf("%w: 命名空间不匹配", ErrUnauthorized)
	}
	if ns == "" {
		ns = "default"
	}

	sub := strings.TrimSpace(claims.Sub)
	if sub == "" {
		return nil, fmt.Errorf("%w: 缺少 sub", ErrUnauthorized)
	}

	scopeSet := collectScopes(claims.Scope, claims.AuthorizationGrants)
	role, ok := MapScopesToRole(scopeSet)
	if !ok {
		return nil, ErrForbiddenRole
	}

	displayName := strings.TrimSpace(claims.Name)
	if displayName == "" {
		displayName = strings.TrimSpace(claims.PreferredUsername)
	}
	if displayName == "" {
		displayName = sub
	}

	return &Session{
		Username:    sub,
		DisplayName: displayName,
		Role:        role,
		TenantID:    ns,
		CreatedAt:   time.Unix(claims.Iat, 0),
		ExpiresAt:   time.Unix(claims.Exp, 0),
	}, nil
}

func audienceContains(aud any, target string) bool {
	if target == "" {
		return true
	}
	switch v := aud.(type) {
	case string:
		return v == target
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && s == target {
				return true
			}
		}
	}
	return false
}

func collectScopes(scopeStr string, grants []authGrant) map[string]bool {
	out := map[string]bool{}
	for _, s := range strings.Fields(scopeStr) {
		out[s] = true
	}
	for _, g := range grants {
		for _, s := range g.Scopes {
			if s = strings.TrimSpace(s); s != "" {
				out[s] = true
			}
		}
	}
	return out
}

// MapScopesToRole maps platform OAuth2 scopes onto the 7 xijian-ai CAS role templates.
func MapScopesToRole(scopes map[string]bool) (string, bool) {
	hasSales := scopes["xijian-ai.usage.sales.write"]
	hasWh := scopes["xijian-ai.usage.warehouse.write"]
	hasBuyer := scopes["xijian-ai.usage.buyer.write"]
	hasFin := scopes["xijian-ai.usage.finance.write"]
	hasAdminWrite := scopes["xijian-ai.management.admin.write"]
	hasRead := scopes["xijian-ai.usage.read"]
	hasObs := scopes["xijian-ai.operations.observe.read"]

	switch {
	case hasAdminWrite || (hasSales && hasWh && hasBuyer && hasFin):
		return "store-owner", true
	case hasBuyer:
		return "buyer", true
	case hasSales:
		return "retail-sales", true
	case hasWh:
		return "warehouse-keeper", true
	case hasFin:
		return "finance-auditor", true
	case hasRead:
		return "readonly-auditor", true
	case hasObs:
		return "observation-ops", true
	default:
		return "", false
	}
}
