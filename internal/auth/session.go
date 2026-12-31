package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

const (
	MaxFailedAttempts = 5
	LockDuration      = 15 * time.Minute
	SessionTTL        = 24 * time.Hour
	CookieName        = "xijian_session"
)

var (
	ErrInvalidCreds = errors.New("账号或密码错误")
	ErrAccountLock  = errors.New("连续失败 5 次，账号已锁定 15 分钟")
	ErrUnauthorized = errors.New("未登录或会话已失效")
)

type account struct {
	username     string
	displayName  string
	role         string
	salt         string
	passwordHash string
	failedCount  int
	lockedUntil  time.Time
}

// Session represents an authenticated account-level session tied to a CAS role.
type Session struct {
	Token       string    `json:"-"`
	Username    string    `json:"username"`
	DisplayName string    `json:"displayName"`
	Role        string    `json:"role"`
	TenantID    string    `json:"tenantId"`
	CreatedAt   time.Time `json:"createdAt"`
	ExpiresAt   time.Time `json:"expiresAt"`
	Revoked     bool      `json:"revoked"`
}

// SessionManager provides account login with brute-force lock and immediate revocation.
type SessionManager struct {
	mu       sync.RWMutex
	accounts map[string]*account
	sessions map[string]*Session
	nowFunc  func() time.Time
}

func hashPassword(salt, password string) string {
	sum := sha256.Sum256([]byte(salt + ":" + password))
	return hex.EncodeToString(sum[:])
}

// NewSessionManager seeds the 7 prototype accounts (matching ClearLedger CAS templates).
// Production deployments should replace authentication with magicPlatform SSO/account API.
func NewSessionManager() *SessionManager {
	m := &SessionManager{
		accounts: make(map[string]*account),
		sessions: make(map[string]*Session),
		nowFunc:  time.Now,
	}
	seeds := []struct {
		user, name, role string
	}{
		{"owner", "店主账号", "store-owner"},
		{"buyer", "买手账号", "buyer"},
		{"sales", "零售销售账号", "retail-sales"},
		{"warehouse", "仓库理货账号", "warehouse-keeper"},
		{"finance", "财务账号", "finance-auditor"},
		{"auditor", "只读审计账号", "readonly-auditor"},
		{"ops", "运行观察账号", "observation-ops"},
	}
	for _, s := range seeds {
		salt := "xijian-salt-" + s.user
		m.accounts[s.user] = &account{
			username:     s.user,
			displayName:  s.name,
			role:         s.role,
			salt:         salt,
			passwordHash: hashPassword(salt, "123456"),
		}
	}
	return m
}

// Login validates credentials, enforces 5-attempt lockout, and issues a random token.
func (m *SessionManager) Login(username, password string) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.nowFunc()
	acc, ok := m.accounts[username]
	if !ok {
		return nil, ErrInvalidCreds
	}
	if now.Before(acc.lockedUntil) {
		return nil, ErrAccountLock
	}
	expected := hashPassword(acc.salt, password)
	if subtle.ConstantTimeCompare([]byte(expected), []byte(acc.passwordHash)) != 1 {
		acc.failedCount++
		if acc.failedCount >= MaxFailedAttempts {
			acc.lockedUntil = now.Add(LockDuration)
			acc.failedCount = 0
			return nil, ErrAccountLock
		}
		return nil, ErrInvalidCreds
	}
	acc.failedCount = 0
	acc.lockedUntil = time.Time{}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	tok := hex.EncodeToString(buf)
	sess := &Session{
		Token:       tok,
		Username:    acc.username,
		DisplayName: acc.displayName,
		Role:        acc.role,
		TenantID:    "default",
		CreatedAt:   now,
		ExpiresAt:   now.Add(SessionTTL),
	}
	m.sessions[tok] = sess
	cp := *sess
	return &cp, nil
}

// Validate checks whether a token is active, unexpired, and unrevoked.
func (m *SessionManager) Validate(token string) (*Session, error) {
	if token == "" {
		return nil, ErrUnauthorized
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	sess, ok := m.sessions[token]
	if !ok || sess.Revoked || m.nowFunc().After(sess.ExpiresAt) {
		return nil, ErrUnauthorized
	}
	cp := *sess
	return &cp, nil
}

// Revoke immediately invalidates a single session token.
func (m *SessionManager) Revoke(token string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if sess, ok := m.sessions[token]; ok {
		sess.Revoked = true
	}
}

// RevokeUser invalidates all active sessions for a departing employee instantly.
func (m *SessionManager) RevokeUser(username string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, sess := range m.sessions {
		if sess.Username == username && !sess.Revoked {
			sess.Revoked = true
			count++
		}
	}
	return count
}
