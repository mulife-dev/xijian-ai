package service

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/mulife-dev/xijian-ai/internal/ledger"
)

const MaxMediaBytes = 10 * 1024 * 1024 // 10 MiB matching ClearLedger MP-03 fileRefs

var allowedMediaTypes = map[string]bool{
	"image/jpeg":      true,
	"image/png":       true,
	"image/webp":      true,
	"application/pdf": true,
}

// MediaBridge manages temporary uploads under media/tmp/, deduplicates (spuId, sha256),
// issues mock magicFile bound_ references, and garbage-collects expired orphan files.
type MediaBridge struct {
	mu     sync.Mutex
	tmpDir string
	bound  map[string]string // key: spuId|sha256 -> bound_ ref
}

func NewMediaBridge(tmpDir string) *MediaBridge {
	return &MediaBridge{tmpDir: tmpDir, bound: map[string]string{}}
}

// SaveTemp validates size/contentType and stores draft media under media/tmp/.
func (b *MediaBridge) SaveTemp(contentType string, data []byte, allowPDF bool) (sha, path string, err error) {
	if len(data) == 0 || len(data) > MaxMediaBytes {
		return "", "", ledger.NewBizError(ledger.ErrInvalidInput, "文件大小须在 1B~10MiB 之间", nil)
	}
	if !allowedMediaTypes[contentType] || (contentType == "application/pdf" && !allowPDF) {
		return "", "", ledger.NewBizError(ledger.ErrInvalidInput, "不支持的文件格式: "+contentType, nil)
	}
	sum := sha256.Sum256(data)
	sha = hex.EncodeToString(sum[:])
	if err := os.MkdirAll(b.tmpDir, 0o755); err != nil {
		return "", "", err
	}
	path = filepath.Join(b.tmpDir, sha+".bin")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", "", err
	}
	return sha, path, nil
}

// BindManagedRef deduplicates by (spuId, sha256) and returns a ClearLedger bound_ URI.
func (b *MediaBridge) BindManagedRef(spuID, sha string) (ref string, reused bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	k := spuID + "|" + sha
	if prev, ok := b.bound[k]; ok {
		return prev, true
	}
	ref = fmt.Sprintf("bound_%s_%s", spuID, sha[:12])
	b.bound[k] = ref
	_ = os.Remove(filepath.Join(b.tmpDir, sha+".bin"))
	return ref, false
}

// CleanupOrphans deletes temp files older than maxAge (default 7 days).
func (b *MediaBridge) CleanupOrphans(now time.Time, maxAge time.Duration) (int, error) {
	entries, err := os.ReadDir(b.tmpDir)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if now.Sub(info.ModTime()) > maxAge {
			if os.Remove(filepath.Join(b.tmpDir, e.Name())) == nil {
				removed++
			}
		}
	}
	return removed, nil
}
