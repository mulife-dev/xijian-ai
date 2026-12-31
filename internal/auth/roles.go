package auth

// RoleProfile mirrors ClearLedger's 7 account-scoped CAS templates.
// terminal-ingestor (endpoint, zero actions) is strictly excluded from posting.
type RoleProfile struct {
	Key             string            `json:"key"`
	Label           string            `json:"label"`
	ShortDesc       string            `json:"shortDesc"`
	Accent          string            `json:"accent"`
	Soft            string            `json:"soft"`
	DefaultView     string            `json:"defaultView"`
	Tabs            []string          `json:"tabs"`
	TabLabels       map[string]string `json:"tabLabels"`
	CanSeeCost      bool              `json:"canSeeCost"`
	CanSeeWholesale bool              `json:"canSeeWholesale"`
	CanWrite        bool              `json:"canWrite"`
	MicLabel        string            `json:"micLabel"`
	Actions         []string          `json:"actions"`
}

var ViewLabels = map[string]string{
	"inbound":       "入库",
	"lookup":        "找款",
	"sales":         "开单",
	"buyer_po":      "采购",
	"warehouse_ops": "发货",
	"finance":       "财务",
	"audit_ledger":  "台账",
	"ops":           "观察",
}

var RoleProfiles = map[string]RoleProfile{
	"store-owner": {
		Key: "store-owner", Label: "店主", ShortDesc: "全部功能",
		Accent: "#D94E2A", Soft: "#FEF0EC", DefaultView: "inbound",
		Tabs:      []string{"inbound", "lookup", "sales", "finance"},
		TabLabels: map[string]string{"inbound": "入库", "lookup": "找款", "sales": "开单", "finance": "财务"},
		CanSeeCost: true, CanSeeWholesale: true, CanWrite: true, MicLabel: "说话",
		Actions: []string{
			"inbound.allocate", "purchase.confirm", "purchase.patch_price", "sku.change_barcode", "style.manage",
			"sales.confirm", "sales.park", "shipment.dispatch",
			"after_sales.apply", "after_sales.inspect", "after_sales.close",
			"payment.confirm", "payment.reverse", "ledger.audit", "obs.read",
		},
	},
	"buyer": {
		Key: "buyer", Label: "买手", ShortDesc: "采购·补价",
		Accent: "#4338CA", Soft: "#EEF2FF", DefaultView: "buyer_po",
		Tabs:      []string{"buyer_po", "lookup"},
		TabLabels: map[string]string{"buyer_po": "采购补价", "lookup": "找款"},
		CanSeeCost: true, CanSeeWholesale: true, CanWrite: true, MicLabel: "说话",
		Actions: []string{"purchase.confirm", "purchase.patch_price", "sku.change_barcode", "style.manage"},
	},
	"retail-sales": {
		Key: "retail-sales", Label: "零售销售", ShortDesc: "开单占货",
		Accent: "#0F766E", Soft: "#ECFDF5", DefaultView: "sales",
		Tabs:      []string{"sales", "lookup"},
		TabLabels: map[string]string{"sales": "开单", "lookup": "找款"},
		CanSeeCost: false, CanSeeWholesale: false, CanWrite: true, MicLabel: "说开单",
		Actions: []string{"sales.confirm", "sales.park", "after_sales.apply"},
	},
	"warehouse-keeper": {
		Key: "warehouse-keeper", Label: "仓库", ShortDesc: "入库·发货",
		Accent: "#B45309", Soft: "#FFFBEB", DefaultView: "inbound",
		Tabs:      []string{"inbound", "warehouse_ops", "lookup"},
		TabLabels: map[string]string{"inbound": "入库", "warehouse_ops": "发货验货", "lookup": "找款"},
		CanSeeCost: false, CanSeeWholesale: false, CanWrite: true, MicLabel: "说入库",
		Actions: []string{"inbound.allocate", "shipment.dispatch", "after_sales.inspect", "ledger.audit"},
	},
	"finance-auditor": {
		Key: "finance-auditor", Label: "财务", ShortDesc: "收付·结单",
		Accent: "#7E22CE", Soft: "#FAF5FF", DefaultView: "finance",
		Tabs:      []string{"finance", "buyer_po"},
		TabLabels: map[string]string{"finance": "收付", "buyer_po": "补价结单"},
		CanSeeCost: true, CanSeeWholesale: true, CanWrite: true, MicLabel: "说记账",
		Actions: []string{"payment.confirm", "payment.reverse", "purchase.patch_price", "after_sales.close", "ledger.audit"},
	},
	"readonly-auditor": {
		Key: "readonly-auditor", Label: "只读审计", ShortDesc: "仅查看",
		Accent: "#475569", Soft: "#F1F5F9", DefaultView: "lookup",
		Tabs:      []string{"lookup", "audit_ledger"},
		TabLabels: map[string]string{"lookup": "找款", "audit_ledger": "台账"},
		CanSeeCost: false, CanSeeWholesale: false, CanWrite: false, MicLabel: "仅查账",
		Actions: []string{},
	},
	"observation-ops": {
		Key: "observation-ops", Label: "运行观察", ShortDesc: "日志待办",
		Accent: "#0E7490", Soft: "#ECFEFF", DefaultView: "ops",
		Tabs:      []string{"ops"},
		TabLabels: map[string]string{"ops": "观察"},
		CanSeeCost: false, CanSeeWholesale: false, CanWrite: false, MicLabel: "只读",
		Actions: []string{"obs.read"},
	},
}

// OrderedRoleKeys keeps UI display order deterministic.
var OrderedRoleKeys = []string{
	"store-owner", "buyer", "retail-sales", "warehouse-keeper",
	"finance-auditor", "readonly-auditor", "observation-ops",
}

// GetRoleProfile returns the matching profile, defaulting safely to readonly-auditor.
func GetRoleProfile(role string) RoleProfile {
	if p, ok := RoleProfiles[role]; ok {
		return p
	}
	return RoleProfiles["readonly-auditor"]
}

// CanPerformAction checks fine-grained CAS action entitlement.
func CanPerformAction(role, actionKey string) bool {
	if role == "terminal-ingestor" {
		return false
	}
	p, ok := RoleProfiles[role]
	if !ok {
		return false
	}
	for _, a := range p.Actions {
		if a == actionKey {
			return true
		}
	}
	return false
}

// CanAccessView reports whether a role may open the given workbench view.
func CanAccessView(role, view string) bool {
	p, ok := RoleProfiles[role]
	if !ok {
		return false
	}
	for _, t := range p.Tabs {
		if t == view {
			return true
		}
	}
	return false
}

// VoiceOp is a minimal structural view of an NLU operation for permission checks.
type VoiceOp struct {
	Op         string `json:"op"`
	TargetView string `json:"target_view,omitempty"`
	Field      string `json:"field,omitempty"`
}

// PermissionResult describes whether a voice/text command is permitted.
type PermissionResult struct {
	Allowed bool   `json:"allowed"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// CheckVoicePermission enforces CAS action whitelists against parsed NLU ops.
func CheckVoicePermission(role string, ops []VoiceOp, curView string) PermissionResult {
	p := GetRoleProfile(role)
	for _, o := range ops {
		if role == "observation-ops" {
			if o.Op == "POP_VIEW" {
				continue
			}
			return PermissionResult{Allowed: false, Code: "CAS_DENIED_OBS_ONLY", Message: "观察账号仅看日志和待办"}
		}
		if !p.CanWrite {
			if o.Op == "PUSH_VIEW" && CanAccessView(role, o.TargetView) {
				continue
			}
			if o.Op == "POP_VIEW" || (o.Op == "ASK_CLARIFY" && o.Field == "unknown") {
				continue
			}
			return PermissionResult{Allowed: false, Code: "CAS_DENIED_READONLY", Message: "只读账号不能修改数据"}
		}
		if o.Op == "PUSH_VIEW" && o.TargetView != "" && !CanAccessView(role, o.TargetView) {
			label := ViewLabels[o.TargetView]
			if label == "" {
				label = o.TargetView
			}
			return PermissionResult{Allowed: false, Code: "CAS_DENIED_VIEW", Message: p.Label + "无权进入「" + label + "」"}
		}
		switch o.Op {
		case "SET_PAYMENT":
			if !CanPerformAction(role, "payment.confirm") {
				return PermissionResult{Allowed: false, Code: "CAS_DENIED_ACTION", Message: p.Label + "不能收款核销，请找财务或店主"}
			}
		case "SET_PARTY":
			if !CanPerformAction(role, "sales.confirm") {
				return PermissionResult{Allowed: false, Code: "CAS_DENIED_ACTION", Message: p.Label + "不能开单，请找销售或店主"}
			}
		case "SET_AFTER_SALES":
			if !CanPerformAction(role, "after_sales.apply") {
				return PermissionResult{Allowed: false, Code: "CAS_DENIED_ACTION", Message: p.Label + "不能发起退换申请"}
			}
		case "SET_SKU_QTY", "DELTA_SKU_QTY", "SET_UNALLOCATED_QTY", "REMOVE_LINE", "PREVIEW_SUBMIT":
			if !CanPerformAction(role, "inbound.allocate") {
				return PermissionResult{Allowed: false, Code: "CAS_DENIED_ACTION", Message: p.Label + "不能改入库数量，请找仓库或店主"}
			}
		case "CONFIRM_COMMIT":
			req := "inbound.allocate"
			if curView == "sales" {
				req = "sales.confirm"
			} else if curView == "finance" {
				req = "payment.confirm"
			}
			if !CanPerformAction(role, req) {
				return PermissionResult{Allowed: false, Code: "CAS_DENIED_ACTION", Message: p.Label + "无此操作确认权限"}
			}
		}
	}
	return PermissionResult{Allowed: true, Code: "OK"}
}
