package nlu

import (
	"encoding/json"
	"fmt"
)

const MaxUndoSteps = 10

// DraftSnapshot is a lightweight JSON-only snapshot for undo/redo (no image Blobs).
type DraftSnapshot struct {
	DraftRev    int64            `json:"draftRev"`
	Deltas      map[string]int64 `json:"deltas"`
	Unallocated map[string]int64 `json:"unallocated"`
}

// InboundDraft is the server-authoritative state of an active inbound draft.
type InboundDraft struct {
	DraftID      string           `json:"draftId"`
	DraftRev     int64            `json:"draftRev"`
	SpuID        string           `json:"spuId"`
	Color        string           `json:"color"`
	PORef        string           `json:"poRef"`
	Deltas       map[string]int64 `json:"deltas"`
	Unallocated  map[string]int64 `json:"unallocated"`
	FSM          string           `json:"fsm"`
	ConfirmToken string           `json:"confirmToken"`
	UndoStack    []DraftSnapshot  `json:"undoStack"`
	RedoStack    []DraftSnapshot  `json:"redoStack"`
}

// PatchEnvelope carries the optimistic version fence from client or voice/LLM worker.
type PatchEnvelope struct {
	DraftID  string       `json:"draftId"`
	BaseRev  int64        `json:"baseRev"`
	PatchSeq int64        `json:"patchSeq"`
	Ops      []DraftPatch `json:"ops"`
}

// PatchApplyResult reports whether the patch passed the version fence.
type PatchApplyResult struct {
	Applied bool         `json:"applied"`
	Reason  string       `json:"reason"` // OK | NOOP | STALE_DRAFT_ID | STALE_BASE_REV
	Draft   InboundDraft `json:"draft"`
}

func cloneMap(m map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneDraft(d InboundDraft) InboundDraft {
	raw, _ := json.Marshal(d)
	var cp InboundDraft
	_ = json.Unmarshal(raw, &cp)
	if cp.Deltas == nil {
		cp.Deltas = map[string]int64{}
	}
	if cp.Unallocated == nil {
		cp.Unallocated = map[string]int64{}
	}
	return cp
}

// NewInboundDraft creates a fresh empty draft anchored to the given style.
func NewInboundDraft(draftID, spuID, color, poRef string) InboundDraft {
	return InboundDraft{
		DraftID:     draftID,
		DraftRev:    1,
		SpuID:       spuID,
		Color:       color,
		PORef:       poRef,
		Deltas:      map[string]int64{},
		Unallocated: map[string]int64{},
		FSM:         "DRAFT_EDITING",
		UndoStack:   []DraftSnapshot{},
		RedoStack:   []DraftSnapshot{},
	}
}

// ApplyWithFence enforces draft_id + draft_rev optimistic fencing, voids confirm_token
// on any mutation (even reverting to an earlier value), and pushes onto a 10-step undo stack.
func ApplyWithFence(d InboundDraft, env PatchEnvelope) PatchApplyResult {
	if env.DraftID != d.DraftID {
		return PatchApplyResult{Applied: false, Reason: "STALE_DRAFT_ID", Draft: d}
	}
	if env.BaseRev < d.DraftRev {
		return PatchApplyResult{Applied: false, Reason: "STALE_BASE_REV", Draft: d}
	}
	next := cloneDraft(d)
	snap := DraftSnapshot{
		DraftRev:    next.DraftRev,
		Deltas:      cloneMap(next.Deltas),
		Unallocated: cloneMap(next.Unallocated),
	}
	mutated := false
	for _, op := range env.Ops {
		switch op.Op {
		case "SET_SKU_QTY":
			if op.Qty == nil {
				continue
			}
			k := fmt.Sprintf("%s|%s|%s", op.Color, op.SizeSystem, op.SizeRaw)
			v := *op.Qty
			if v < 0 {
				v = 0
			}
			next.Deltas[k] = v
			mutated = true
		case "DELTA_SKU_QTY":
			if op.Delta == nil {
				continue
			}
			k := fmt.Sprintf("%s|%s|%s", op.Color, op.SizeSystem, op.SizeRaw)
			v := next.Deltas[k] + *op.Delta
			if v < 0 {
				v = 0
			}
			next.Deltas[k] = v
			mutated = true
		case "SET_UNALLOCATED_QTY":
			c := op.Color
			if c == "" {
				c = next.Color
			}
			v := next.Unallocated[c] + op.QtyDelta
			if v < 0 {
				v = 0
			}
			if v == 0 {
				delete(next.Unallocated, c)
			} else {
				next.Unallocated[c] = v
			}
			mutated = true
		case "REMOVE_LINE":
			if op.LineID != "" {
				delete(next.Deltas, op.LineID)
				mutated = true
			}
		case "SET_STYLE":
			if op.SpuID != "" {
				next.SpuID = op.SpuID
				mutated = true
			}
		}
	}
	if !mutated {
		return PatchApplyResult{Applied: false, Reason: "NOOP", Draft: d}
	}
	next.UndoStack = append(next.UndoStack, snap)
	if len(next.UndoStack) > MaxUndoSteps {
		next.UndoStack = next.UndoStack[len(next.UndoStack)-MaxUndoSteps:]
	}
	next.RedoStack = []DraftSnapshot{}
	next.DraftRev++
	next.ConfirmToken = ""
	if next.FSM == "AWAITING_CONFIRM" || next.FSM == "PREVIEW_VALIDATING" {
		next.FSM = "DRAFT_EDITING"
	}
	return PatchApplyResult{Applied: true, Reason: "OK", Draft: next}
}

// Undo reverts one edit step and invalidates any existing confirm_token.
func Undo(d InboundDraft) (InboundDraft, bool) {
	if len(d.UndoStack) == 0 {
		return d, false
	}
	next := cloneDraft(d)
	prev := next.UndoStack[len(next.UndoStack)-1]
	next.UndoStack = next.UndoStack[:len(next.UndoStack)-1]
	next.RedoStack = append(next.RedoStack, DraftSnapshot{
		DraftRev: next.DraftRev, Deltas: cloneMap(next.Deltas), Unallocated: cloneMap(next.Unallocated),
	})
	if len(next.RedoStack) > MaxUndoSteps {
		next.RedoStack = next.RedoStack[len(next.RedoStack)-MaxUndoSteps:]
	}
	next.Deltas = cloneMap(prev.Deltas)
	next.Unallocated = cloneMap(prev.Unallocated)
	next.DraftRev++
	next.ConfirmToken = ""
	if next.FSM == "AWAITING_CONFIRM" || next.FSM == "PREVIEW_VALIDATING" {
		next.FSM = "DRAFT_EDITING"
	}
	return next, true
}

// Redo reapplies one undone edit step and invalidates any existing confirm_token.
func Redo(d InboundDraft) (InboundDraft, bool) {
	if len(d.RedoStack) == 0 {
		return d, false
	}
	next := cloneDraft(d)
	nxt := next.RedoStack[len(next.RedoStack)-1]
	next.RedoStack = next.RedoStack[:len(next.RedoStack)-1]
	next.UndoStack = append(next.UndoStack, DraftSnapshot{
		DraftRev: next.DraftRev, Deltas: cloneMap(next.Deltas), Unallocated: cloneMap(next.Unallocated),
	})
	if len(next.UndoStack) > MaxUndoSteps {
		next.UndoStack = next.UndoStack[len(next.UndoStack)-MaxUndoSteps:]
	}
	next.Deltas = cloneMap(nxt.Deltas)
	next.Unallocated = cloneMap(nxt.Unallocated)
	next.DraftRev++
	next.ConfirmToken = ""
	if next.FSM == "AWAITING_CONFIRM" || next.FSM == "PREVIEW_VALIDATING" {
		next.FSM = "DRAFT_EDITING"
	}
	return next, true
}
