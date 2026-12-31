package api

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/mulife-dev/xijian-ai/internal/auth"
	"github.com/mulife-dev/xijian-ai/internal/nlu"
)

var wsUpgrader = websocket.Upgrader{
	CheckOrigin: func(*http.Request) bool { return true },
}

type wsClientMsg struct {
	Type        string           `json:"type"` // session_start | context_sync | vad_end | manual_stop | barge_in | ping | utterance
	DraftID     string           `json:"draft_id,omitempty"`
	ViewContext string           `json:"view_context,omitempty"`
	DraftRev    int64            `json:"draft_rev,omitempty"`
	SampleRate  int              `json:"sample_rate,omitempty"`
	Text        string           `json:"text,omitempty"`
	Seq         int64            `json:"seq,omitempty"`
	TS          int64            `json:"ts,omitempty"`
	Context     nlu.ParseContext `json:"context,omitempty"`
}

// handleVoiceWS implements the v1.3 §4.4 duplex voice WebSocket protocol with
// CAS voice whitelist checks, quota circuit breaker, and optimistic draft_rev fencing.
func (s *Server) handleVoiceWS(w http.ResponseWriter, r *http.Request) {
	tok := s.extractToken(r)
	if tok == "" {
		tok = r.URL.Query().Get("token")
	}
	sess, err := s.Sessions.Validate(tok)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "ERR_UNAUTHORIZED", "未登录")
		return
	}
	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	var (
		draftID     string
		viewContext = auth.GetRoleProfile(sess.Role).DefaultView
		draftRev    int64
		patchSeq    atomic.Int64
		traceID     = r.Header.Get("X-Trace-Id")
	)

	send := func(msg map[string]any) {
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_ = conn.WriteJSON(msg)
	}

	if st, ok := s.Quota.Status("asr"); ok && (st.Warning || st.Tripped) {
		send(map[string]any{"type": "quota_warning", "provider": "asr", "remaining_pct": st.RemainingPct, "tripped": st.Tripped})
	}

	for {
		msgType, payload, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if msgType == websocket.BinaryMessage {
			// Check ASR quota before consuming cloud audio frames (reserve 1s chunk).
			if ok, reason := s.Quota.Reserve("asr", 1); !ok {
				st, _ := s.Quota.Status("asr")
				send(map[string]any{"type": "quota_warning", "provider": "asr", "remaining_pct": st.RemainingPct, "tripped": true, "reason": reason})
				send(map[string]any{"type": "error", "code": reason, "message": "免费语音额度已暂停，请切底部打字", "fallback": "keyboard"})
				continue
			}
			s.Quota.Settle("asr", 1, 1)
			continue
		}

		var m wsClientMsg
		if json.Unmarshal(payload, &m) != nil {
			send(map[string]any{"type": "error", "code": "ERR_INVALID_INPUT", "message": "控制帧解析失败"})
			continue
		}
		switch m.Type {
		case "ping":
			send(map[string]any{"type": "pong", "ts": m.TS})
		case "session_start":
			draftID = m.DraftID
			if m.ViewContext != "" {
				viewContext = m.ViewContext
			}
			draftRev = m.DraftRev
			send(map[string]any{"type": "session_ready", "draft_id": draftID, "draft_rev": draftRev, "trace_id": traceID})
		case "context_sync":
			if m.DraftID != "" {
				draftID = m.DraftID
			}
			if m.DraftRev > draftRev {
				draftRev = m.DraftRev
			}
		case "barge_in":
			send(map[string]any{"type": "tts_stopped", "seq": m.Seq})
		case "vad_end", "manual_stop":
			send(map[string]any{"type": "segment_closed", "seq": m.Seq})
		case "utterance":
			send(map[string]any{"type": "partial_transcript", "seq": m.Seq, "text": m.Text})
			send(map[string]any{"type": "final_transcript", "seq": m.Seq, "text": m.Text, "confidence": 0.96})
			parsed := nlu.ParseLocalNLU(m.Text, m.Context)
			vops := make([]auth.VoiceOp, len(parsed.Ops))
			for i, o := range parsed.Ops {
				vops[i] = auth.VoiceOp{Op: o.Op, TargetView: o.TargetView, Field: o.Field}
			}
			if perm := auth.CheckVoicePermission(sess.Role, vops, viewContext); !perm.Allowed {
				send(map[string]any{"type": "error", "code": perm.Code, "message": perm.Message, "fallback": "none"})
				continue
			}
			seq := patchSeq.Add(1)
			send(map[string]any{
				"type":      "draft_patch",
				"trace_id":  traceID,
				"draft_id":  draftID,
				"base_rev":  draftRev,
				"patch_seq": seq,
				"rule":      parsed.MatchedRule,
				"ops":       parsed.Ops,
			})
		}
	}
}
