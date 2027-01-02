import { create } from 'zustand';
import type { StoreOption } from './api';
import { getRoleProfile, type InboundDraft, type RoleKey, type ViewKey } from './core';

export interface TraceItem {
  time: string;
  tag: string;
  detail: string;
}

export interface ModalState {
  type:
    | 'inbound-confirm'
    | 'mic'
    | 'text'
    | 'camera'
    | 'zoom'
    | 'clarify'
    | 'party'
    | 'receipt'
    | 'more'
    | 'diag'
    | 'm0'
    | 'account';
  title: string;
  center?: boolean;
  seq: number;
}

export interface AppState {
  token: string;
  username: string;
  role: RoleKey;
  bookMode: 'prod' | 'demo';
  storeId: string;
  warehouseId: string;
  stores: StoreOption[];
  ssoEnabled: boolean;
  ledgerMode: 'mock' | 'remote';
  authStatus: 'loading' | 'ready' | 'unauthorized' | 'forbidden';
  authMessage: string;
  online: boolean;
  allowNegativeStock: boolean;
  micState: 'idle' | 'recording' | 'paused' | 'tripped';
  activeView: ViewKey;
  viewStack: ViewKey[];
  draft: InboundDraft;
  toast: { msg: string; tone: '' | 'ok' | 'warn' | 'err' } | null;
  subtitle: string;
  traces: TraceItem[];
  modal: ModalState | null;
  reqSeq: number;

  setSession: (token: string, username: string, role: RoleKey) => void;
  setRuntimeMode: (ssoEnabled: boolean, ledgerMode: 'mock' | 'remote') => void;
  setAuthStatus: (status: AppState['authStatus'], message?: string) => void;
  setStores: (stores: StoreOption[]) => void;
  setBookMode: (mode: 'prod' | 'demo') => void;
  toggleStore: () => void;
  setOnline: (online: boolean) => void;
  setAllowNeg: (v: boolean) => void;
  setMicState: (m: AppState['micState']) => void;
  setActiveView: (v: ViewKey) => void;
  pushView: (v: ViewKey) => boolean;
  popView: () => void;
  setDraft: (d: InboundDraft) => void;
  voidToken: (reason: string) => void;
  showToast: (msg: string, tone?: '' | 'ok' | 'warn' | 'err') => void;
  clearToast: () => void;
  setSubtitle: (text: string) => void;
  addTrace: (tag: string, detail: string) => void;
  openModal: (type: ModalState['type'], title: string, center?: boolean) => void;
  closeModal: () => void;
}

const emptyDraft: InboundDraft = {
  draftId: 'DRF-IN-S1-W1',
  draftRev: 1,
  spuId: 'SPU-01',
  color: '黑色',
  poRef: 'PO-1001',
  deltas: { '黑色|alpha|M': 2, '黑色|alpha|XL': 1 },
  unallocated: {},
  fsm: 'DRAFT_EDITING',
  confirmToken: '',
  undoStack: [],
  redoStack: [],
};

function nowTime() {
  const d = new Date();
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}:${String(d.getSeconds()).padStart(2, '0')}`;
}

export const useAppStore = create<AppState>((set, get) => ({
  token: '',
  username: '',
  role: 'store-owner',
  bookMode: 'prod',
  storeId: 'S1',
  warehouseId: 'W1',
  stores: [],
  ssoEnabled: false,
  ledgerMode: 'mock',
  authStatus: 'loading',
  authMessage: '',
  online: true,
  allowNegativeStock: false,
  micState: 'idle',
  activeView: 'inbound',
  viewStack: [],
  draft: emptyDraft,
  toast: null,
  subtitle: '',
  traces: [],
  modal: null,
  reqSeq: 0,

  setSession: (token, username, role) => {
    const p = getRoleProfile(role);
    set({
      token,
      username,
      role,
      authStatus: 'ready',
      authMessage: '',
      activeView: p.defaultView,
      viewStack: [],
      micState: 'idle',
      modal: null,
    });
    get().addTrace('ROLE', `${role} -> ${p.defaultView}`);
  },

  setRuntimeMode: (ssoEnabled, ledgerMode) => set({ ssoEnabled, ledgerMode }),

  setAuthStatus: (authStatus, authMessage = '') => set({ authStatus, authMessage }),

  setStores: (stores) => {
    const cur = get();
    if (!stores.length) {
      set({ stores });
      return;
    }
    const matched = stores.find((x) => x.storeId === cur.storeId && x.warehouseId === cur.warehouseId);
    const chosen = matched ?? stores[0];
    set({
      stores,
      storeId: chosen.storeId,
      warehouseId: chosen.warehouseId,
      allowNegativeStock: chosen.allowNegativeStock,
    });
  },

  setBookMode: (bookMode) => {
    set((s) => ({
      bookMode,
      draft: { ...s.draft, confirmToken: '', fsm: 'DRAFT_EDITING' },
    }));
    get().addTrace('BOOK', bookMode);
  },

  toggleStore: () => {
    set((s) => {
      if (s.stores.length > 0) {
        const idx = s.stores.findIndex((x) => x.storeId === s.storeId && x.warehouseId === s.warehouseId);
        const next = s.stores[(idx + 1) % s.stores.length];
        return {
          storeId: next.storeId,
          warehouseId: next.warehouseId,
          allowNegativeStock: next.allowNegativeStock,
          draft: { ...s.draft, confirmToken: '', fsm: 'DRAFT_EDITING' },
        };
      }
      const isS1 = s.storeId === 'S1';
      return {
        storeId: isS1 ? 'S2' : 'S1',
        warehouseId: isS1 ? 'W2' : 'W1',
        draft: { ...s.draft, confirmToken: '', fsm: 'DRAFT_EDITING' },
      };
    });
    get().addTrace('STORE', `${get().storeId}/${get().warehouseId}`);
  },

  setOnline: (online) => set({ online }),
  setAllowNeg: (allowNegativeStock) => set({ allowNegativeStock }),
  setMicState: (micState) => set({ micState }),

  setActiveView: (v) => {
    if (!getRoleProfile(get().role).tabs.includes(v)) return;
    get().voidToken('切换页面');
    set({ activeView: v });
  },

  pushView: (v) => {
    const s = get();
    if (!getRoleProfile(s.role).tabs.includes(v)) {
      s.showToast(`${getRoleProfile(s.role).label}无权进入此页面`, 'err');
      return false;
    }
    if (v === s.activeView) return true;
    if (s.viewStack.length >= 3) {
      s.showToast('最多暂存 3 层页面', 'warn');
      return false;
    }
    if (s.draft.fsm === 'AWAITING_CONFIRM') s.voidToken('离开确认');
    set({ viewStack: [...s.viewStack, s.activeView], activeView: v });
    return true;
  },

  popView: () => {
    const s = get();
    if (!s.viewStack.length) return;
    const prev = s.viewStack[s.viewStack.length - 1];
    set({ viewStack: s.viewStack.slice(0, -1), activeView: prev });
  },

  setDraft: (draft) => set({ draft }),

  voidToken: (reason) => {
    const s = get();
    if (!s.draft.confirmToken && s.draft.fsm !== 'AWAITING_CONFIRM') return;
    set({ draft: { ...s.draft, confirmToken: '', fsm: 'DRAFT_EDITING' } });
    s.addTrace('TOKEN_VOID', reason);
  },

  showToast: (msg, tone = '') => set({ toast: { msg, tone } }),
  clearToast: () => set({ toast: null }),
  setSubtitle: (subtitle) => set({ subtitle }),

  addTrace: (tag, detail) => {
    const safe = detail
      .replace(/(1[3-9]\d)\d{4}(\d{4})/g, '$1****$2')
      .replace(/eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+/g, '[JWT_REDACTED]');
    set((s) => ({
      traces: [{ time: nowTime(), tag, detail: safe }, ...s.traces].slice(0, 20),
    }));
  },

  openModal: (type, title, center = false) =>
    set((s) => {
      const nextSeq = s.reqSeq + 1;
      return { reqSeq: nextSeq, modal: { type, title, center, seq: nextSeq } };
    }),

  closeModal: () =>
    set((s) => ({
      reqSeq: s.reqSeq + 1,
      modal: null,
    })),
}));
