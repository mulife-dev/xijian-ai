package auth

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var (
	sensitiveCostKeys = map[string]bool{
		"movingAvgCostCents":    true,
		"unitPriceCents":        true,
		"unitCostSnapshotCents": true,
		"skuCostLedger":         true,
		"costPriceCents":        true,
		"costCents":             true,
		"purchaseAmountCents":   true,
	}
	sensitiveWholesaleKeys = map[string]bool{
		"wholesale_single":    true,
		"wholesale_pack":      true,
		"wholesalePriceCents": true,
	}
	phoneRe = regexp.MustCompile(`(1[3-9]\d)\d{4}(\d{4})`)
	jwtRe   = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`)
	keyRe   = regexp.MustCompile(`(sk-|XIJIAN_[A-Z_]+=)[A-Za-z0-9_-]+`)
	addrRe  = regexp.MustCompile(`([\p{Han}]{2,6}(?:省|市|区|县|路|街|号|栋|室)[\p{Han}A-Za-z0-9\-\s]{2,30})`)
)

// SanitizeString masks phones, JWTs, and API keys for safe responses and diagnostics.
func SanitizeString(s string) string {
	s = phoneRe.ReplaceAllString(s, "$1****$2")
	s = jwtRe.ReplaceAllString(s, "[JWT_REDACTED]")
	s = keyRe.ReplaceAllString(s, "[KEY_REDACTED]")
	return s
}

// SanitizeDTOForRole performs role-based field allowlist pruning (iron rule 4)
// by converting structs through JSON into generic maps/slices and removing
// unauthorized cost/wholesale keys plus redacting phones/JWTs/API keys.
func SanitizeDTOForRole(v any, role string) any {
	if v == nil {
		return nil
	}
	p := GetRoleProfile(role)
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return v
	}
	var walk func(any) any
	walk = func(node any) any {
		switch val := node.(type) {
		case string:
			return SanitizeString(val)
		case []any:
			out := make([]any, len(val))
			for i, item := range val {
				out[i] = walk(item)
			}
			return out
		case map[string]any:
			out := make(map[string]any, len(val))
			for k, item := range val {
				if !p.CanSeeCost && sensitiveCostKeys[k] {
					continue
				}
				if !p.CanSeeWholesale && sensitiveWholesaleKeys[k] {
					continue
				}
				if k == "priceTier" && !p.CanSeeWholesale {
					if tier, ok := item.(string); ok && (tier == "wholesale_single" || tier == "wholesale_pack") {
						out[k] = "restricted"
						continue
					}
				}
				out[k] = walk(item)
			}
			return out
		default:
			return node
		}
	}
	return walk(generic)
}

// MaskForExternalAI replaces PII (phones, addresses, known customer names) with
// session-scoped placeholders before calling any third-party cloud AI endpoint.
func MaskForExternalAI(text string, knownNames []string) (string, map[string]string) {
	mapping := map[string]string{}
	out := text

	// Never leak JWT or keys
	out = jwtRe.ReplaceAllString(out, "[JWT_REDACTED]")
	out = keyRe.ReplaceAllString(out, "[KEY_REDACTED]")

	idx := 1
	out = phoneRe.ReplaceAllStringFunc(out, func(match string) string {
		ph := fmt.Sprintf("[PHONE_%d]", idx)
		idx++
		mapping[ph] = match
		return ph
	})

	aIdx := 1
	out = addrRe.ReplaceAllStringFunc(out, func(match string) string {
		ph := fmt.Sprintf("[ADDR_%d]", aIdx)
		aIdx++
		mapping[ph] = match
		return ph
	})

	cIdx := 1
	for _, name := range knownNames {
		if name == "" || !strings.Contains(out, name) {
			continue
		}
		ph := fmt.Sprintf("[CUST_%d]", cIdx)
		cIdx++
		mapping[ph] = name
		out = strings.ReplaceAll(out, name, ph)
	}
	return out, mapping
}

// UnmaskFromExternalAI restores original PII placeholders locally after response.
func UnmaskFromExternalAI(text string, mapping map[string]string) string {
	out := text
	for ph, orig := range mapping {
		out = strings.ReplaceAll(out, ph, orig)
	}
	return out
}
