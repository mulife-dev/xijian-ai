import { describe, expect, it } from 'vitest';
import { resolveAppBasePath } from '../shared/api';
import { verifyIdTokenNonce } from '../shared/sso';
import {
  ROLE_ORDER,
  ROLE_PROFILES,
  applyDraftPatchWithFence,
  canPerformAction,
  formatCents,
  parseYuanToCents,
  redoInboundDraft,
  undoInboundDraft,
  type InboundDraft,
} from '../shared/core';
import { useAppStore } from '../shared/store';

describe('xijian-ai frontend core', () => {
  it('handles integer cents strictly without float drift', () => {
    expect(parseYuanToCents('19.9')).toBe(1990);
    expect(parseYuanToCents('¥1,234.05')).toBe(123405);
    expect(formatCents(1990)).toBe('¥19.90');
    expect(formatCents(-30000)).toBe('-¥300.00');
  });

  it('matches all 7 ClearLedger account CAS roles and blocks terminal-ingestor', () => {
    expect(ROLE_ORDER.length).toBe(7);
    expect(canPerformAction('terminal-ingestor', 'inbound.allocate')).toBe(false);
    expect(ROLE_PROFILES['retail-sales'].canSeeCost).toBe(false);
    expect(ROLE_PROFILES['retail-sales'].canSeeWholesale).toBe(false);
    expect(canPerformAction('retail-sales', 'sales.confirm')).toBe(true);
    expect(canPerformAction('retail-sales', 'shipment.dispatch')).toBe(false);
    expect(canPerformAction('retail-sales', 'inbound.allocate')).toBe(false);
    expect(ROLE_PROFILES['readonly-auditor'].canWrite).toBe(false);
    expect(ROLE_PROFILES['observation-ops'].tabs).toEqual(['ops']);
  });

  it('enforces draft_rev fence, voids confirmToken, and caps undo/redo at 10 steps', () => {
    const base: InboundDraft = {
      draftId: 'D1',
      draftRev: 1,
      spuId: 'SPU-01',
      color: '黑色',
      poRef: 'PO-1001',
      deltas: {},
      unallocated: {},
      fsm: 'AWAITING_CONFIRM',
      confirmToken: 'ct-1',
      undoStack: [],
      redoStack: [],
    };
    expect(applyDraftPatchWithFence(base, { draftId: 'OTHER', baseRev: 1, ops: [] }).reason).toBe('STALE_DRAFT_ID');
    const a1 = applyDraftPatchWithFence(base, {
      draftId: 'D1',
      baseRev: 1,
      ops: [{ op: 'SET_SKU_QTY', color: '黑色', size_system: 'alpha', size_raw: 'M', qty: 2 }],
    });
    expect(a1.applied).toBe(true);
    expect(a1.draft.confirmToken).toBe('');
    expect(a1.draft.fsm).toBe('DRAFT_EDITING');
    expect(applyDraftPatchWithFence(a1.draft, { draftId: 'D1', baseRev: 1, ops: [] }).reason).toBe('STALE_BASE_REV');

    let cur = a1.draft;
    for (let i = 1; i <= 12; i++) {
      cur = applyDraftPatchWithFence(cur, {
        draftId: 'D1',
        baseRev: cur.draftRev,
        ops: [{ op: 'SET_SKU_QTY', color: '黑色', size_system: 'alpha', size_raw: 'M', qty: i }],
      }).draft;
    }
    expect(cur.undoStack.length).toBe(10);
    const u = undoInboundDraft(cur);
    expect(u.ok).toBe(true);
    expect(u.draft.deltas['黑色|alpha|M']).toBe(11);
    const r = redoInboundDraft(u.draft);
    expect(r.ok).toBe(true);
    expect(r.draft.deltas['黑色|alpha|M']).toBe(12);
  });

  it('resets modal seq, view stack cap, and role navigation properly', () => {
    const st = useAppStore.getState();
    st.setSession('tok', 'sales', 'retail-sales');
    expect(useAppStore.getState().activeView).toBe('sales');
    expect(useAppStore.getState().pushView('inbound')).toBe(false);
    expect(useAppStore.getState().pushView('lookup')).toBe(true);
    const seq1 = useAppStore.getState().reqSeq;
    st.openModal('more', '更多');
    expect(useAppStore.getState().reqSeq).toBe(seq1 + 1);
    st.closeModal();
    expect(useAppStore.getState().modal).toBeNull();
    expect(useAppStore.getState().reqSeq).toBe(seq1 + 2);
  });

  it('resolves sub-path Ingress base path accurately', () => {
    expect(resolveAppBasePath('/')).toBe('');
    expect(resolveAppBasePath('/inbound')).toBe('');
    expect(resolveAppBasePath('/xijian')).toBe('/xijian');
    expect(resolveAppBasePath('/xijian/inbound')).toBe('/xijian');
    expect(resolveAppBasePath('/xijian-other')).toBe('');
  });

  it('cycles dynamic stores and verifies id_token nonce', () => {
    const st = useAppStore.getState();
    st.setStores([
      {
        storeId: '1049002299000001',
        storeCode: 'STR-1',
        storeName: '春熙店',
        warehouseId: '1049002299000002',
        warehouseCode: 'WH-1',
        warehouseName: '春熙主仓',
        allowNegativeStock: false,
        isDefault: true,
      },
      {
        storeId: '1049002299000011',
        storeCode: 'STR-2',
        storeName: '荷花池',
        warehouseId: '1049002299000012',
        warehouseCode: 'WH-2',
        warehouseName: '荷花池仓',
        allowNegativeStock: true,
      },
    ]);
    expect(useAppStore.getState().storeId).toBe('1049002299000001');
    st.toggleStore();
    expect(useAppStore.getState().storeId).toBe('1049002299000011');
    expect(useAppStore.getState().allowNegativeStock).toBe(true);

    const payload = btoa(JSON.stringify({ nonce: 'n-abc-123' })).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
    const fakeJwt = `hdr.${payload}.sig`;
    expect(verifyIdTokenNonce(fakeJwt, 'n-abc-123')).toBe(true);
    expect(verifyIdTokenNonce(fakeJwt, 'wrong')).toBe(false);
    expect(verifyIdTokenNonce('bad', 'n-abc-123')).toBe(false);
  });
});
