import { useEffect, useRef } from 'react';
import { appBasePath } from '../api';
import { useAppStore } from '../store';

export interface VoiceProbeInfo {
  secureContext: boolean;
  hasGetUserMedia: boolean;
  hasAudioWorklet: boolean;
  hasMediaRecorder: boolean;
  userAgent: string;
}

export function probeVoiceCapabilities(): VoiceProbeInfo {
  if (typeof window === 'undefined') {
    return { secureContext: false, hasGetUserMedia: false, hasAudioWorklet: false, hasMediaRecorder: false, userAgent: '' };
  }
  return {
    secureContext: Boolean(window.isSecureContext),
    hasGetUserMedia: Boolean(navigator.mediaDevices?.getUserMedia),
    hasAudioWorklet: typeof AudioWorkletNode !== 'undefined',
    hasMediaRecorder: typeof MediaRecorder !== 'undefined',
    userAgent: navigator.userAgent,
  };
}

/**
 * Manages duplex voice WebSocket connection, visibilitychange safe pause
 * (protecting iOS Safari / WeChat WebView AudioContext suspension), and
 * optimistic draft_rev context sync.
 */
export function useVoiceSession(onPatch: (msg: any) => void) {
  const wsRef = useRef<WebSocket | null>(null);
  const token = useAppStore((s) => s.token);
  const draftId = useAppStore((s) => s.draft.draftId);
  const draftRev = useAppStore((s) => s.draft.draftRev);
  const activeView = useAppStore((s) => s.activeView);
  const setMicState = useAppStore((s) => s.setMicState);
  const addTrace = useAppStore((s) => s.addTrace);

  useEffect(() => {
    const onVis = () => {
      if (document.hidden && useAppStore.getState().micState === 'recording') {
        setMicState('paused');
        addTrace('VISIBILITY', '切后台已暂停收音');
      }
    };
    document.addEventListener('visibilitychange', onVis);
    return () => document.removeEventListener('visibilitychange', onVis);
  }, [setMicState, addTrace]);

  useEffect(() => {
    if (!token) return;
    const proto = window.location.protocol === 'https:' ? 'wss' : 'ws';
    const url = `${proto}://${window.location.host}${appBasePath()}/api/xijian/v1/voice/ws?token=${encodeURIComponent(token)}`;
    const ws = new WebSocket(url);
    wsRef.current = ws;

    ws.onopen = () => {
      ws.send(JSON.stringify({ type: 'session_start', draft_id: draftId, draft_rev: draftRev, view_context: activeView }));
    };
    ws.onmessage = (ev) => {
      try {
        const msg = JSON.parse(String(ev.data));
        if (msg.type === 'draft_patch' || msg.type === 'error' || msg.type === 'quota_warning') {
          onPatch(msg);
        }
      } catch {
        // ignore malformed frames
      }
    };
    return () => {
      ws.close();
      wsRef.current = null;
    };
  }, [token]);

  useEffect(() => {
    if (wsRef.current?.readyState === WebSocket.OPEN) {
      wsRef.current.send(JSON.stringify({ type: 'context_sync', draft_id: draftId, draft_rev: draftRev }));
    }
  }, [draftId, draftRev]);

  return {
    sendUtterance: (text: string, context: { spuId: string; color: string }) => {
      if (wsRef.current?.readyState === WebSocket.OPEN) {
        wsRef.current.send(JSON.stringify({ type: 'utterance', seq: Date.now(), text, context }));
        return true;
      }
      return false;
    },
  };
}
