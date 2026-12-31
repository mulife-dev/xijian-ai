package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// DraftRecord is the server-authoritative draft row stored in BFF SQLite.
type DraftRecord struct {
	DraftID      string `json:"draftId"`
	BookMode     string `json:"bookMode"`
	StoreID      string `json:"storeId"`
	WarehouseID  string `json:"warehouseId"`
	Role         string `json:"role"`
	Kind         string `json:"kind"`
	PayloadJSON  string `json:"payloadJson"`
	DraftRev     int64  `json:"draftRev"`
	ConfirmToken string `json:"confirmToken"`
	Archived     bool   `json:"archived"`
	UpdatedAt    int64  `json:"updatedAt"`
}

// OutboxRecord tracks idempotent commit execution and partial-failure recovery.
type OutboxRecord struct {
	IdempotencyKey string `json:"idempotencyKey"`
	DraftID        string `json:"draftId"`
	Status         string `json:"status"` // PRECHECK | WRITING_REMOTE | ACTION_POSTING | COMMITTED | NEED_RECOVERY | FAILED
	RemoteDocID    string `json:"remoteDocId"`
	ResultJSON     string `json:"resultJson"`
	ErrorCode      string `json:"errorCode"`
	CreatedAt      int64  `json:"createdAt"`
	UpdatedAt      int64  `json:"updatedAt"`
}

// ImageVector stores style image embeddings scoped to provider+model+dim.
type ImageVector struct {
	SpuID        string `json:"spuId"`
	EvidenceID   string `json:"evidenceId"`
	SHA256       string `json:"sha256"`
	ProviderID   string `json:"providerId"`
	ModelVersion string `json:"modelVersion"`
	Dim          int    `json:"dim"`
	VectorJSON   string `json:"vectorJson"`
	Status       string `json:"status"` // active | inactive
	UpdatedAt    int64  `json:"updatedAt"`
}

// TraceEntry is a redacted ring-buffer diagnostic trace row.
type TraceEntry struct {
	TraceID   string `json:"traceId"`
	Tag       string `json:"tag"`
	Detail    string `json:"detail"`
	CreatedAt int64  `json:"createdAt"`
}

// DualStore physically isolates prod_bff.db and demo_bff.db.
// It ONLY stores AI/interaction auxiliary data (never authoritative ledger stock/AR/AP).
type DualStore struct {
	mu      sync.Mutex
	dataDir string
	prod    *sql.DB
	demo    *sql.DB
}

func openOne(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;`); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func migrate(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS drafts (
			draft_id TEXT PRIMARY KEY,
			book_mode TEXT NOT NULL,
			store_id TEXT NOT NULL,
			warehouse_id TEXT NOT NULL,
			role TEXT NOT NULL,
			kind TEXT NOT NULL,
			payload_json TEXT NOT NULL,
			draft_rev INTEGER NOT NULL DEFAULT 1,
			confirm_token TEXT NOT NULL DEFAULT '',
			archived INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS outbox_commits (
			idempotency_key TEXT PRIMARY KEY,
			draft_id TEXT NOT NULL,
			status TEXT NOT NULL,
			remote_doc_id TEXT NOT NULL DEFAULT '',
			result_json TEXT NOT NULL DEFAULT '',
			error_code TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS ai_media_cache (
			sha256 TEXT PRIMARY KEY,
			provider TEXT NOT NULL,
			result_json TEXT NOT NULL,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS ai_quota_usage (
			provider TEXT NOT NULL,
			window_key TEXT NOT NULL,
			unit TEXT NOT NULL,
			used INTEGER NOT NULL DEFAULT 0,
			reserved INTEGER NOT NULL DEFAULT 0,
			tripped_429 INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (provider, window_key)
		)`,
		`CREATE TABLE IF NOT EXISTS ai_image_vectors (
			spu_id TEXT NOT NULL,
			evidence_id TEXT NOT NULL,
			sha256 TEXT NOT NULL,
			provider_id TEXT NOT NULL,
			model_version TEXT NOT NULL,
			dim INTEGER NOT NULL,
			vector_json TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'active',
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (spu_id, evidence_id)
		)`,
		`CREATE TABLE IF NOT EXISTS ops_traces (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			trace_id TEXT NOT NULL,
			tag TEXT NOT NULL,
			detail TEXT NOT NULL,
			created_at INTEGER NOT NULL
		)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			return fmt.Errorf("migrate failed: %w", err)
		}
	}
	return nil
}

// OpenDualStore opens physically isolated prod_bff.db and demo_bff.db under dataDir.
func OpenDualStore(dataDir string) (*DualStore, error) {
	prod, err := openOne(filepath.Join(dataDir, "prod_bff.db"))
	if err != nil {
		return nil, err
	}
	demo, err := openOne(filepath.Join(dataDir, "demo_bff.db"))
	if err != nil {
		_ = prod.Close()
		return nil, err
	}
	return &DualStore{dataDir: dataDir, prod: prod, demo: demo}, nil
}

// Close closes both SQLite connections.
func (s *DualStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var e1, e2 error
	if s.prod != nil {
		e1 = s.prod.Close()
	}
	if s.demo != nil {
		e2 = s.demo.Close()
	}
	if e1 != nil {
		return e1
	}
	return e2
}

func (s *DualStore) dbFor(bookMode string) *sql.DB {
	if bookMode == "demo" {
		return s.demo
	}
	return s.prod
}

// ResetDemo atomically clears and recreates all tables in demo_bff.db only.
// prod_bff.db is completely untouched.
func (s *DualStore) ResetDemo() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tables := []string{"drafts", "outbox_commits", "ai_media_cache", "ai_quota_usage", "ai_image_vectors", "ops_traces"}
	tx, err := s.demo.Begin()
	if err != nil {
		return err
	}
	for _, tbl := range tables {
		if _, err := tx.Exec("DELETE FROM " + tbl); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// UpsertDraft persists the authoritative draft record.
func (s *DualStore) UpsertDraft(bookMode string, rec DraftRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec.UpdatedAt == 0 {
		rec.UpdatedAt = time.Now().Unix()
	}
	arch := 0
	if rec.Archived {
		arch = 1
	}
	_, err := s.dbFor(bookMode).Exec(`
		INSERT INTO drafts (draft_id, book_mode, store_id, warehouse_id, role, kind, payload_json, draft_rev, confirm_token, archived, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(draft_id) DO UPDATE SET
			store_id=excluded.store_id,
			warehouse_id=excluded.warehouse_id,
			role=excluded.role,
			kind=excluded.kind,
			payload_json=excluded.payload_json,
			draft_rev=excluded.draft_rev,
			confirm_token=excluded.confirm_token,
			archived=excluded.archived,
			updated_at=excluded.updated_at
	`, rec.DraftID, bookMode, rec.StoreID, rec.WarehouseID, rec.Role, rec.Kind, rec.PayloadJSON, rec.DraftRev, rec.ConfirmToken, arch, rec.UpdatedAt)
	return err
}

// GetDraft fetches a draft by ID from the selected book database.
func (s *DualStore) GetDraft(bookMode, draftID string) (*DraftRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rec DraftRecord
	var arch int
	err := s.dbFor(bookMode).QueryRow(`
		SELECT draft_id, book_mode, store_id, warehouse_id, role, kind, payload_json, draft_rev, confirm_token, archived, updated_at
		FROM drafts WHERE draft_id = ?`, draftID).
		Scan(&rec.DraftID, &rec.BookMode, &rec.StoreID, &rec.WarehouseID, &rec.Role, &rec.Kind, &rec.PayloadJSON, &rec.DraftRev, &rec.ConfirmToken, &arch, &rec.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rec.Archived = arch == 1
	return &rec, nil
}

// ArchiveExpiredDrafts marks unconfirmed drafts older than maxAge as archived (default 7 days).
func (s *DualStore) ArchiveExpiredDrafts(bookMode string, now time.Time, maxAge time.Duration) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := now.Add(-maxAge).Unix()
	res, err := s.dbFor(bookMode).Exec(`UPDATE drafts SET archived = 1, confirm_token = '' WHERE archived = 0 AND updated_at < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SaveOutbox inserts or updates an Outbox commit state row.
func (s *DualStore) SaveOutbox(bookMode string, rec OutboxRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().Unix()
	if rec.CreatedAt == 0 {
		rec.CreatedAt = now
	}
	rec.UpdatedAt = now
	_, err := s.dbFor(bookMode).Exec(`
		INSERT INTO outbox_commits (idempotency_key, draft_id, status, remote_doc_id, result_json, error_code, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(idempotency_key) DO UPDATE SET
			status=excluded.status,
			remote_doc_id=excluded.remote_doc_id,
			result_json=excluded.result_json,
			error_code=excluded.error_code,
			updated_at=excluded.updated_at
	`, rec.IdempotencyKey, rec.DraftID, rec.Status, rec.RemoteDocID, rec.ResultJSON, rec.ErrorCode, rec.CreatedAt, rec.UpdatedAt)
	return err
}

// GetOutbox retrieves an Outbox record by X-Idempotency-Key.
func (s *DualStore) GetOutbox(bookMode, idemKey string) (*OutboxRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rec OutboxRecord
	err := s.dbFor(bookMode).QueryRow(`
		SELECT idempotency_key, draft_id, status, remote_doc_id, result_json, error_code, created_at, updated_at
		FROM outbox_commits WHERE idempotency_key = ?`, idemKey).
		Scan(&rec.IdempotencyKey, &rec.DraftID, &rec.Status, &rec.RemoteDocID, &rec.ResultJSON, &rec.ErrorCode, &rec.CreatedAt, &rec.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// GetMediaCache looks up a cached AI result by SHA-256 hash.
func (s *DualStore) GetMediaCache(bookMode, sha string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var res string
	err := s.dbFor(bookMode).QueryRow(`SELECT result_json FROM ai_media_cache WHERE sha256 = ?`, sha).Scan(&res)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return res, true, nil
}

// SetMediaCache stores a cached AI result keyed by SHA-256.
func (s *DualStore) SetMediaCache(bookMode, sha, provider, resultJSON string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.dbFor(bookMode).Exec(`
		INSERT INTO ai_media_cache (sha256, provider, result_json, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(sha256) DO UPDATE SET provider=excluded.provider, result_json=excluded.result_json, created_at=excluded.created_at
	`, sha, provider, resultJSON, time.Now().Unix())
	return err
}

// UpsertImageVector saves or updates a style image embedding.
func (s *DualStore) UpsertImageVector(bookMode string, v ImageVector) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v.UpdatedAt == 0 {
		v.UpdatedAt = time.Now().Unix()
	}
	if v.Status == "" {
		v.Status = "active"
	}
	_, err := s.dbFor(bookMode).Exec(`
		INSERT INTO ai_image_vectors (spu_id, evidence_id, sha256, provider_id, model_version, dim, vector_json, status, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(spu_id, evidence_id) DO UPDATE SET
			sha256=excluded.sha256, provider_id=excluded.provider_id, model_version=excluded.model_version,
			dim=excluded.dim, vector_json=excluded.vector_json, status=excluded.status, updated_at=excluded.updated_at
	`, v.SpuID, v.EvidenceID, v.SHA256, v.ProviderID, v.ModelVersion, v.Dim, v.VectorJSON, v.Status, v.UpdatedAt)
	return err
}

// NeedsReindex reports true if any active vector does not match provider+model+dim.
func (s *DualStore) NeedsReindex(bookMode, providerID, modelVersion string, dim int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cnt int
	err := s.dbFor(bookMode).QueryRow(`
		SELECT COUNT(1) FROM ai_image_vectors
		WHERE status = 'active' AND (provider_id != ? OR model_version != ? OR dim != ?)`,
		providerID, modelVersion, dim).Scan(&cnt)
	return cnt > 0, err
}

// ListActiveVectors returns active image vectors for in-memory cosine screening.
func (s *DualStore) ListActiveVectors(bookMode string) ([]ImageVector, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.dbFor(bookMode).Query(`
		SELECT spu_id, evidence_id, sha256, provider_id, model_version, dim, vector_json, status, updated_at
		FROM ai_image_vectors WHERE status = 'active'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ImageVector
	for rows.Next() {
		var v ImageVector
		if err := rows.Scan(&v.SpuID, &v.EvidenceID, &v.SHA256, &v.ProviderID, &v.ModelVersion, &v.Dim, &v.VectorJSON, &v.Status, &v.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// AppendTrace appends a redacted trace entry and keeps the most recent 20 rows.
func (s *DualStore) AppendTrace(bookMode, traceID, tag, detail string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	db := s.dbFor(bookMode)
	if _, err := db.Exec(`INSERT INTO ops_traces (trace_id, tag, detail, created_at) VALUES (?, ?, ?, ?)`,
		traceID, tag, detail, time.Now().Unix()); err != nil {
		return err
	}
	_, _ = db.Exec(`DELETE FROM ops_traces WHERE id NOT IN (SELECT id FROM ops_traces ORDER BY id DESC LIMIT 20)`)
	return nil
}

// ListTraces returns up to 20 most recent trace entries.
func (s *DualStore) ListTraces(bookMode string) ([]TraceEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.dbFor(bookMode).Query(`SELECT trace_id, tag, detail, created_at FROM ops_traces ORDER BY id DESC LIMIT 20`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TraceEntry
	for rows.Next() {
		var e TraceEntry
		if err := rows.Scan(&e.TraceID, &e.Tag, &e.Detail, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
