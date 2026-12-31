package ai

import (
	"sync"
	"testing"
)

func TestQuotaGuardConcurrentReserveAnd429Trip(t *testing.T) {
	qg := NewQuotaGuard(QuotaConfig{
		Providers: map[string]QuotaPolicy{
			"asr": {Unit: "seconds", Window: "daily", FreeLimit: 100, HardCapPct: 0.90},
		},
	})

	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, _ := qg.Reserve("asr", 10); ok {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if okCount != 9 {
		t.Fatalf("expected exactly 9 reservations (hard cap 90/100), got %d", okCount)
	}
	if ok, reason := qg.Reserve("asr", 1); ok || reason != "HARD_CAP_REACHED" {
		t.Fatalf("expected HARD_CAP_REACHED, got ok=%v reason=%s", ok, reason)
	}

	qg.SetRemainingPct("asr", 20)
	st, _ := qg.Status("asr")
	if !st.Warning || st.Tripped {
		t.Fatalf("expected warning at 20%% remaining, got %+v", st)
	}

	qg.TripOn429("asr")
	if ok, reason := qg.Reserve("asr", 1); ok || reason != "TRIPPED_429" {
		t.Fatalf("expected TRIPPED_429, got ok=%v reason=%s", ok, reason)
	}
}

func TestScreenTopKAndColdStartAndHotwordFilter(t *testing.T) {
	if _, cold := ScreenTopK([]float32{1, 0}, nil, 3); !cold {
		t.Fatalf("empty candidates must trigger coldStart")
	}
	matches, cold := ScreenTopK([]float32{0.92, 0.35}, []VectorCandidate{
		{SpuID: "SPU-02", Status: "active", Vector: []float32{0.89, 0.42}},
		{SpuID: "SPU-01", Status: "active", Vector: []float32{0.92, 0.35}},
		{SpuID: "SPU-ARCH", Status: "inactive", Vector: []float32{0.92, 0.35}},
	}, 2)
	if cold || len(matches) != 2 || matches[0].SpuID != "SPU-01" {
		t.Fatalf("unexpected ranking: %+v cold=%v", matches, cold)
	}

	hw := FilterHotwords([]HotwordItem{
		{Text: "盘扣黑裙", Status: "confirmed", Freq30: 50},
		{Text: "停用词", Status: "disabled", Freq30: 999},
		{Text: "临时别名", Status: "temp", Freq30: 888},
		{Text: "立领连衣裙", Status: "active", Freq30: 30},
		{Text: "焦糖风衣", Status: "active", Freq30: 10},
	}, 2)
	if len(hw) != 2 || hw[0] != "盘扣黑裙" || hw[1] != "立领连衣裙" {
		t.Fatalf("unexpected hotwords: %+v", hw)
	}
}
