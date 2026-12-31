package ai

import (
	"context"
	"math"
	"sort"

	"github.com/mulife-dev/xijian-ai/internal/nlu"
)

// ASRProvider abstracts streaming/short-audio speech recognition.
type ASRProvider interface {
	Name() string
	SyncHotwords(ctx context.Context, words []string) error
}

// VisionEmbedProvider extracts embeddings for style image screening.
type VisionEmbedProvider interface {
	ProviderID() string
	ModelVersion() string
	Dim() int
	Embed(ctx context.Context, sha256 string, hint string) ([]float32, error)
}

// VLMProvider compares similar candidate styles on demand only.
type VLMProvider interface {
	Name() string
	CompareStyles(ctx context.Context, candidateIDs []string) (map[string]string, error)
}

// TextNLUProvider combines deterministic rules with optional cloud LLM fallback.
type TextNLUProvider interface {
	Parse(ctx context.Context, utterance string, pctx nlu.ParseContext) nlu.ParseResult
}

// RuleOnlyNLU is the zero-cost deterministic default implementation.
type RuleOnlyNLU struct{}

func (RuleOnlyNLU) Parse(_ context.Context, utterance string, pctx nlu.ParseContext) nlu.ParseResult {
	return nlu.ParseLocalNLU(utterance, pctx)
}

// MockVisualEmbedder provides deterministic normalized 4-dim vectors for M1 offline screening.
type MockVisualEmbedder struct{}

func (MockVisualEmbedder) ProviderID() string   { return "mock-embed" }
func (MockVisualEmbedder) ModelVersion() string { return "v1" }
func (MockVisualEmbedder) Dim() int             { return 4 }

func (MockVisualEmbedder) Embed(_ context.Context, _ string, hint string) ([]float32, error) {
	switch hint {
	case "SPU-01", "similar":
		return []float32{0.92, 0.35, 0.05, 0.05}, nil
	case "SPU-02":
		return []float32{0.89, 0.42, 0.08, 0.05}, nil
	case "SPU-03":
		return []float32{0.10, 0.90, 0.35, 0.10}, nil
	case "SPU-04":
		return []float32{0.05, 0.20, 0.95, 0.15}, nil
	default:
		return []float32{0.15, 0.15, 0.15, 0.95}, nil
	}
}

// MockVLMComparator returns precomputed visual differences for similar black dresses.
type MockVLMComparator struct{}

func (MockVLMComparator) Name() string { return "mock-vlm" }

func (MockVLMComparator) CompareStyles(_ context.Context, candidateIDs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range candidateIDs {
		switch id {
		case "SPU-01":
			out[id] = "领口金色单盘扣 · 无开衩"
		case "SPU-02":
			out[id] = "V领无扣 · 右侧高开衩"
		default:
			out[id] = "基础款式特征匹配"
		}
	}
	return out, nil
}

// VectorCandidate represents one indexed style image vector.
type VectorCandidate struct {
	SpuID  string
	Status string
	Vector []float32
}

// ScoredMatch is a ranked cosine similarity result.
type ScoredMatch struct {
	SpuID string  `json:"spuId"`
	Score float64 `json:"score"`
}

func cosineSim(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// ScreenTopK performs in-memory cosine similarity screening over active vectors only.
// Returns coldStart=true when no active vectors exist (triggers metadata/text fallback).
func ScreenTopK(query []float32, candidates []VectorCandidate, k int) (matches []ScoredMatch, coldStart bool) {
	activeCount := 0
	for _, c := range candidates {
		if c.Status != "active" {
			continue
		}
		activeCount++
		matches = append(matches, ScoredMatch{SpuID: c.SpuID, Score: cosineSim(query, c.Vector)})
	}
	if activeCount == 0 {
		return nil, true
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].Score > matches[j].Score })
	if k > 0 && len(matches) > k {
		matches = matches[:k]
	}
	return matches, false
}

// HotwordItem describes an entity candidate for ASR hotword sync.
type HotwordItem struct {
	Text   string
	Status string
	Freq30 int
}

// FilterHotwords retains only active SPUs / confirmed aliases / active parties,
// deduplicates, sorts by recent 30-day frequency, and truncates to maxWords.
func FilterHotwords(items []HotwordItem, maxWords int) []string {
	type entry struct {
		text string
		freq int
	}
	best := map[string]int{}
	for _, it := range items {
		if it.Text == "" {
			continue
		}
		if it.Status != "active" && it.Status != "confirmed" {
			continue
		}
		if cur, ok := best[it.Text]; !ok || it.Freq30 > cur {
			best[it.Text] = it.Freq30
		}
	}
	list := make([]entry, 0, len(best))
	for k, f := range best {
		list = append(list, entry{text: k, freq: f})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].freq != list[j].freq {
			return list[i].freq > list[j].freq
		}
		return list[i].text < list[j].text
	})
	if maxWords > 0 && len(list) > maxWords {
		list = list[:maxWords]
	}
	out := make([]string, len(list))
	for i, e := range list {
		out[i] = e.text
	}
	return out
}
