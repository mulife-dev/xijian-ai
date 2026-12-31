package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/mulife-dev/xijian-ai/internal/ai"
	"github.com/mulife-dev/xijian-ai/internal/api"
	"github.com/mulife-dev/xijian-ai/internal/auth"
	"github.com/mulife-dev/xijian-ai/internal/ledger"
	"github.com/mulife-dev/xijian-ai/internal/service"
	"github.com/mulife-dev/xijian-ai/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataDir := flag.String("data-dir", "./data", "SQLite & temp media directory")
	quotaCfgPath := flag.String("quota-config", "", "YAML quota policy config file")
	flag.Parse()

	if envAddr := os.Getenv("XIJIAN_ADDR"); envAddr != "" {
		*addr = envAddr
	}
	if envData := os.Getenv("XIJIAN_DATA_DIR"); envData != "" {
		*dataDir = envData
	}

	ds, err := store.OpenDualStore(*dataDir)
	if err != nil {
		log.Fatalf("open dual sqlite store: %v", err)
	}
	defer ds.Close()

	qCfg, err := ai.LoadQuotaConfig(*quotaCfgPath)
	if err != nil {
		log.Fatalf("load quota config: %v", err)
	}

	var adapter ledger.LedgerAdapter
	if prodURL := os.Getenv("CLEARLEDGER_PROD_URL"); prodURL != "" {
		log.Printf("using MagicPlatformAdapter -> prod=%s", prodURL)
		adapter = ledger.NewMagicPlatformAdapter(prodURL, os.Getenv("CLEARLEDGER_DEMO_URL"))
	} else {
		log.Printf("using Contract MockAdapter (dual isolated prod/demo)")
		adapter = ledger.NewMockAdapter()
	}

	media := service.NewMediaBridge(filepath.Join(*dataDir, "media", "tmp"))
	if removed, err := media.CleanupOrphans(time.Now(), 7*24*time.Hour); err == nil && removed > 0 {
		log.Printf("cleaned %d expired orphan media files", removed)
	}
	_, _ = ds.ArchiveExpiredDrafts("prod", time.Now(), 7*24*time.Hour)
	_, _ = ds.ArchiveExpiredDrafts("demo", time.Now(), 7*24*time.Hour)

	srv := &api.Server{
		Sessions:     auth.NewSessionManager(),
		Store:        ds,
		Ledger:       adapter,
		CommitSvc:    &service.CommitService{Store: ds, Ledger: adapter},
		Media:        media,
		Quota:        ai.NewQuotaGuard(qCfg),
		Embedder:     ai.MockVisualEmbedder{},
		VLM:          ai.MockVLMComparator{},
		CookieSecure: os.Getenv("XIJIAN_COOKIE_SECURE") == "true",
	}

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("xijian-ai v1.3 listening on http://%s", *addr)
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
