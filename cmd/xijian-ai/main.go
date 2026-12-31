package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mulife-dev/xijian-ai/internal/ai"
	"github.com/mulife-dev/xijian-ai/internal/api"
	"github.com/mulife-dev/xijian-ai/internal/auth"
	"github.com/mulife-dev/xijian-ai/internal/ledger"
	"github.com/mulife-dev/xijian-ai/internal/service"
	"github.com/mulife-dev/xijian-ai/internal/store"
)

type aiSecretsFile struct {
	ASRKey   string `json:"asrKey"`
	EmbedKey string `json:"embedKey"`
	VLMKey   string `json:"vlmKey"`
	LLMKey   string `json:"llmKey"`
}

func loadOptionalAISecrets(path string) int {
	if strings.TrimSpace(path) == "" {
		return 0
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		log.Printf("AI secrets file unavailable (%s); continuing with zero-cost fallback mode", filepath.Base(path))
		return 0
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return 0
	}
	var sec aiSecretsFile
	if err := json.Unmarshal(raw, &sec); err != nil {
		log.Printf("AI secrets file invalid JSON (%s); continuing with zero-cost fallback mode", filepath.Base(path))
		return 0
	}
	count := 0
	for envKey, val := range map[string]string{
		"XIJIAN_ASR_KEY":   strings.TrimSpace(sec.ASRKey),
		"XIJIAN_EMBED_KEY": strings.TrimSpace(sec.EmbedKey),
		"XIJIAN_VLM_KEY":   strings.TrimSpace(sec.VLMKey),
		"XIJIAN_LLM_KEY":   strings.TrimSpace(sec.LLMKey),
	} {
		if val != "" {
			if os.Getenv(envKey) == "" {
				_ = os.Setenv(envKey, val)
			}
			count++
		}
	}
	return count
}

func parseRetentionDays(raw string) int {
	days := 7
	if v, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
		days = v
	}
	if days < 1 {
		days = 1
	}
	if days > 90 {
		days = 90
	}
	return days
}

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataDir := flag.String("data-dir", "./data", "SQLite & temp media directory")
	quotaCfgPath := flag.String("quota-config", "", "YAML quota policy config file")
	flag.Parse()

	if envAddr := os.Getenv("XIJIAN_ADDR"); envAddr != "" {
		*addr = envAddr
	} else if lp := strings.TrimSpace(os.Getenv("LISTENPORT")); lp != "" {
		*addr = ":" + lp
	}
	if envData := os.Getenv("XIJIAN_DATA_DIR"); envData != "" {
		*dataDir = envData
	}
	if *quotaCfgPath == "" {
		*quotaCfgPath = strings.TrimSpace(os.Getenv("XIJIAN_QUOTA_CONFIG"))
	}
	if *quotaCfgPath != "" {
		if _, err := os.Stat(*quotaCfgPath); err != nil {
			log.Printf("quota config %s not found; using built-in default quota policy", *quotaCfgPath)
			*quotaCfgPath = ""
		}
	}
	if secPath := strings.TrimSpace(os.Getenv("XIJIAN_AI_SECRETS_FILE")); secPath != "" {
		loaded := loadOptionalAISecrets(secPath)
		log.Printf("loaded %d AI provider key(s) from secrets file", loaded)
	}

	tempDir := strings.TrimSpace(os.Getenv("XIJIAN_TEMP_DIR"))
	if tempDir == "" {
		tempDir = filepath.Join(*dataDir, "media", "tmp")
	}
	retentionDays := parseRetentionDays(os.Getenv("XIJIAN_DRAFT_RETENTION_DAYS"))
	retention := time.Duration(retentionDays) * 24 * time.Hour

	ds, err := store.OpenDualStore(*dataDir)
	if err != nil {
		log.Fatalf("open dual sqlite store: %v", err)
	}
	defer ds.Close()

	qCfg, err := ai.LoadQuotaConfig(*quotaCfgPath)
	if err != nil {
		log.Fatalf("load quota config: %v", err)
	}

	ledgerMode := strings.ToLower(strings.TrimSpace(os.Getenv("XIJIAN_LEDGER_MODE")))
	prodURL := strings.TrimSpace(os.Getenv("CLEARLEDGER_PROD_URL"))
	var adapter ledger.LedgerAdapter
	if ledgerMode == "mock" {
		log.Printf("using Contract MockAdapter (forced by XIJIAN_LEDGER_MODE=mock)")
		adapter = ledger.NewMockAdapter()
	} else if ledgerMode == "remote" || prodURL != "" {
		log.Printf("using MagicPlatformAdapter -> prod=%s", prodURL)
		adapter = ledger.NewMagicPlatformAdapter(prodURL, strings.TrimSpace(os.Getenv("CLEARLEDGER_DEMO_URL")))
	} else {
		log.Printf("using Contract MockAdapter (dual isolated prod/demo)")
		adapter = ledger.NewMockAdapter()
	}

	media := service.NewMediaBridge(tempDir)
	if removed, err := media.CleanupOrphans(time.Now(), retention); err == nil && removed > 0 {
		log.Printf("cleaned %d expired orphan media files", removed)
	}
	_, _ = ds.ArchiveExpiredDrafts("prod", time.Now(), retention)
	_, _ = ds.ArchiveExpiredDrafts("demo", time.Now(), retention)

	basePath := strings.TrimSpace(os.Getenv("XIJIAN_BASE_PATH"))
	if basePath == "" {
		basePath = "/xijian"
	}

	srv := &api.Server{
		Sessions:     auth.NewSessionManager(),
		Store:        ds,
		Ledger:       adapter,
		CommitSvc:    &service.CommitService{Store: ds, Ledger: adapter},
		Media:        media,
		Quota:        ai.NewQuotaGuard(qCfg),
		Embedder:     ai.MockVisualEmbedder{},
		VLM:          ai.MockVLMComparator{},
		CookieSecure: strings.EqualFold(strings.TrimSpace(os.Getenv("XIJIAN_COOKIE_SECURE")), "true"),
		SSO: api.SSOConfig{
			OAuthIssuer:     strings.TrimSpace(os.Getenv("OAUTH_ISSUER")),
			OAuthClientID:   strings.TrimSpace(os.Getenv("OAUTH_CLIENT_ID")),
			TargetNamespace: strings.TrimSpace(os.Getenv("TARGET_NAMESPACE")),
			CASEndpoint:     strings.TrimSpace(os.Getenv("CAS_SERVICE_ENDPOINT")),
			BasePath:        basePath,
		},
	}

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("xijian-ai v0.1.0 listening on http://%s (basePath=%s, retention=%dd)", *addr, basePath, retentionDays)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	log.Printf("xijian-ai stopped cleanly")
}
