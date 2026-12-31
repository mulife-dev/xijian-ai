package auth

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRoleMatrixAndTerminalIngestorBlocked(t *testing.T) {
	if len(RoleProfiles) != 7 {
		t.Fatalf("expected 7 account CAS roles, got %d", len(RoleProfiles))
	}
	if _, exists := RoleProfiles["terminal-ingestor"]; exists {
		t.Fatalf("terminal-ingestor must never be allowed in BFF roles")
	}
	if CanPerformAction("terminal-ingestor", "inbound.allocate") {
		t.Fatalf("terminal-ingestor must have zero action rights")
	}
	if !CanPerformAction("retail-sales", "sales.confirm") || CanPerformAction("retail-sales", "shipment.dispatch") || CanPerformAction("retail-sales", "inbound.allocate") {
		t.Fatalf("retail-sales action boundary mismatch")
	}
	if !CanPerformAction("warehouse-keeper", "inbound.allocate") || !CanPerformAction("warehouse-keeper", "shipment.dispatch") || CanPerformAction("warehouse-keeper", "sales.confirm") {
		t.Fatalf("warehouse-keeper action boundary mismatch")
	}
	if !CanPerformAction("finance-auditor", "payment.reverse") || !CanPerformAction("finance-auditor", "after_sales.close") || CanPerformAction("finance-auditor", "inbound.allocate") {
		t.Fatalf("finance-auditor action boundary mismatch")
	}
	if CanPerformAction("readonly-auditor", "sales.confirm") || CanPerformAction("observation-ops", "inbound.allocate") {
		t.Fatalf("readonly/ops roles must not have write rights")
	}
}

func TestVoicePermissions(t *testing.T) {
	if res := CheckVoicePermission("retail-sales", []VoiceOp{{Op: "SET_PAYMENT"}}, "sales"); res.Allowed {
		t.Fatalf("retail-sales must not run payment ops")
	}
	if res := CheckVoicePermission("retail-sales", []VoiceOp{{Op: "DELTA_SKU_QTY"}}, "inbound"); res.Allowed {
		t.Fatalf("retail-sales must not edit inbound qty")
	}
	if res := CheckVoicePermission("warehouse-keeper", []VoiceOp{{Op: "DELTA_SKU_QTY"}}, "inbound"); !res.Allowed {
		t.Fatalf("warehouse-keeper should edit inbound qty")
	}
	if res := CheckVoicePermission("observation-ops", []VoiceOp{{Op: "PUSH_VIEW", TargetView: "lookup"}}, "ops"); res.Allowed {
		t.Fatalf("observation-ops must not access lookup")
	}
	if res := CheckVoicePermission("readonly-auditor", []VoiceOp{{Op: "PUSH_VIEW", TargetView: "lookup"}}, "audit_ledger"); !res.Allowed {
		t.Fatalf("readonly-auditor should access lookup")
	}
}

func TestT15_SanitizeDTOForRole(t *testing.T) {
	dto := map[string]any{
		"name":                  "王姐 13812345678",
		"movingAvgCostCents":    11800,
		"unitPriceCents":        11800,
		"unitCostSnapshotCents": 11800,
		"costPriceCents":        11800,
		"wholesalePriceCents":   16800,
		"wholesale_single":      16800,
		"wholesale_pack":        15800,
		"retailPriceCents":      29900,
		"priceTier":             "wholesale_single",
		"note":                  "jwt=eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc_def key=sk-secret999",
	}
	for _, role := range []string{"retail-sales", "warehouse-keeper", "readonly-auditor", "observation-ops"} {
		clean := SanitizeDTOForRole(dto, role).(map[string]any)
		for _, forbidden := range []string{"movingAvgCostCents", "unitPriceCents", "unitCostSnapshotCents", "costPriceCents", "wholesalePriceCents", "wholesale_single", "wholesale_pack"} {
			if _, ok := clean[forbidden]; ok {
				t.Fatalf("role %s leaked %s", role, forbidden)
			}
		}
		if clean["retailPriceCents"].(float64) != 29900 {
			t.Fatalf("retailPriceCents should remain visible")
		}
		if clean["priceTier"] != "restricted" {
			t.Fatalf("expected priceTier restricted for %s", role)
		}
		b, _ := json.Marshal(clean)
		if strings.Contains(string(b), "13812345678") || strings.Contains(string(b), "eyJ") || strings.Contains(string(b), "sk-secret999") {
			t.Fatalf("PII/secret leaked for %s: %s", role, string(b))
		}
	}
	ownerClean := SanitizeDTOForRole(dto, "store-owner").(map[string]any)
	if ownerClean["costPriceCents"].(float64) != 11800 {
		t.Fatalf("store-owner must keep costPriceCents")
	}
}

func TestMaskAndUnmaskForExternalAI(t *testing.T) {
	src := "给王丽华发到北京市朝阳区建国路88号，电话13912345678"
	masked, table := MaskForExternalAI(src, []string{"王丽华"})
	if strings.Contains(masked, "王丽华") || strings.Contains(masked, "13912345678") || strings.Contains(masked, "建国路88号") {
		t.Fatalf("mask failed: %s", masked)
	}
	restored := UnmaskFromExternalAI(masked, table)
	if restored != src {
		t.Fatalf("roundtrip mismatch:\n got: %s\nwant: %s", restored, src)
	}
}

func TestSessionLockoutAndRevocation(t *testing.T) {
	m := NewSessionManager()
	now := time.Now()
	m.nowFunc = func() time.Time { return now }

	for i := 0; i < 4; i++ {
		if _, err := m.Login("sales", "wrong"); err != ErrInvalidCreds {
			t.Fatalf("attempt %d expected ErrInvalidCreds, got %v", i+1, err)
		}
	}
	if _, err := m.Login("sales", "wrong"); err != ErrAccountLock {
		t.Fatalf("5th attempt expected ErrAccountLock, got %v", err)
	}
	if _, err := m.Login("sales", "123456"); err != ErrAccountLock {
		t.Fatalf("locked account must reject valid password")
	}
	now = now.Add(16 * time.Minute)
	sess, err := m.Login("sales", "123456")
	if err != nil {
		t.Fatalf("expected login after lock expiry, got %v", err)
	}
	if _, err := m.Validate(sess.Token); err != nil {
		t.Fatalf("expected valid session, got %v", err)
	}
	if n := m.RevokeUser("sales"); n != 1 {
		t.Fatalf("expected 1 revoked session, got %d", n)
	}
	if _, err := m.Validate(sess.Token); err != ErrUnauthorized {
		t.Fatalf("revoked session must fail validation")
	}
}
