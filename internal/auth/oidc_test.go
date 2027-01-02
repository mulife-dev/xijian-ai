package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func makeTestRSA(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return priv
}

func makeJWK(kid string, pub *rsa.PublicKey) map[string]any {
	return map[string]any{
		"kty": "RSA",
		"use": "sig",
		"alg": "RS256",
		"kid": kid,
		"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}
}

func signJWT(t *testing.T, priv *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	hdr, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": kid})
	pay, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(pay)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestOIDCVerifier_RS256AndRoleMapping(t *testing.T) {
	priv1 := makeTestRSA(t)
	priv2 := makeTestRSA(t)
	var useSecond atomic.Bool
	var authHeaderSeen atomic.Bool

	jwksSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			authHeaderSeen.Store(true)
			http.Error(w, "authorization forbidden", http.StatusBadRequest)
			return
		}
		keys := []map[string]any{makeJWK("k1", &priv1.PublicKey)}
		if useSecond.Load() {
			keys = append(keys, makeJWK("k2", &priv2.PublicKey))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
	}))
	defer jwksSrv.Close()

	v := NewOIDCVerifier(OIDCConfig{
		Issuer:          "https://issuer.example.test",
		ClientID:        "client-spa",
		CASEndpoint:     jwksSrv.URL,
		TargetNamespace: "panel",
		Audience:        "api://xijian-ai",
	})
	now := time.Now()
	baseClaims := func(scope string) map[string]any {
		return map[string]any{
			"iss":              "https://issuer.example.test",
			"aud":              []string{"api://xijian-ai"},
			"sub":              "account:1001",
			"namespace":        "panel",
			"active_namespace": "panel",
			"iat":              now.Unix(),
			"exp":              now.Add(10 * time.Minute).Unix(),
			"scope":            scope,
			"token_use":        "access_token",
		}
	}

	// Verify 7 roles mapping
	cases := []struct {
		scope string
		want  string
	}{
		{"openid xijian-ai.management.admin.write", "store-owner"},
		{"openid xijian-ai.usage.sales.write xijian-ai.usage.warehouse.write xijian-ai.usage.buyer.write xijian-ai.usage.finance.write", "store-owner"},
		{"openid xijian-ai.usage.read xijian-ai.usage.buyer.write", "buyer"},
		{"openid xijian-ai.usage.read xijian-ai.usage.sales.write", "retail-sales"},
		{"openid xijian-ai.usage.read xijian-ai.usage.warehouse.write", "warehouse-keeper"},
		{"openid xijian-ai.usage.read xijian-ai.usage.finance.write", "finance-auditor"},
		{"openid xijian-ai.usage.read", "readonly-auditor"},
		{"openid xijian-ai.operations.observe.read", "observation-ops"},
	}
	for _, tc := range cases {
		tok := signJWT(t, priv1, "k1", baseClaims(tc.scope))
		sess, err := v.VerifyAccessToken(context.Background(), tok)
		if err != nil {
			t.Fatalf("scope %q verify failed: %v", tc.scope, err)
		}
		if sess.Role != tc.want || sess.Username != "account:1001" || sess.TenantID != "panel" {
			t.Fatalf("scope %q got role=%s sub=%s ns=%s, want %s", tc.scope, sess.Role, sess.Username, sess.TenantID, tc.want)
		}
	}
	if authHeaderSeen.Load() {
		t.Fatal("JWKS request must never send Authorization header")
	}

	// authorization_grants fallback
	grClaims := baseClaims("openid")
	grClaims["authorization_grants"] = []map[string]any{
		{"owner": "/applications/x", "scopes": []string{"xijian-ai.usage.finance.write"}},
	}
	if sess, err := v.VerifyAccessToken(context.Background(), signJWT(t, priv1, "k1", grClaims)); err != nil || sess.Role != "finance-auditor" {
		t.Fatalf("expected finance-auditor via authorization_grants, got %+v err=%v", sess, err)
	}

	// No usable scope -> ErrForbiddenRole
	if _, err := v.VerifyAccessToken(context.Background(), signJWT(t, priv1, "k1", baseClaims("openid profile"))); !errors.Is(err, ErrForbiddenRole) {
		t.Fatalf("expected ErrForbiddenRole, got %v", err)
	}

	// Wrong aud / iss / expired / tampered signature
	badAud := baseClaims("xijian-ai.usage.read")
	badAud["aud"] = []string{"api://other"}
	if _, err := v.VerifyAccessToken(context.Background(), signJWT(t, priv1, "k1", badAud)); err == nil {
		t.Fatal("expected audience rejection")
	}
	badIss := baseClaims("xijian-ai.usage.read")
	badIss["iss"] = "https://evil.example"
	if _, err := v.VerifyAccessToken(context.Background(), signJWT(t, priv1, "k1", badIss)); err == nil {
		t.Fatal("expected issuer rejection")
	}
	badExp := baseClaims("xijian-ai.usage.read")
	badExp["exp"] = now.Add(-2 * time.Minute).Unix()
	if _, err := v.VerifyAccessToken(context.Background(), signJWT(t, priv1, "k1", badExp)); err == nil {
		t.Fatal("expected expiration rejection")
	}
	badNs := baseClaims("xijian-ai.usage.read")
	badNs["active_namespace"] = "other-tenant"
	if _, err := v.VerifyAccessToken(context.Background(), signJWT(t, priv1, "k1", badNs)); err == nil {
		t.Fatal("expected namespace rejection")
	}
	goodTok := signJWT(t, priv1, "k1", baseClaims("xijian-ai.usage.read"))
	tampered := goodTok[:len(goodTok)-2] + "AA"
	if _, err := v.VerifyAccessToken(context.Background(), tampered); err == nil {
		t.Fatal("expected signature rejection")
	}

	// Unknown kid triggers JWKS refresh
	useSecond.Store(true)
	tok2 := signJWT(t, priv2, "k2", baseClaims("xijian-ai.usage.read"))
	sess2, err := v.VerifyAccessToken(context.Background(), tok2)
	if err != nil || sess2.Role != "readonly-auditor" {
		t.Fatalf("expected unknown kid refresh to succeed, got %+v err=%v", sess2, err)
	}
}
