import React, { useCallback, useEffect, useRef, useState } from 'react';
import { api, ApiError, makeIdemKey, type ApiContext } from './shared/api';
import {
  ROLE_ORDER,
  ROLE_PROFILES,
  ROLE_UTTERANCES,
  applyDraftPatchWithFence,
  canPerformAction,
  formatCents,
  getRoleProfile,
  redoInboundDraft,
  undoInboundDraft,
  type RoleKey,
} from './shared/core';
import { archiveOldLocalDrafts, requestPersistentStorage, saveLocalDraft } from './shared/db';
import { processCapturedFile } from './shared/hooks/usePhotoCapture';
import { probeVoiceCapabilities, useVoiceSession } from './shared/hooks/useVoiceSession';
import {
  clearBrowserToken,
  exchangeCallback,
  isEmbeddedMode,
  listenHostMessages,
  notifyHostReady,
  setMemorySubject,
  startAuthorize,
  verifyIdTokenNonce,
  type SSOClientConfig,
} from './shared/sso';
import { useAppStore } from './shared/store';
import { GarmentSvg } from './components/GarmentSvg';
import {
  AuditLedgerView,
  BuyerView,
  FinanceView,
  InboundView,
  LookupView,
  OpsView,
  SalesView,
  WarehouseOpsView,
  type RoleViewsProps,
} from './components/RoleViews';

export const App: React.FC = () => {
  const s = useAppStore();
  const profile = getRoleProfile(s.role);

  const [catalog, setCatalog] = useState<any[]>([]);
  const [matrixCells, setMatrixCells] = useState<any[]>([]);
  const [parties, setParties] = useState<any[]>([]);
  const [pos, setPos] = useState<any[]>([]);
  const [pendingPrices, setPendingPrices] = useState<any[]>([]);
  const [shipments, setShipments] = useState<any[]>([]);
  const [afterSales, setAfterSales] = useState<any[]>([]);
  const [vouchers, setVouchers] = useState<any[]>([]);
  const [history, setHistory] = useState<any[]>([]);
  const [auditResult, setAuditResult] = useState<any | null>(null);
  const [opsOverview, setOpsOverview] = useState<any | null>(null);
  const [quota, setQuota] = useState<Record<string, any>>({});
  const [lookupResult, setLookupResult] = useState<any | null>(null);
  const [selectedPartyId, setSelectedPartyId] = useState<string | null>(null);
  const [salesItems, setSalesItems] = useState<any[]>([]);
  const [ssoCfg, setSsoCfg] = useState<SSOClientConfig | null>(null);
  const embedded = isEmbeddedMode();
  const [lastReceipt, setLastReceipt] = useState<any | null>(null);
  const [clarifyData, setClarifyData] = useState<any | null>(null);
  const [guardPct, setGuardPct] = useState(0);
  const [guardReady, setGuardReady] = useState(false);
  const [textInput, setTextInput] = useState('');

  const sheetBodyRef = useRef<HTMLDivElement | null>(null);
  const toastTimer = useRef<number | undefined>(undefined);
  const longPressTimer = useRef<number | undefined>(undefined);
  const guardTimer = useRef<number | undefined>(undefined);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const prevScopeRef = useRef<string>('');
  const ssoCfgRef = useRef<SSOClientConfig | null>(null);

  const ctx = useCallback(
    (): ApiContext => ({
      token: useAppStore.getState().token,
      bookMode: useAppStore.getState().bookMode,
      storeId: useAppStore.getState().storeId,
      warehouseId: useAppStore.getState().warehouseId,
    }),
    [],
  );

  // Sync CSS theme vars to active role
  useEffect(() => {
    document.documentElement.style.setProperty('--role-accent', profile.accent);
    document.documentElement.style.setProperty('--role-soft', profile.soft);
  }, [profile]);

  // Auto-dismiss toast
  useEffect(() => {
    if (!s.toast) return;
    window.clearTimeout(toastTimer.current);
    toastTimer.current = window.setTimeout(() => useAppStore.getState().clearToast(), 2500);
  }, [s.toast]);

  // Reset modal scrollTop & bind Escape close
  useEffect(() => {
    if (s.modal && sheetBodyRef.current) sheetBodyRef.current.scrollTop = 0;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && useAppStore.getState().modal) {
        handleCloseModal();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [s.modal]);

  const refreshAll = useCallback(async () => {
    const c = ctx();
    if (!c.token) return;
    const role = useAppStore.getState().role;
    try {
      const qRes = await api.quota(c);
      setQuota(qRes.data);
      if (role === 'observation-ops') {
        const ov = await api.opsOverview(c);
        setOpsOverview(ov.data);
        return;
      }
      const [catRes, parRes, asRes, histRes, dRes] = await Promise.all([
        api.catalog(c),
        api.parties(c),
        api.listAfterSales(c),
        api.history(c),
        api.getActiveDraft(c),
      ]);
      const items = catRes.data.items ?? [];
      setCatalog(items);
      setParties(parRes.data.items ?? []);
      setAfterSales(asRes.data.items ?? []);
      setHistory(histRes.data.items ?? []);

      let activeDraft = dRes.data;
      if (items.length > 0 && (!activeDraft.spuId || !items.some((x) => x.id === activeDraft.spuId))) {
        activeDraft = {
          ...activeDraft,
          spuId: items[0].id,
          color: items[0].colors?.[0] ?? '黑色',
          confirmToken: '',
        };
      }
      useAppStore.getState().setDraft(activeDraft);
      void saveLocalDraft(c.bookMode, c.storeId, c.warehouseId, activeDraft, true);

      if (activeDraft.spuId) {
        const matRes = await api.matrix(c, activeDraft.spuId);
        setMatrixCells(matRes.data.cells ?? []);
      } else {
        setMatrixCells([]);
      }

      if (items.length > 0) {
        setSalesItems((cur) => {
          if (cur.length > 0 && items.some((x) => x.id === cur[0].spuId)) return cur;
          const st0 = items[0];
          const sz0 = st0.sizes?.[0] ?? { sizeSystem: 'alpha', sizeRaw: 'M' };
          return [{ spuId: st0.id, name: st0.name, color: st0.colors?.[0] ?? '黑色', sizeSystem: sz0.sizeSystem, sizeRaw: sz0.sizeRaw, qty: 1 }];
        });
      } else {
        setSalesItems([]);
      }

      if (canPerformAction(role, 'purchase.confirm') || role === 'finance-auditor') {
        const ppRes = await api.pendingPrice(c);
        setPendingPrices(ppRes.data.items);
      }
      if (canPerformAction(role, 'purchase.confirm')) {
        const poRes = await api.listPO(c);
        setPos(poRes.data.items);
      }
      if (canPerformAction(role, 'shipment.dispatch') || role === 'readonly-auditor') {
        const shRes = await api.listShipments(c);
        setShipments(shRes.data.items);
      }
      if (canPerformAction(role, 'payment.confirm') || role === 'readonly-auditor') {
        const vRes = await api.listVouchers(c);
        setVouchers(vRes.data.items);
      }
    } catch (err) {
      if (err instanceof ApiError) {
        useAppStore.getState().showToast(err.message, 'err');
      }
    }
  }, [ctx]);

  const loginAs = useCallback(async (roleKey: RoleKey) => {
    const p = ROLE_PROFILES[roleKey];
    try {
      const res = await api.login(p.loginUser, '123456');
      useAppStore.getState().setSession(res.data.token, res.data.session.username, roleKey);
      const st = useAppStore.getState();
      prevScopeRef.current = `${st.bookMode}|${st.storeId}|${st.warehouseId}`;
      setAuditResult(null);
      setLookupResult(null);
      await refreshAll();
    } catch (err: any) {
      useAppStore.getState().setAuthStatus('unauthorized', err?.message || '登录失败');
      useAppStore.getState().showToast(err?.message || '登录失败', 'err');
    }
  }, [refreshAll]);

  // Boot: portal handshake, SSO discovery (PKCE S256 in-memory token), fallback to mock login only when ssoEnabled=false
  useEffect(() => {
    notifyHostReady('xijian-ai');
    const disposeHost = listenHostMessages(
      () => {},
      () => {
        useAppStore.getState().setAuthStatus('unauthorized', '宿主账号已切换，正在重新认证…');
        if (ssoCfgRef.current?.ssoEnabled) {
          void startAuthorize(ssoCfgRef.current, 'none');
        }
      },
    );
    void requestPersistentStorage();
    void archiveOldLocalDrafts();

    let cancelled = false;
    const boot = async () => {
      try {
        const cfgRes = await api.ssoConfig();
        if (cancelled) return;
        const cfg = cfgRes.data;
        ssoCfgRef.current = cfg;
        setSsoCfg(cfg);
        useAppStore.getState().setRuntimeMode(Boolean(cfg.ssoEnabled), cfg.ledgerMode === 'remote' ? 'remote' : 'mock');

        if (!cfg.ssoEnabled) {
          await loginAs('store-owner');
          return;
        }

        const cb = await exchangeCallback(cfg, verifyIdTokenNonce);
        if (cancelled) return;
        if (cb.authRequired) {
          useAppStore.getState().setAuthStatus('unauthorized', '请先在织新平台门户完成登录');
          return;
        }
        let token = cb.token;
        if (!token) {
          const started = await startAuthorize(cfg, 'none');
          if (!started && !cancelled) {
            useAppStore.getState().setAuthStatus('unauthorized', '静默单点登录未完成，请点击重新登录');
          }
          return;
        }

        const baseCtx: ApiContext = { token, bookMode: 'prod', storeId: '', warehouseId: '' };
        const meRes = await api.me(baseCtx);
        if (cancelled) return;
        const sess = meRes.data.session;
        setMemorySubject(sess.username);
        useAppStore.getState().setSession(token, sess.displayName || sess.username, sess.role as RoleKey);

        try {
          const stRes = await api.stores({ ...baseCtx, bookMode: 'prod' });
          if (!cancelled && stRes.data.items?.length) {
            useAppStore.getState().setStores(stRes.data.items);
          }
        } catch (stErr) {
          if (stErr instanceof ApiError && stErr.status === 403) {
            useAppStore.getState().showToast('当前账号暂无 ClearLedger 读取权限，请在访问分配中授权', 'warn');
          }
        }
        const st = useAppStore.getState();
        prevScopeRef.current = `${st.bookMode}|${st.storeId}|${st.warehouseId}`;
        await refreshAll();
      } catch (err) {
        if (cancelled) return;
        if (err instanceof ApiError && err.status === 403) {
          useAppStore.getState().setAuthStatus('forbidden', err.message || '当前账号未获授细简AI访问权限');
        } else if (err instanceof ApiError && err.status === 401) {
          clearBrowserToken();
          useAppStore.getState().setAuthStatus('unauthorized', err.message || '平台会话已失效，请重新登录');
        } else {
          useAppStore.getState().setAuthStatus('unauthorized', (err as Error)?.message || '初始化登录失败');
        }
      }
    };
    void boot();
    return () => {
      cancelled = true;
      disposeHost();
    };
  }, [loginAs, refreshAll]);

  // Refresh only when store/book scope actually changes after login
  useEffect(() => {
    const scope = `${s.bookMode}|${s.storeId}|${s.warehouseId}`;
    if (!s.token || prevScopeRef.current === scope) return;
    prevScopeRef.current = scope;
    void refreshAll();
  }, [s.token, s.bookMode, s.storeId, s.warehouseId, refreshAll]);

  const handleCloseModal = () => {
    const st = useAppStore.getState();
    if (st.micState === 'recording') st.setMicState('idle');
    if (st.modal?.type === 'inbound-confirm' && st.draft.fsm === 'AWAITING_CONFIRM') {
      st.voidToken('关闭确认框');
    }
    window.clearInterval(guardTimer.current);
    st.closeModal();
  };

  const applyOps = async (ops: any[]) => {
    const op0 = ops[0];
    if (!op0) return;
    const st = useAppStore.getState();
    if (op0.op === 'PUSH_VIEW') {
      if (op0.target_view) st.pushView(op0.target_view);
      if (ops[1]?.op === 'SET_PARTY') st.openModal('party', '选择客户', false);
      return;
    }
    if (op0.op === 'POP_VIEW') {
      st.popView();
      return;
    }
    if (op0.op === 'UNDO') {
      await handleUndo();
      return;
    }
    if (op0.op === 'PREVIEW_SUBMIT') {
      st.setActiveView('inbound');
      await handleOpenInboundConfirm();
      return;
    }
    if (op0.op === 'CONFIRM_COMMIT') {
      if (st.draft.fsm === 'AWAITING_CONFIRM' && guardReady) await handleCommitInbound();
      else st.showToast('请先点“核对入库”并稍候', 'warn');
      return;
    }
    if (op0.op === 'ASK_CLARIFY') {
      setClarifyData(op0);
      st.openModal('clarify', '请确认一下', true);
      return;
    }
    if (op0.op === 'SET_PAYMENT') {
      st.setActiveView('finance');
      st.showToast(`已填入 ${formatCents(op0.amount_cents || 0)}，请核对确认`, 'ok');
      return;
    }
    await handlePatchOps(ops);
  };

  const handleVoiceEvent = useCallback((msg: any) => {
    const st = useAppStore.getState();
    if (msg.type === 'error') {
      st.addTrace(msg.code || 'WS_ERR', msg.message);
      st.showToast(msg.message, 'err');
    } else if (msg.type === 'quota_warning') {
      void api.quota(ctx()).then((r) => setQuota(r.data)).catch(() => {});
    } else if (msg.type === 'draft_patch') {
      void applyOps(msg.ops ?? []);
    }
  }, [ctx]);

  // Lazy voice WebSocket: only connect when voice modal/recording is active
  const voiceActive = s.modal?.type === 'mic' || s.micState === 'recording';
  useVoiceSession(handleVoiceEvent, voiceActive);

  const runUtterance = async (text: string) => {
    const st = useAppStore.getState();
    st.addTrace('NLU_IN', text);
    st.setSubtitle(`“${text}”`);
    window.setTimeout(() => useAppStore.getState().setSubtitle(''), 2200);
    try {
      const res = await api.parseNLU(ctx(), text, st.activeView, { spuId: st.draft.spuId, color: st.draft.color });
      await applyOps(res.data.parsed.ops);
    } catch (err) {
      if (err instanceof ApiError) {
        st.addTrace(err.businessCode, err.message);
        st.showToast(err.message, 'err');
      } else {
        st.showToast('识别请求失败，请稍后重试', 'err');
      }
    }
  };

  const handlePatchOps = async (ops: any[]) => {
    const st = useAppStore.getState();
    const local = applyDraftPatchWithFence(st.draft, { draftId: st.draft.draftId, baseRev: st.draft.draftRev, ops });
    if (!local.applied) return;
    st.setDraft(local.draft);
    if (!st.online) {
      void saveLocalDraft(st.bookMode, st.storeId, st.warehouseId, local.draft, false);
      st.showToast('已暂存本机', 'warn');
      return;
    }
    try {
      const res = await api.patchDraft(ctx(), st.draft.draftId, st.draft.draftRev, ops);
      if (res.data.applied) {
        st.setDraft(res.data.draft);
        void saveLocalDraft(st.bookMode, st.storeId, st.warehouseId, res.data.draft, true);
      }
    } catch (err: any) {
      st.showToast(err?.message || '同步失败', 'err');
    }
  };

  const handleUndo = async () => {
    const st = useAppStore.getState();
    if (!st.online) {
      const u = undoInboundDraft(st.draft);
      if (u.ok) st.setDraft(u.draft);
      return;
    }
    try {
      const res = await api.undoDraft(ctx(), st.draft.draftId);
      if (res.data.ok) st.setDraft(res.data.draft);
    } catch (err: any) {
      st.showToast(err?.message || '撤销失败', 'err');
    }
  };

  const handleRedo = async () => {
    const st = useAppStore.getState();
    if (!st.online) {
      const r = redoInboundDraft(st.draft);
      if (r.ok) st.setDraft(r.draft);
      return;
    }
    try {
      const res = await api.redoDraft(ctx(), st.draft.draftId);
      if (res.data.ok) st.setDraft(res.data.draft);
    } catch (err: any) {
      st.showToast(err?.message || '重做失败', 'err');
    }
  };

  const handleOpenInboundConfirm = async () => {
    const st = useAppStore.getState();
    if (!st.online) {
      st.showToast('已断网，请联网后再核对入库', 'err');
      return;
    }
    try {
      const pv = await api.validatePreview(ctx(), st.draft.draftId);
      st.setDraft({ ...st.draft, confirmToken: pv.data.confirmToken, fsm: 'AWAITING_CONFIRM' });
      setGuardPct(0);
      setGuardReady(false);
      st.openModal('inbound-confirm', '核对本次入库', false);
      const start = Date.now();
      window.clearInterval(guardTimer.current);
      guardTimer.current = window.setInterval(() => {
        const pct = Math.min(100, Math.round(((Date.now() - start) / 800) * 100));
        setGuardPct(pct);
        if (pct >= 100) {
          window.clearInterval(guardTimer.current);
          setGuardReady(true);
        }
      }, 50);
    } catch (err: any) {
      st.showToast(err?.message || '预检失败', 'err');
    }
  };

  const handleCommitInbound = async () => {
    const st = useAppStore.getState();
    if (st.draft.fsm === 'COMMITTING') return;
    if (!st.online) {
      st.showToast('已断网，请联网后再确认入库', 'err');
      return;
    }
    st.setDraft({ ...st.draft, fsm: 'COMMITTING' });
    try {
      const res = await api.commitInbound(ctx(), st.draft.draftId, st.draft.confirmToken, false, makeIdemKey());
      st.setDraft(res.data.draft);
      handleCloseModal();
      st.showToast(`已入库 ${res.data.result.totalQty} 件`, 'ok');
      await refreshAll();
    } catch (err: any) {
      handleCloseModal();
      st.voidToken('提交失败');
      st.showToast(err instanceof ApiError ? err.message : '提交失败', 'err');
    }
  };

  const handlePhotoFile = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    try {
      const p = await processCapturedFile(file);
      useAppStore.getState().addTrace('PHOTO_OK', `${p.width}x${p.height} ${Math.round(p.bytes / 1024)}KB sha=${p.sha256.slice(0, 8)}`);
      await handlePhotoSearch('similar', p.sha256);
    } catch (err: any) {
      useAppStore.getState().showToast(err?.message || '图片处理失败', 'err');
    }
  };

  const handlePhotoSearch = async (hint: 'similar', sha256?: string) => {
    try {
      const res = await api.photoLookup(ctx(), { hint, sha256 });
      setLookupResult(res.data);
      if (profile.tabs.includes('lookup')) useAppStore.getState().setActiveView('lookup');
    } catch (err: any) {
      useAppStore.getState().showToast(err?.message || '找款失败', 'err');
    }
  };

  const sharedProps: RoleViewsProps = {
    catalog,
    matrixCells,
    parties,
    pos,
    pendingPrices,
    shipments,
    afterSales,
    vouchers,
    history,
    auditResult,
    opsOverview,
    lookupResult,
    selectedPartyId,
    salesItems,
    onRefresh: () => void refreshAll(),
    onPatchDelta: (key, op, val) => {
      const [color, size_system, size_raw] = key.split('|');
      void handlePatchOps([op === 'SET_SKU_QTY' ? { op, color, size_system, size_raw, qty: val } : { op, color, size_system, size_raw, delta: val }]);
    },
    onAllocUnalloc: (color, size_system, size_raw) =>
      void handlePatchOps([
        { op: 'SET_UNALLOCATED_QTY', color, qty_delta: -1 },
        { op: 'DELTA_SKU_QTY', color, size_system, size_raw, delta: 1 },
      ]),
    onUndo: () => void handleUndo(),
    onRedo: () => void handleRedo(),
    onSwitchSpu: async () => {
      if (catalog.length === 0) return;
      const curIdx = catalog.findIndex((x) => x.id === s.draft.spuId);
      const target = catalog[(curIdx + 1) % catalog.length];
      if (!target) return;
      const updated = { ...s.draft, spuId: target.id, color: target.colors?.[0] ?? '黑色', confirmToken: '' };
      s.setDraft(updated);
      if (s.online) {
        try {
          await api.putActiveDraft(ctx(), updated);
          const m = await api.matrix(ctx(), target.id);
          setMatrixCells(m.data.cells);
        } catch (err: any) {
          s.showToast(err?.message || '换款失败', 'err');
        }
      }
    },
    onChangeColor: (color) => s.setDraft({ ...s.draft, color }),
    onChangePoRef: (poRef) => s.setDraft({ ...s.draft, poRef, confirmToken: '' }),
    onOpenInboundConfirm: () => void handleOpenInboundConfirm(),
    onPhotoSearch: (hint) => void handlePhotoSearch(hint),
    onClearLookup: () => setLookupResult(null),
    onPickFoundForInbound: async (spuId) => {
      const st = catalog.find((x) => x.id === spuId);
      const updated = { ...s.draft, spuId, color: st?.colors?.[0] ?? '黑色', confirmToken: '' };
      s.setDraft(updated);
      s.setActiveView('inbound');
      if (s.online) {
        try {
          await api.putActiveDraft(ctx(), updated);
          const m = await api.matrix(ctx(), spuId);
          setMatrixCells(m.data.cells);
        } catch (err: any) {
          s.showToast(err?.message || '加载库存失败', 'err');
        }
      }
    },
    onPickFoundForSales: () => s.setActiveView('sales'),
    onSalesQty: (idx, step) =>
      setSalesItems((arr) => arr.map((it, i) => (i === idx ? { ...it, qty: Math.max(1, it.qty + step) } : it))),
    onCommitSales: async (dispatchNow) => {
      if (!selectedPartyId) {
        s.openModal('party', '选择客户', false);
        return;
      }
      if (!s.online) {
        s.showToast('已断网，请联网后再开单', 'err');
        return;
      }
      try {
        const res = await api.commitSales(ctx(), {
          partyId: selectedPartyId,
          items: salesItems,
          dispatchNow,
          allowNegativeStock: s.allowNegativeStock,
        });
        if (dispatchNow && res.data.printSnapshot) {
          setLastReceipt(res.data.printSnapshot);
          s.openModal('receipt', '电子小票', true);
        } else {
          s.showToast('已开单占货，已通知仓库发货', 'ok');
        }
        await refreshAll();
      } catch (err: any) {
        s.showToast(err?.message || '开单失败', 'err');
      }
    },
    onParkSales: () => s.showToast('已挂单', 'ok'),
    onSubmitAfterSales: async (type) => {
      const latestSo = history.find((h) => h.kind === '销售' || h.kind === '占货')?.no;
      if (!latestSo && s.ledgerMode === 'remote') {
        s.showToast('暂无可关联的原销售单', 'warn');
        return;
      }
      const it0 = salesItems[0] ?? { spuId: catalog[0]?.id ?? 'SPU-01', color: '黑色', sizeSystem: 'alpha', sizeRaw: 'M' };
      try {
        await api.createAfterSales(ctx(), { soNo: latestSo || 'SO-1002', type, qty: 1, spuId: it0.spuId, color: it0.color, sizeSystem: it0.sizeSystem, sizeRaw: it0.sizeRaw });
        s.showToast('已提交，待仓库验货', 'ok');
        await refreshAll();
      } catch (err: any) {
        s.showToast(err?.message || '提交失败', 'err');
      }
    },
    onConfirmPO: async (no) => {
      try {
        await api.confirmPO(ctx(), no);
        s.showToast('已确认订货', 'ok');
        await refreshAll();
      } catch (err: any) {
        s.showToast(err?.message || '确认采购单失败', 'err');
      }
    },
    onPatchPrice: async (key, yuan) => {
      try {
        await api.patchPrice(ctx(), key, yuan);
        s.showToast(`已补价 ¥${yuan}`, 'ok');
        await refreshAll();
      } catch (err: any) {
        s.showToast(err?.message || '补价失败', 'err');
      }
    },
    onChangeBarcode: async (spuId, barcode) => {
      try {
        await api.changeBarcode(ctx(), spuId, barcode);
        s.showToast(`条码已改为 ${barcode}`, 'ok');
        await refreshAll();
      } catch (err: any) {
        s.showToast(err?.message || '改条码失败', 'err');
      }
    },
    onPackShipment: async (no) => {
      try {
        await api.packShipment(ctx(), no);
        s.showToast('已打包', 'ok');
        await refreshAll();
      } catch (err: any) {
        s.showToast(err?.message || '打包失败', 'err');
      }
    },
    onDispatchShipment: async (no) => {
      if (!s.online) {
        s.showToast('已断网，请联网后发货', 'err');
        return;
      }
      try {
        const res = await api.dispatchShipment(ctx(), no);
        setLastReceipt(res.data.printSnapshot);
        s.openModal('receipt', '电子小票', true);
        await refreshAll();
      } catch (err: any) {
        s.showToast(err?.message || '发货失败', 'err');
      }
    },
    onInspectAS: async (asNo, good) => {
      try {
        await api.inspectAfterSales(ctx(), asNo, good);
        s.showToast(good ? '良品已回库' : '已转入残次', 'ok');
        await refreshAll();
      } catch (err: any) {
        s.showToast(err?.message || '验货失败', 'err');
      }
    },
    onCloseAS: async (asNo) => {
      try {
        await api.closeAfterSales(ctx(), asNo);
        s.showToast('已结单', 'ok');
        await refreshAll();
      } catch (err: any) {
        s.showToast(err?.message || '结单失败', 'err');
      }
    },
    onRunAudit: async () => {
      try {
        const res = await api.auditHealth(ctx());
        setAuditResult(res.data);
      } catch (err: any) {
        s.showToast(err?.message || '巡检失败', 'err');
      }
    },
    onConfirmVoucher: async (channel, amountCents, ref) => {
      if (!s.online) {
        s.showToast('已断网，请联网后确认', 'err');
        return;
      }
      try {
        await api.confirmVoucher(ctx(), { ref, channel, amountCents, direction: 'in_receipt' });
        s.showToast(`已确认收款 ${formatCents(amountCents)}`, 'ok');
        await refreshAll();
      } catch (err: any) {
        s.showToast(err?.message || '收款确认失败', 'err');
      }
    },
    onReverseVoucher: async (no) => {
      try {
        await api.reverseVoucher(ctx(), no);
        s.showToast('已红字冲销', 'ok');
        await refreshAll();
      } catch (err: any) {
        s.showToast(err?.message || '冲销失败', 'err');
      }
    },
  };

  const asrQ = quota.asr ?? { remainingPct: 100, warning: false, tripped: false };
  const probe = probeVoiceCapabilities();
  const safeUtts = (ROLE_UTTERANCES[s.role] ?? []).filter(([, , deny]) => !deny);
  const curStyle = catalog.find((x) => x.id === s.draft.spuId) ?? catalog[0];
  const draftSum = Object.values(s.draft.deltas).reduce((a, b) => a + (b || 0), 0);
  const activeStore = s.stores.find((x) => x.storeId === s.storeId && x.warehouseId === s.warehouseId);
  const storeName = activeStore?.storeName || (s.ledgerMode === 'remote' ? (s.stores[0]?.storeName || '未建门店') : (s.storeId === 'S1' ? '春熙店' : '荷花池'));

  if (s.authStatus === 'loading') {
    return (
      <div className="h-dvh w-full flex flex-col items-center justify-center bg-[var(--bg)] gap-3 text-[var(--ink-2)]">
        <div className="w-8 h-8 rounded-full border-2 border-[var(--border-strong)] border-t-[var(--role-accent)] animate-spin" />
        <div className="text-[13.5px] font-semibold">正在连接细简AI 工作台…</div>
      </div>
    );
  }

  if (s.authStatus === 'unauthorized' || s.authStatus === 'forbidden') {
    return (
      <div className="h-dvh w-full flex items-center justify-center bg-[var(--bg)] p-6">
        <div className="w-full max-w-[420px] bg-white border border-[var(--border)] rounded-2xl p-6 shadow-sm text-center space-y-4">
          <div className="text-[17px] font-extrabold text-[var(--ink)]">
            {s.authStatus === 'forbidden' ? '暂无访问权限' : '需要登录平台账号'}
          </div>
          <div className="text-[13.5px] text-[var(--ink-2)] leading-relaxed">{s.authMessage}</div>
          {s.authStatus === 'forbidden' ? (
            <div className="text-[12px] text-[var(--ink-3)]">
              请联系管理员在管理台「已部署应用 → 访问分配」为当前账号授予细简AI 与 ClearLedger 角色。
            </div>
          ) : (
            ssoCfg?.ssoEnabled && (
              <button
                type="button"
                onClick={() => void startAuthorize(ssoCfg, '')}
                className="w-full min-h-[44px] rounded-xl bg-[var(--role-accent)] text-white font-bold"
              >
                前往平台登录
              </button>
            )
          )}
        </div>
      </div>
    );
  }

  return (
    <div className="h-dvh w-full flex flex-col bg-[var(--bg)] overflow-hidden relative">
      <input
        ref={fileInputRef}
        type="file"
        accept="image/*"
        capture="environment"
        className="hidden"
        onChange={(e) => void handlePhotoFile(e)}
      />

      {/* Desktop Top Navigation Bar (>= 860px) */}
      <header className="hidden min-[860px]:flex h-[58px] px-6 bg-white border-b border-[var(--border)] items-center justify-between gap-4 shrink-0">
        <div className="flex items-center gap-3 shrink-0">
          {!embedded && (
            <>
              <div className="flex items-center gap-2">
                <span className="w-2.5 h-2.5 rounded-full bg-[var(--role-accent)]" />
                <span className="text-[16px] font-extrabold tracking-tight">细简AI</span>
              </div>
              <span className="w-px h-4 bg-[var(--border-strong)]" />
            </>
          )}
          <button
            type="button"
            onClick={() => s.toggleStore()}
            className="text-[13px] font-semibold text-[var(--ink-2)] px-2 py-1 rounded-lg hover:bg-[var(--bg)] transition"
          >
            {storeName} ▾
          </button>
          <button
            type="button"
            onClick={() => s.setBookMode(s.bookMode === 'prod' ? 'demo' : 'prod')}
            className={`px-2.5 py-1 rounded-full text-[11.5px] font-bold border transition ${
              s.bookMode === 'demo'
                ? 'bg-[#FFF3C9] text-[#92400E] border-[#F6D273]'
                : 'bg-[var(--card-soft)] text-[var(--ink-2)] border-[var(--border)] hover:bg-[var(--bg)]'
            }`}
          >
            {s.bookMode === 'demo' ? '练习账' : '正式账'}
          </button>
        </div>

        {profile.tabs.length > 1 && (
          <nav className="flex items-center gap-1 p-1 bg-[#ECEAE4] rounded-xl">
            {profile.tabs.map((k) => (
              <button
                key={k}
                type="button"
                onClick={() => s.setActiveView(k)}
                className={`min-h-[34px] px-4 rounded-[9px] text-[13px] font-bold transition ${
                  s.activeView === k ? 'bg-white text-[var(--role-accent)] shadow-sm' : 'text-[var(--ink-2)] hover:text-[var(--ink)]'
                }`}
              >
                {profile.tabLabels[k]}
              </button>
            ))}
          </nav>
        )}

        <div className="flex items-center gap-2 shrink-0">
          {s.role !== 'observation-ops' && (
            <>
              <button
                type="button"
                onClick={() => s.openModal('camera', '拍照找款', true)}
                className="min-h-[34px] px-3 rounded-lg border border-[var(--border)] bg-white text-[12.5px] font-semibold text-[var(--ink-2)] hover:bg-[var(--bg)]"
              >
                拍照找款
              </button>
              <button
                type="button"
                onClick={() => s.openModal('text', '打字或听写', true)}
                className="min-h-[34px] px-3 rounded-lg border border-[var(--border)] bg-white text-[12.5px] font-semibold text-[var(--ink-2)] hover:bg-[var(--bg)]"
              >
                打字
              </button>
              <button
                type="button"
                onClick={() => {
                  s.setMicState(asrQ.tripped ? 'tripped' : 'recording');
                  s.openModal('mic', '语音输入', true);
                }}
                className={`min-h-[34px] px-3.5 rounded-full text-white text-[12.5px] font-bold inline-flex items-center gap-1.5 ${
                  asrQ.tripped ? 'bg-gray-400' : 'bg-[var(--role-accent)] hover:opacity-95'
                }`}
              >
                <svg className="w-3.5 h-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4"><path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z" /><path d="M19 10v2a7 7 0 0 1-14 0v-2" /></svg>
                {asrQ.tripped ? '语音已暂停' : profile.micLabel}
              </button>
            </>
          )}
          <button
            type="button"
            onClick={() => s.openModal('account', '岗位与设置', true)}
            className="min-h-[34px] px-3 rounded-lg border border-[var(--border)] bg-[var(--card-soft)] text-[12.5px] font-bold inline-flex items-center gap-1.5 hover:bg-[var(--bg)]"
          >
            <span className="w-2 h-2 rounded-full bg-[var(--role-accent)]" />
            {profile.label} ▾
          </button>
        </div>
      </header>

      {/* Mobile Minimal 1-row 46px Header (< 860px) */}
      <header
        className="flex min-[860px]:hidden h-[46px] px-3.5 bg-white border-b border-[var(--border)] items-center justify-between shrink-0 select-none"
        onPointerDown={() => {
          longPressTimer.current = window.setTimeout(() => s.openModal('diag', '排障信息', false), 600);
        }}
        onPointerUp={() => window.clearTimeout(longPressTimer.current)}
        onPointerLeave={() => window.clearTimeout(longPressTimer.current)}
      >
        <div className="flex items-center gap-2">
          <span className="w-[9px] h-[9px] rounded-full bg-[var(--role-accent)]" />
          <button
            type="button"
            onClick={() => s.openModal('account', '岗位与设置', false)}
            className="text-[14.5px] font-extrabold"
          >
            {profile.label}
          </button>
          <span className="w-px h-3 bg-[var(--border-strong)]" />
          <button type="button" onClick={() => s.toggleStore()} className="text-[12.5px] font-semibold text-[var(--ink-2)] px-1 py-1 rounded">
            {storeName} ▾
          </button>
        </div>
        <div className="flex items-center gap-1.5 text-[11px] font-bold text-[var(--rose)]">
          {s.micState === 'recording' && (
            <>
              <span className="w-2 h-2 rounded-full bg-[var(--rose)] animate-pulse" />
              在听
            </>
          )}
        </div>
      </header>

      {/* On-demand thin alert strips */}
      {s.bookMode === 'demo' && (
        <div className="flex items-center justify-between px-4 min-[860px]:px-6 py-1.5 text-[12px] font-bold bg-[#FFF3C9] text-[#92400E] border-b border-[#F6D273] shrink-0">
          <span>练习账模式 · 所有操作不影响正式库存</span>
          <button
            type="button"
            onClick={async () => {
              try {
                await api.resetDemo(ctx());
                s.showToast('练习账已重置', 'ok');
                await refreshAll();
              } catch (err: any) {
                s.showToast(err?.message || '重置失败', 'err');
              }
            }}
            className="underline font-extrabold"
          >
            重置练习账
          </button>
        </div>
      )}
      {!s.online && (
        <div className="px-4 min-[860px]:px-6 py-1.5 text-[12px] font-bold bg-[var(--rose-soft)] text-[#991B1B] border-b border-[#F7C1C1] shrink-0">
          已断网 · 草稿仅存本机，联网后请核对再提交
        </div>
      )}
      {asrQ.tripped && s.role !== 'observation-ops' && (
        <div className="px-4 min-[860px]:px-6 py-1.5 text-[12px] font-bold bg-[var(--rose-soft)] text-[#991B1B] border-b border-[#F7C1C1] shrink-0">
          语音已暂停 · 请使用“打字”输入
        </div>
      )}
      {!asrQ.tripped && asrQ.warning && s.role !== 'observation-ops' && (
        <div className="px-4 min-[860px]:px-6 py-1.5 text-[12px] font-bold bg-[var(--amber-soft)] text-[#92400E] border-b border-[#F9D99B] shrink-0">
          免费语音额剩 {asrQ.remainingPct}%
        </div>
      )}

      {/* View Stack Bar */}
      {s.viewStack.length > 0 && (
        <div className="bg-[var(--ink)] text-white px-4 min-[860px]:px-6 py-1.5 flex items-center justify-between text-[12px] font-semibold shrink-0">
          <span>已暂存上一页</span>
          <button type="button" onClick={() => s.popView()} className="text-[#FDBA74] font-bold">← 返回</button>
        </div>
      )}

      {/* Mobile Segmented Tabs (< 860px) */}
      {profile.tabs.length > 1 && (
        <div className="min-[860px]:hidden px-3.5 pt-2.5 pb-1 shrink-0">
          <div className="flex gap-1 p-1 bg-[#ECEAE4] rounded-xl">
            {profile.tabs.map((k) => (
              <button
                key={k}
                type="button"
                onClick={() => s.setActiveView(k)}
                className={`flex-1 min-h-[32px] rounded-[9px] text-[12.5px] font-bold transition ${
                  s.activeView === k ? 'bg-white text-[var(--role-accent)] shadow-sm' : 'text-[var(--ink-2)]'
                }`}
              >
                {profile.tabLabels[k]}
              </button>
            ))}
          </div>
        </div>
      )}

      {/* Main Scrollable Workspace */}
      <main className="flex-1 overflow-y-auto">
        <div className="w-full max-w-[1200px] mx-auto px-3.5 py-3 min-[860px]:px-6 min-[860px]:py-5 pb-8">
          {s.activeView === 'inbound' && <InboundView {...sharedProps} />}
          {s.activeView === 'lookup' && <LookupView {...sharedProps} />}
          {s.activeView === 'sales' && <SalesView {...sharedProps} />}
          {s.activeView === 'buyer_po' && <BuyerView {...sharedProps} />}
          {s.activeView === 'warehouse_ops' && <WarehouseOpsView {...sharedProps} />}
          {s.activeView === 'finance' && <FinanceView {...sharedProps} />}
          {s.activeView === 'audit_ledger' && <AuditLedgerView {...sharedProps} />}
          {s.activeView === 'ops' && <OpsView {...sharedProps} />}
        </div>
      </main>

      {s.subtitle && (
        <div className="fixed left-1/2 -translate-x-1/2 bottom-[86px] min-[860px]:bottom-6 max-w-[90vw] bg-black/90 text-white rounded-xl px-4 py-2 text-[13px] z-40 shadow-lg">
          {s.subtitle}
        </div>
      )}
      {s.toast && (
        <div
          className={`fixed left-1/2 -translate-x-1/2 top-[68px] max-w-[90vw] text-white px-4 py-2 rounded-xl text-[13px] font-semibold text-center z-50 pointer-events-none shadow-lg ${
            s.toast.tone === 'ok' ? 'bg-[#065F46]' : s.toast.tone === 'warn' ? 'bg-[#92400E]' : s.toast.tone === 'err' ? 'bg-[#991B1B]' : 'bg-[#18181B]'
          }`}
        >
          {s.toast.msg}
        </div>
      )}

      {/* Mobile Bottom Bar (< 860px) */}
      {s.role === 'observation-ops' ? (
        <footer className="flex min-[860px]:hidden bg-white border-t border-[var(--border)] px-4 py-2.5 items-center justify-between text-[12.5px] text-[var(--ink-3)] font-semibold shrink-0">
          <span>只读运行观察模式</span>
          <button type="button" onClick={() => s.openModal('more', '更多', false)} className="text-[var(--role-accent)] font-bold">更多</button>
        </footer>
      ) : (
        <footer className="grid min-[860px]:hidden bg-white border-t border-[var(--border)] px-3 pt-1.5 pb-[calc(10px+var(--safe-b))] grid-cols-[1fr_1.2fr_1fr_1fr] items-end gap-1 shrink-0">
          <button type="button" onClick={() => s.openModal('camera', '拍照找款', false)} className="min-h-[46px] flex flex-col items-center justify-center gap-0.5 text-[10.5px] font-semibold text-[var(--ink-2)]">
            <svg className="w-[22px] h-[22px]" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"><path d="M23 19a2 2 0 0 1-2 2H3a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h4l2-3h6l2 3h4a2 2 0 0 1 2 2z" /><circle cx="12" cy="13" r="4" /></svg>
            <span>拍照</span>
          </button>
          <div className="flex flex-col items-center -mt-4">
            <button
              type="button"
              aria-label="说话"
              onClick={() => {
                s.setMicState(asrQ.tripped ? 'tripped' : 'recording');
                s.openModal('mic', '语音输入', false);
              }}
              className={`w-[58px] h-[58px] rounded-full text-white flex items-center justify-center shadow-lg ${
                s.micState === 'recording' ? 'bg-[var(--rose)] mic-pulse' : asrQ.tripped ? 'bg-gray-400' : 'bg-[var(--role-accent)]'
              }`}
            >
              <svg className="w-[25px] h-[25px]" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2"><path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z" /><path d="M19 10v2a7 7 0 0 1-14 0v-2" /><line x1="12" y1="19" x2="12" y2="22" /></svg>
            </button>
            <span className="text-[10px] font-bold mt-0.5" style={{ color: asrQ.tripped ? 'var(--ink-3)' : 'var(--role-accent)' }}>
              {asrQ.tripped ? '已暂停' : profile.micLabel}
            </span>
          </div>
          <button type="button" onClick={() => s.openModal('text', '打字或听写', false)} className={`min-h-[46px] flex flex-col items-center justify-center gap-0.5 text-[10.5px] font-semibold ${asrQ.tripped ? 'text-[var(--amber)] font-extrabold' : 'text-[var(--ink-2)]'}`}>
            <svg className="w-[22px] h-[22px]" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"><rect x="2" y="5" width="20" height="14" rx="2" /><line x1="7" y1="14" x2="17" y2="14" /></svg>
            <span>打字</span>
          </button>
          <button type="button" onClick={() => s.openModal('more', '更多', false)} className="min-h-[46px] flex flex-col items-center justify-center gap-0.5 text-[10.5px] font-semibold text-[var(--ink-2)]">
            <svg className="w-[22px] h-[22px]" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"><circle cx="5" cy="12" r="1.6" /><circle cx="12" cy="12" r="1.6" /><circle cx="19" cy="12" r="1.6" /></svg>
            <span>更多</span>
          </button>
        </footer>
      )}

      {/* Responsive Modal / Bottom Sheet */}
      {s.modal && (
        <div
          className={`fixed inset-0 bg-black/45 z-50 flex justify-center ${
            s.modal.center ? 'items-center p-4' : 'items-end min-[860px]:items-center min-[860px]:p-4'
          }`}
          onClick={handleCloseModal}
        >
          <div
            className={`w-full max-w-[460px] bg-white flex flex-col overflow-hidden shadow-2xl ${
              s.modal.center ? 'rounded-2xl max-h-[86dvh]' : 'rounded-t-[22px] min-[860px]:rounded-2xl max-h-[84dvh]'
            }`}
            onClick={(e) => e.stopPropagation()}
          >
            <div className="px-4 py-3.5 border-b border-[var(--border)] flex items-center justify-between font-extrabold text-[15px] shrink-0">
              <span>{s.modal.title}</span>
              <button type="button" onClick={handleCloseModal} className="w-[30px] h-[30px] rounded-full bg-[var(--bg)] text-[var(--ink-2)] text-[17px] hover:bg-[#ECEAE4]">×</button>
            </div>
            <div ref={sheetBodyRef} className="p-4 overflow-y-auto flex-1">
              {s.modal.type === 'inbound-confirm' && curStyle && (
                <div>
                  <div className="font-extrabold text-[15px] mb-2">{curStyle.name}</div>
                  {Object.entries(s.draft.deltas)
                    .filter(([, q]) => q > 0)
                    .map(([k, q]) => {
                      const [c, , sz] = k.split('|');
                      return (
                        <div key={k} className="flex justify-between py-1 text-[13.5px]">
                          <span className="text-[var(--ink-2)]">{c} · {sz}</span>
                          <strong className="num">+{q} 件</strong>
                        </div>
                      );
                    })}
                  <div className="flex justify-between pt-2.5 mt-2 border-t border-[var(--border)] text-[15px]">
                    <span>合计入库</span>
                    <strong className="text-[var(--green)] num">+{draftSum} 件</strong>
                  </div>
                  {profile.canSeeCost && curStyle.costPriceCents && (
                    <div className="flex justify-between py-1 text-[13.5px]">
                      <span className="text-[var(--ink-2)]">估算金额</span>
                      <strong className="num">{formatCents(draftSum * curStyle.costPriceCents)}</strong>
                    </div>
                  )}
                  <div className="h-1 bg-amber-200 rounded-full overflow-hidden mt-3 mb-1">
                    <div className="h-full bg-[var(--amber)] transition-all" style={{ width: `${guardPct}%` }} />
                  </div>
                  <div className="text-[12px] text-[var(--ink-3)] mb-3">{guardReady ? '可以确认入库了' : '正在核对，请稍候…'}</div>
                  {s.draft.fsm === 'COMMITTING' ? (
                    <button type="button" disabled className="w-full min-h-[46px] rounded-[13px] bg-[var(--green)] text-white font-bold opacity-60">正在入库…</button>
                  ) : (
                    <div className="grid grid-cols-2 gap-2.5">
                      <button type="button" onClick={handleCloseModal} className="min-h-[46px] rounded-[13px] border border-[var(--border-strong)] font-bold">回去改</button>
                      <button type="button" onClick={() => void handleCommitInbound()} className="min-h-[46px] rounded-[13px] bg-[var(--green)] text-white font-bold">确认入库</button>
                    </div>
                  )}
                </div>
              )}

              {s.modal.type === 'mic' && (
                <div className="flex flex-col gap-2.5">
                  {asrQ.tripped && (
                    <div className="px-3 py-2 rounded-xl bg-[var(--rose-soft)] text-[#991B1B] text-[12px] font-semibold">
                      免费语音已暂停，请在下方直接打字或使用系统听写
                    </div>
                  )}
                  <div className="text-[12px] font-bold text-[var(--ink-3)]">常用指令</div>
                  <div className="flex flex-col gap-1.5">
                    {safeUtts.map(([txt, label]) => (
                      <button
                        key={txt}
                        type="button"
                        onClick={() => {
                          handleCloseModal();
                          void runUtterance(txt);
                        }}
                        className="min-h-[42px] px-3 rounded-xl border border-[var(--border)] bg-[var(--card-soft)] text-[13px] font-semibold flex justify-between items-center hover:bg-[var(--bg)]"
                      >
                        <span>“{txt}”</span>
                        <span className="text-[11px] text-[var(--ink-3)]">{label}</span>
                      </button>
                    ))}
                  </div>
                  <div className="pt-2 border-t border-[var(--border)]">
                    <textarea
                      value={textInput}
                      onChange={(e) => setTextInput(e.target.value)}
                      placeholder="也可直接输入或使用键盘听写…"
                      className="w-full h-[68px] border border-[var(--border)] rounded-xl p-2.5 text-[13px] outline-none"
                    />
                    <button
                      type="button"
                      onClick={() => {
                        const v = textInput.trim();
                        setTextInput('');
                        handleCloseModal();
                        if (v) void runUtterance(v);
                      }}
                      className="w-full min-h-[42px] rounded-xl bg-[var(--role-accent)] text-white font-bold mt-2"
                    >
                      发送指令
                    </button>
                  </div>
                </div>
              )}

              {s.modal.type === 'text' && (
                <div>
                  <textarea
                    value={textInput}
                    onChange={(e) => setTextInput(e.target.value)}
                    placeholder="例：M 再加 2 件，或 XL 改为 1"
                    className="w-full h-[96px] border border-[var(--border)] rounded-xl p-3 text-[13.5px] outline-none"
                  />
                  <button
                    type="button"
                    onClick={() => {
                      const v = textInput.trim();
                      setTextInput('');
                      handleCloseModal();
                      if (v) void runUtterance(v);
                    }}
                    className="w-full min-h-[46px] rounded-[13px] bg-[var(--role-accent)] text-white font-bold mt-3"
                  >
                    确定
                  </button>
                </div>
              )}

              {s.modal.type === 'camera' && (
                <div className="flex flex-col gap-2.5">
                  <button
                    type="button"
                    onClick={() => fileInputRef.current?.click()}
                    className="min-h-[46px] px-3.5 rounded-xl bg-[var(--role-accent)] text-white font-bold flex justify-between items-center"
                  >
                    <span>打开系统相机 / 相册</span>
                    <span className="text-[11.5px] opacity-85">自动压缩</span>
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      handleCloseModal();
                      void handlePhotoSearch('similar');
                    }}
                    className="min-h-[44px] px-3.5 rounded-xl border border-[var(--border)] bg-[var(--card-soft)] font-semibold flex justify-between items-center hover:bg-[var(--bg)]"
                  >
                    <span>使用示例黑裙试算找款</span>
                    <span className="text-[11px] text-[var(--ink-3)]">相似对比</span>
                  </button>
                </div>
              )}

              {s.modal.type === 'zoom' && curStyle && (
                <div>
                  <div className="h-[280px] rounded-xl overflow-hidden bg-[#FAF9F6] border border-[var(--border)]">
                    <GarmentSvg spuId={curStyle.id} />
                  </div>
                  <div className="mt-3 font-extrabold text-[15.5px]">{curStyle.name}</div>
                  <div className="text-[12.5px] text-[var(--ink-3)]">{curStyle.tag} · {curStyle.supplier}</div>
                </div>
              )}

              {s.modal.type === 'clarify' && clarifyData && (
                <div>
                  <div className="text-[14.5px] font-bold mb-3">{clarifyData.prompt}</div>
                  <div className="flex flex-col gap-2">
                    {(clarifyData.options ?? []).map((o: any, i: number) => (
                      <button
                        key={i}
                        type="button"
                        onClick={() => {
                          handleCloseModal();
                          s.showToast(`已按“${o.label}”处理`, 'ok');
                        }}
                        className="min-h-[44px] px-3 rounded-xl border border-[var(--border)] bg-[var(--card-soft)] font-semibold flex justify-between items-center hover:bg-[var(--bg)]"
                      >
                        <span>{o.label}</span>
                        <span className="text-[11px] text-[var(--ink-3)]">选这个</span>
                      </button>
                    ))}
                  </div>
                </div>
              )}

              {s.modal.type === 'party' && (
                <div className="flex flex-col gap-2">
                  {parties.filter((x) => x.priceTier !== 'supplier').length === 0 ? (
                    <div className="text-center py-6 text-[var(--ink-3)] text-[13px]">暂无客户档案</div>
                  ) : (
                    parties
                      .filter((x) => x.priceTier !== 'supplier')
                      .map((x) => (
                        <button
                          key={x.id}
                          type="button"
                          onClick={() => {
                            setSelectedPartyId(x.id);
                            handleCloseModal();
                          }}
                          className="min-h-[48px] px-3.5 rounded-xl border border-[var(--border)] bg-[var(--card-soft)] font-semibold flex justify-between items-center text-left hover:bg-[var(--bg)]"
                        >
                          <div>
                            <div>{x.name}</div>
                            <div className="text-[11.5px] text-[var(--ink-3)]">尾号 {x.tail}</div>
                          </div>
                          <span className="text-[12px] text-[var(--ink-3)]">选择</span>
                        </button>
                      ))
                  )}
                </div>
              )}

              {s.modal.type === 'receipt' && lastReceipt && (
                <div>
                  <div className="bg-white border border-dashed border-zinc-400 rounded-xl p-4 font-mono text-[12.5px] leading-relaxed">
                    <div className="text-center font-extrabold">出库小票</div>
                    <hr className="border-t border-dashed border-zinc-400 my-2" />
                    <div>单号：{lastReceipt.soNo}</div>
                    <div>客户：{lastReceipt.party}</div>
                    <hr className="border-t border-dashed border-zinc-400 my-2" />
                    {(lastReceipt.items ?? []).map((it: any, i: number) => (
                      <div key={i}>
                        {it.color} {it.sizeRaw} × {it.qty} &nbsp;{formatCents(it.qty * lastReceipt.unitCents)}
                      </div>
                    ))}
                    <hr className="border-t border-dashed border-zinc-400 my-2" />
                    <div>
                      合计：<strong>{formatCents(lastReceipt.netCents)}</strong>
                    </div>
                  </div>
                  <div className="text-[11.5px] text-[var(--ink-3)] text-center mt-2">电子小票预览（打印方式待后续确认）</div>
                  <button type="button" onClick={handleCloseModal} className="w-full min-h-[46px] rounded-[13px] bg-[var(--role-accent)] text-white font-bold mt-3">
                    完成
                  </button>
                </div>
              )}

              {s.modal.type === 'more' && (
                <div className="flex flex-col gap-2">
                  <button type="button" onClick={() => s.openModal('account', '岗位与设置', false)} className="min-h-[44px] px-3.5 rounded-xl border border-[var(--border)] bg-[var(--card-soft)] font-semibold flex justify-between items-center">
                    <span>切换岗位 / 账套设置</span>
                    <span className="text-[11px] text-[var(--ink-3)]">{profile.label}</span>
                  </button>
                  <button type="button" onClick={() => s.openModal('m0', '录音与拍照能力自检', false)} className="min-h-[44px] px-3.5 rounded-xl border border-[var(--border)] bg-[var(--card-soft)] font-semibold flex justify-between items-center">
                    <span>录音 / 拍照自检</span>
                    <span className="text-[11px] text-[var(--ink-3)]">M0</span>
                  </button>
                  <button type="button" onClick={() => s.openModal('diag', '排障信息', false)} className="min-h-[44px] px-3.5 rounded-xl border border-[var(--border)] bg-[var(--card-soft)] font-semibold flex justify-between items-center">
                    <span>导出排障信息</span>
                    <span className="text-[11px] text-[var(--ink-3)]">已脱敏</span>
                  </button>
                </div>
              )}

              {s.modal.type === 'account' && (
                <div className="space-y-4">
                  {s.ssoEnabled ? (
                    <div className="p-3.5 rounded-xl bg-[var(--card-soft)] border border-[var(--border)] space-y-1.5 text-[13px]">
                      <div className="flex justify-between"><span className="text-[var(--ink-3)]">平台账号</span><strong className="font-mono text-[12px]">{s.username}</strong></div>
                      <div className="flex justify-between"><span className="text-[var(--ink-3)]">当前岗位</span><strong>{profile.label}</strong></div>
                      <div className="flex justify-between"><span className="text-[var(--ink-3)]">账务模式</span><strong>{s.ledgerMode === 'remote' ? 'ClearLedger 实时对接' : '离线演示双账套'}</strong></div>
                      <div className="pt-2 text-[11.5px] text-[var(--ink-3)]">
                        岗位权限由织新平台统一授予，如需变更请在管理台调整访问分配。
                      </div>
                    </div>
                  ) : (
                    <div>
                      <div className="text-[12px] font-bold text-[var(--ink-3)] mb-2">切换岗位视角</div>
                      <div className="grid grid-cols-2 gap-2">
                        {ROLE_ORDER.map((rk) => {
                          const p = ROLE_PROFILES[rk];
                          return (
                            <button
                              key={rk}
                              type="button"
                              onClick={() => void loginAs(rk)}
                              className={`min-h-[42px] px-3 rounded-xl border text-[12.5px] font-bold text-left ${
                                s.role === rk ? 'text-white border-transparent' : 'bg-[var(--card-soft)] border-[var(--border)] text-[var(--ink-2)] hover:bg-[var(--bg)]'
                              }`}
                              style={s.role === rk ? { background: p.accent } : undefined}
                            >
                              <div>{p.label}</div>
                              <div className="text-[10.5px] font-normal opacity-80">{p.shortDesc}</div>
                            </button>
                          );
                        })}
                      </div>
                    </div>
                  )}

                  <div className="pt-3 border-t border-[var(--border)] grid grid-cols-2 gap-2">
                    <button
                      type="button"
                      onClick={() => s.setBookMode(s.bookMode === 'prod' ? 'demo' : 'prod')}
                      className={`min-h-[38px] rounded-xl border text-[12.5px] font-bold ${
                        s.bookMode === 'demo' ? 'bg-[#FFF3C9] text-[#92400E] border-[#F6D273]' : 'bg-[var(--card-soft)] border-[var(--border)]'
                      }`}
                    >
                      账套：{s.bookMode === 'demo' ? '练习账' : '正式账'}
                    </button>
                    {s.role === 'store-owner' && (
                      <button
                        type="button"
                        onClick={() => s.setAllowNeg(!s.allowNegativeStock)}
                        className={`min-h-[38px] rounded-xl border text-[12.5px] font-bold ${
                          s.allowNegativeStock ? 'bg-[var(--amber-soft)] text-[#92400E] border-amber-300' : 'bg-[var(--card-soft)] border-[var(--border)]'
                        }`}
                      >
                        负库存：{s.allowNegativeStock ? '允许' : '严禁'}
                      </button>
                    )}
                  </div>

                  <div className="pt-2 border-t border-[var(--border)] flex gap-2">
                    <button type="button" onClick={() => s.openModal('m0', '录音与拍照能力自检', true)} className="flex-1 min-h-[38px] rounded-xl border border-[var(--border)] bg-white text-[12.5px] font-semibold">
                      录音/拍照自检
                    </button>
                    <button type="button" onClick={() => s.openModal('diag', '排障信息', true)} className="flex-1 min-h-[38px] rounded-xl border border-[var(--border)] bg-white text-[12.5px] font-semibold">
                      排障信息
                    </button>
                  </div>
                </div>
              )}

              {s.modal.type === 'm0' && (
                <div className="space-y-2.5 text-[13px]">
                  <div className="flex justify-between"><span>HTTPS 安全上下文</span><strong>{probe.secureContext ? '是' : '否'}</strong></div>
                  <div className="flex justify-between"><span>getUserMedia</span><strong>{probe.hasGetUserMedia ? '可用' : '不可用'}</strong></div>
                  <div className="flex justify-between"><span>AudioWorklet</span><strong>{probe.hasAudioWorklet ? '可用' : '降级'}</strong></div>
                  <div className="flex justify-between"><span>MediaRecorder</span><strong>{probe.hasMediaRecorder ? '可用' : '降级键盘'}</strong></div>
                  <div className="text-[11px] text-[var(--ink-3)] break-all pt-2 border-t border-[var(--border)]">{probe.userAgent}</div>
                </div>
              )}

              {s.modal.type === 'diag' && (
                <div>
                  <pre className="bg-[#18181B] text-[#E4E4E7] p-3 rounded-xl text-[11px] max-h-[240px] overflow-y-auto whitespace-pre-wrap">
                    {JSON.stringify({ role: s.role, view: s.activeView, book: s.bookMode, online: s.online, traces: s.traces.slice(0, 8) }, null, 2)}
                  </pre>
                  <button
                    type="button"
                    onClick={() => {
                      navigator.clipboard?.writeText(JSON.stringify({ role: s.role, traces: s.traces.slice(0, 8) })).catch(() => {});
                      s.showToast('已复制', 'ok');
                    }}
                    className="w-full min-h-[46px] rounded-[13px] bg-[var(--role-accent)] text-white font-bold mt-2.5"
                  >
                    复制
                  </button>
                </div>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
