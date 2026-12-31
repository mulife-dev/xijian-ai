package nlu

import (
	"regexp"
	"strconv"
	"strings"
)

// ParseContext carries current screen/draft context for color inheritance & disambiguation.
type ParseContext struct {
	SpuID string `json:"spuId"`
	Color string `json:"color"`
}

// ClarifyOption is a structured choice presented when ambiguity is detected.
type ClarifyOption struct {
	Label       string `json:"label"`
	Mode        string `json:"mode,omitempty"`
	AmountCents int64  `json:"amountCents,omitempty"`
	Qty         int64  `json:"qty,omitempty"`
}

// DraftPatch mirrors v1.3 §4.5 unified deterministic mutation instruction.
type DraftPatch struct {
	Op             string          `json:"op"`
	SpuID          string          `json:"spu_id,omitempty"`
	SkuID          string          `json:"sku_id,omitempty"`
	Color          string          `json:"color,omitempty"`
	SizeSystem     string          `json:"size_system,omitempty"`
	SizeRaw        string          `json:"size_raw,omitempty"`
	Qty            *int64          `json:"qty,omitempty"`
	Delta          *int64          `json:"delta,omitempty"`
	QtyDelta       int64           `json:"qty_delta,omitempty"`
	LineID         string          `json:"line_id,omitempty"`
	PriceCents     int64           `json:"price_cents,omitempty"`
	DiscountCents  int64           `json:"discount_cents,omitempty"`
	PartyID        string          `json:"party_id,omitempty"`
	QueryTail      string          `json:"query_tail,omitempty"`
	RefType        string          `json:"ref_type,omitempty"`
	RefOrderID     string          `json:"ref_order_id,omitempty"`
	Direction      string          `json:"direction,omitempty"`
	Channel        string          `json:"channel,omitempty"`
	AmountCents    int64           `json:"amount_cents,omitempty"`
	AfterSalesType string          `json:"after_sales_type,omitempty"`
	Field          string          `json:"field,omitempty"`
	Prompt         string          `json:"prompt,omitempty"`
	Options        []ClarifyOption `json:"options,omitempty"`
	TargetView     string          `json:"target_view,omitempty"`
	PreserveDraft  bool            `json:"preserve_draft,omitempty"`
	Steps          int             `json:"steps,omitempty"`
}

// ParseResult contains the matched rule name and isomorphic DraftPatch ops.
type ParseResult struct {
	MatchedRule string       `json:"matchedRule"`
	UsedCloud   bool         `json:"usedCloud"`
	Ops         []DraftPatch `json:"ops"`
}

var (
	cnDigits = map[rune]int64{'零': 0, '一': 1, '二': 2, '两': 2, '俩': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9, '十': 10}

	reTen       = regexp.MustCompile(`^([一二三四五六七八九])?十([一二三四五六七八九])?$`)
	reEU        = regexp.MustCompile(`(?i)^EU\s*(\d{2})$`)
	reHeightRaw = regexp.MustCompile(`(?i)^1\s*米\s*(\d{2})\s*斜杠\s*(\d{2,3}[A-D]?)$`)
	reHeightStd = regexp.MustCompile(`(?i)^(\d{3}/\d{2,3}[A-D]?)$`)
	reAlpha     = regexp.MustCompile(`(?i)^(XXS|XS|S|M|L|XL|XXL|2XL|XXXL|3XL)$`)
	reCnNum     = regexp.MustCompile(`^(3[4-9]|4[0-9]|5[0-2])$`)

	rePartySales = regexp.MustCompile(`给(.+?)开单`)
	rePayment    = regexp.MustCompile(`(支付宝|微信|银行卡|现金).*?(付|收|转)了?\s*([¥￥]?\d+(?:\.\d{1,2})?)`)
	reAmbPrice   = regexp.MustCompile(`(\d+(?:\.\d{1,2})?)\s*(?:块|元)\s*([一二两俩三四五六七八九十\d]+)\s*件`)
	reCorrect    = regexp.MustCompile(`(?i)不是\s*(EU\s*\d{2}|XXS|XS|S|M|L|XL|XXL|XXXL|\d{2})\s*[，,]*\s*是\s*(EU\s*\d{2}|XXS|XS|S|M|L|XL|XXL|XXXL|\d{2})\s*(?:再)?加\s*([一二两俩三四五六七八九十\d]+)\s*件?`)
	reUnalloc    = regexp.MustCompile(`(?:进|收|来|加)\s*([一二两俩三四五六七八九十\d]+)\s*件\s*(黑|米白|奶白|藏青)(?:色|的)`)
	reHasSize    = regexp.MustCompile(`(?i)(XXS|XS|S|M|L|XL|XXL|XXXL|EU\s*\d{2}|\d{2}码)`)
	reClauseSep  = regexp.MustCompile(`[，,、；;]+`)
	reSizeQty    = regexp.MustCompile(`(?i)(EU\s*\d{2}|XXS|XS|S|M|L|XL|XXL|XXXL|均码|\d{2})\s*(改为|改成|换成|一共|总共|设为|再加|多加|补|加|来)?\s*([一二两俩三四五六七八九十\d]+)\s*件?`)
	reSetVerb    = regexp.MustCompile(`^(改为|改成|换成|一共|总共|设为)$`)
	reUndo       = regexp.MustCompile(`^(不对[，,\s]*)?(撤回|撤销)(刚才|上一?步)?`)
	rePreview    = regexp.MustCompile(`^(好了|核对一下|核对提交|核对入库|预览)`)
	reConfirm    = regexp.MustCompile(`^(确认入库|确认开单|确认提交|确认收款)`)
)

func i64p(v int64) *int64 { return &v }

func parseQtyToken(tok string) (int64, bool) {
	if tok == "" {
		return 0, false
	}
	if n, err := strconv.ParseInt(tok, 10, 64); err == nil {
		return n, true
	}
	rs := []rune(tok)
	if len(rs) == 1 {
		if v, ok := cnDigits[rs[0]]; ok {
			return v, true
		}
	}
	if m := reTen.FindStringSubmatch(tok); m != nil {
		tens := int64(1)
		if m[1] != "" {
			tens = cnDigits[[]rune(m[1])[0]]
		}
		ones := int64(0)
		if m[2] != "" {
			ones = cnDigits[[]rune(m[2])[0]]
		}
		return tens*10 + ones, true
	}
	return 0, false
}

// NormalizeSize maps natural size expressions into ClearLedger's 6 sizeSystem enums.
func NormalizeSize(raw string) (sizeSystem, sizeRaw string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "custom", ""
	}
	if s == "均码" {
		return "free", "均码"
	}
	if m := reEU.FindStringSubmatch(s); m != nil {
		return "eu", "EU " + m[1]
	}
	if m := reHeightRaw.FindStringSubmatch(s); m != nil {
		return "height_bust", "1" + m[1] + "/" + strings.ToUpper(m[2])
	}
	if m := reHeightStd.FindStringSubmatch(s); m != nil {
		return "height_bust", strings.ToUpper(m[1])
	}
	if reAlpha.MatchString(s) {
		up := strings.ToUpper(s)
		up = strings.ReplaceAll(up, "2XL", "XXL")
		up = strings.ReplaceAll(up, "3XL", "XXXL")
		return "alpha", up
	}
	if reCnNum.MatchString(s) {
		return "cn_num", s
	}
	return "custom", s
}

func detectColor(t string) string {
	switch {
	case strings.Contains(t, "米白"), strings.Contains(t, "奶白"):
		return "米白"
	case strings.Contains(t, "藏青"):
		return "藏青"
	case strings.Contains(t, "黑"):
		return "黑色"
	case strings.Contains(t, "雾霾蓝"), strings.Contains(t, "蓝"):
		return "雾霾蓝"
	case strings.Contains(t, "焦糖"):
		return "焦糖"
	default:
		return ""
	}
}

// ParseLocalNLU runs the zero-cost deterministic rule engine first.
func ParseLocalNLU(utterance string, ctx ParseContext) ParseResult {
	t := strings.TrimSpace(utterance)
	curColor := ctx.Color
	if curColor == "" {
		curColor = "黑色"
	}
	spuID := ctx.SpuID
	if spuID == "" {
		spuID = "SPU-01"
	}

	if strings.Contains(t, "回到刚才") || strings.Contains(t, "返回刚才") || strings.Contains(t, "上一单") {
		return ParseResult{MatchedRule: "nav_pop", Ops: []DraftPatch{{Op: "POP_VIEW", PreserveDraft: true}}}
	}
	if strings.Contains(t, "查库存") || strings.Contains(t, "看库存") || strings.Contains(t, "找款") || strings.Contains(t, "看图找") {
		return ParseResult{MatchedRule: "nav_lookup", Ops: []DraftPatch{{Op: "PUSH_VIEW", TargetView: "lookup", PreserveDraft: true}}}
	}
	if strings.Contains(t, "去采购") || strings.Contains(t, "看采购") || strings.Contains(t, "补进价") {
		return ParseResult{MatchedRule: "nav_buyer", Ops: []DraftPatch{{Op: "PUSH_VIEW", TargetView: "buyer_po", PreserveDraft: true}}}
	}
	if strings.Contains(t, "去发货") || strings.Contains(t, "退货验货") || strings.Contains(t, "看包裹") {
		return ParseResult{MatchedRule: "nav_wh", Ops: []DraftPatch{{Op: "PUSH_VIEW", TargetView: "warehouse_ops", PreserveDraft: true}}}
	}
	if strings.Contains(t, "去收付") || strings.Contains(t, "财务核销") || strings.Contains(t, "健康巡检") {
		return ParseResult{MatchedRule: "nav_fin", Ops: []DraftPatch{{Op: "PUSH_VIEW", TargetView: "finance", PreserveDraft: true}}}
	}
	if m := rePartySales.FindStringSubmatch(t); m != nil {
		return ParseResult{
			MatchedRule: "nav_sales_party",
			Ops: []DraftPatch{
				{Op: "PUSH_VIEW", TargetView: "sales", PreserveDraft: true},
				{Op: "SET_PARTY", QueryTail: m[1]},
			},
		}
	}
	if reUndo.MatchString(t) {
		return ParseResult{MatchedRule: "undo", Ops: []DraftPatch{{Op: "UNDO", Steps: 1}}}
	}
	if rePreview.MatchString(t) {
		return ParseResult{MatchedRule: "preview", Ops: []DraftPatch{{Op: "PREVIEW_SUBMIT"}}}
	}
	if reConfirm.MatchString(t) {
		return ParseResult{MatchedRule: "confirm_commit", Ops: []DraftPatch{{Op: "CONFIRM_COMMIT"}}}
	}

	if m := rePayment.FindStringSubmatch(t); m != nil {
		chMap := map[string]string{"支付宝": "alipay", "微信": "wechat", "银行卡": "bank", "现金": "cash"}
		cents, err := ParseYuanToCents(m[3])
		if err == nil {
			dir := "out_payment"
			if m[2] == "收" || strings.Contains(t, "付了") {
				dir = "in_receipt"
			}
			return ParseResult{
				MatchedRule: "payment_shortcut",
				Ops: []DraftPatch{{
					Op: "SET_PAYMENT", Direction: dir, Channel: chMap[m[1]],
					AmountCents: cents, RefOrderID: "SO-1002",
				}},
			}
		}
	}

	// Unit price vs total ambiguity MUST ask for clarification.
	if m := reAmbPrice.FindStringSubmatch(t); m != nil &&
		!strings.Contains(t, "每件") && !strings.Contains(t, "单价") &&
		!strings.Contains(t, "一共") && !strings.Contains(t, "总共") && !strings.Contains(t, "合计") {
		rawAmt, err := ParseYuanToCents(m[1])
		rawQty, ok := parseQtyToken(m[2])
		if err == nil && ok {
			return ParseResult{
				MatchedRule: "ambiguous_price_clarify",
				Ops: []DraftPatch{{
					Op:     "ASK_CLARIFY",
					Field:  "unit_price_vs_total",
					Prompt: "“" + m[1] + "元 " + m[2] + "件”，是单价还是合计？",
					Options: []ClarifyOption{
						{Label: "每件 " + FormatCents(rawAmt), Mode: "unit", AmountCents: rawAmt, Qty: rawQty},
						{Label: m[2] + " 件一共 " + FormatCents(rawAmt), Mode: "total", AmountCents: rawAmt, Qty: rawQty},
					},
				}},
			}
		}
	}

	// Correction: "不是 M 是 L 加 2 件"
	if m := reCorrect.FindStringSubmatch(t); m != nil {
		wSys, wRaw := NormalizeSize(m[1])
		rSys, rRaw := NormalizeSize(m[2])
		q, ok := parseQtyToken(m[3])
		if !ok {
			q = 1
		}
		return ParseResult{
			MatchedRule: "correction_replace_delta",
			Ops: []DraftPatch{
				{Op: "DELTA_SKU_QTY", SpuID: spuID, Color: curColor, SizeSystem: wSys, SizeRaw: wRaw, Delta: i64p(-q)},
				{Op: "DELTA_SKU_QTY", SpuID: spuID, Color: curColor, SizeSystem: rSys, SizeRaw: rRaw, Delta: i64p(q)},
			},
		}
	}

	// Color-only unallocated quantity: "进两件黑的"
	if m := reUnalloc.FindStringSubmatch(t); m != nil && !reHasSize.MatchString(t) {
		q, _ := parseQtyToken(m[1])
		c := detectColor(m[2])
		if c == "" {
			c = curColor
		}
		return ParseResult{
			MatchedRule: "unallocated_color_qty",
			Ops:         []DraftPatch{{Op: "SET_UNALLOCATED_QTY", SpuID: spuID, Color: c, QtyDelta: q}},
		}
	}

	// Size/qty extraction with color inheritance and EU 42 != 42 isolation.
	activeColor := detectColor(t)
	if activeColor == "" {
		activeColor = curColor
	}
	var ops []DraftPatch
	for _, clause := range reClauseSep.Split(t, -1) {
		clause = strings.TrimSpace(clause)
		if clause == "" {
			continue
		}
		if cc := detectColor(clause); cc != "" {
			activeColor = cc
		}
		for _, m := range reSizeQty.FindAllStringSubmatch(clause, -1) {
			sys, raw := NormalizeSize(m[1])
			q, ok := parseQtyToken(m[3])
			if !ok {
				continue
			}
			verb := m[2]
			if verb == "" {
				verb = "加"
			}
			if reSetVerb.MatchString(verb) {
				ops = append(ops, DraftPatch{Op: "SET_SKU_QTY", SpuID: spuID, Color: activeColor, SizeSystem: sys, SizeRaw: raw, Qty: i64p(q)})
			} else {
				ops = append(ops, DraftPatch{Op: "DELTA_SKU_QTY", SpuID: spuID, Color: activeColor, SizeSystem: sys, SizeRaw: raw, Delta: i64p(q)})
			}
		}
	}
	if len(ops) > 0 {
		rule := "size_delta"
		for _, o := range ops {
			if o.Op == "SET_SKU_QTY" {
				rule = "size_set_or_mixed"
				break
			}
		}
		return ParseResult{MatchedRule: rule, Ops: ops}
	}

	if strings.Contains(t, "一手") || strings.Contains(t, "齐色齐码") {
		return ParseResult{
			MatchedRule: "bundle_clarify",
			Ops: []DraftPatch{{
				Op:     "ASK_CLARIFY",
				Field:  "bundle_sizes",
				Prompt: "当前款未配置“一手”码段模板，请确认包含哪些尺码与每码件数？",
				Options: []ClarifyOption{
					{Label: "S / M / L / XL 各 1 件"},
					{Label: "S / M / L 各 2 件"},
				},
			}},
		}
	}

	return ParseResult{
		MatchedRule: "fallback_llm",
		Ops:         []DraftPatch{{Op: "ASK_CLARIFY", Field: "unknown", Prompt: "没听清这句话，请再说一遍或直接点格子改数。"}},
	}
}
