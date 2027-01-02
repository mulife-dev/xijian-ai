import React, { useState } from 'react';
import { canPerformAction, formatCents, getRoleProfile } from '../shared/core';
import { useAppStore } from '../shared/store';
import { GarmentSvg } from './GarmentSvg';

export interface RoleViewsProps {
  catalog: any[];
  matrixCells: any[];
  parties: any[];
  pos: any[];
  pendingPrices: any[];
  shipments: any[];
  afterSales: any[];
  vouchers: any[];
  history: any[];
  auditResult: any | null;
  opsOverview: any | null;
  lookupResult: any | null;
  selectedPartyId: string | null;
  salesItems: any[];
  onRefresh: () => void;
  onPatchDelta: (key: string, op: 'SET_SKU_QTY' | 'DELTA_SKU_QTY', val: number) => void;
  onAllocUnalloc: (color: string, sys: string, sizeRaw: string) => void;
  onUndo: () => void;
  onRedo: () => void;
  onSwitchSpu: () => void;
  onChangeColor: (color: string) => void;
  onChangePoRef: (po: string) => void;
  onOpenInboundConfirm: () => void;
  onPhotoSearch: (hint: 'similar') => void;
  onClearLookup: () => void;
  onPickFoundForInbound: (spuId: string) => void;
  onPickFoundForSales: (spuId: string) => void;
  onSalesQty: (idx: number, step: number) => void;
  onCommitSales: (dispatchNow: boolean) => void;
  onParkSales: () => void;
  onSubmitAfterSales: (type: string) => void;
  onConfirmPO: (no: string) => void;
  onPatchPrice: (key: string, yuan: string) => void;
  onChangeBarcode: (spuId: string, barcode: string) => void;
  onPackShipment: (no: string) => void;
  onDispatchShipment: (no: string) => void;
  onInspectAS: (asNo: string, good: boolean) => void;
  onCloseAS: (asNo: string) => void;
  onRunAudit: () => void;
  onConfirmVoucher: (channel: string, amountCents: number, ref: string) => void;
  onReverseVoucher: (no: string) => void;
}

const COLOR_HEX: Record<string, string> = {
  '黑色': '#18181B',
  '米白': '#F3EEE3',
  '藏青': '#1E3A5F',
  '焦糖': '#B57448',
  '雾霾蓝': '#6F8BA4',
};

export const InboundView: React.FC<RoleViewsProps> = (p) => {
  const role = useAppStore((s) => s.role);
  const draft = useAppStore((s) => s.draft);
  const openModal = useAppStore((s) => s.openModal);
  const profile = getRoleProfile(role);
  const showWrite = canPerformAction(role, 'inbound.allocate');

  const st = p.catalog.find((x) => x.id === draft.spuId) ?? p.catalog[0];
  if (!st) {
    return (
      <div className="bg-white border border-[var(--border)] rounded-2xl p-8 text-center text-[var(--ink-3)]">
        暂无款式档案
      </div>
    );
  }

  const sizes: Array<{ sizeSystem: string; sizeRaw: string; isNew?: boolean }> = st.sizes ?? [];
  const colors: string[] = st.colors ?? ['黑色'];
  const getCell = (sz: { sizeSystem: string; sizeRaw: string; isNew?: boolean }) =>
    p.matrixCells.find(
      (c) => c.color === draft.color && c.sizeSystem === sz.sizeSystem && c.sizeRaw === sz.sizeRaw,
    ) ?? { onHandGood: 0, purchaseInTransit: 0, negativeDebtQty: 0, isNewSku: sz.isNew };

  const sum = Object.values(draft.deltas).reduce((a, b) => a + (b || 0), 0);
  const unalloc = draft.unallocated?.[draft.color] ?? 0;
  const colCount = Math.max(1, sizes.length);
  const gridTemplateColumns = `52px repeat(${colCount}, minmax(78px, 1fr))`;

  return (
    <div className="flex flex-col gap-3 lg:grid lg:grid-cols-[340px_1fr] lg:gap-5 lg:items-start">
      {/* Left: Garment identity card */}
      <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm lg:sticky lg:top-0">
        <div className="flex gap-3.5 items-center">
          <button
            type="button"
            onClick={() => openModal('zoom', '款式大图', true)}
            className="w-[84px] h-[104px] rounded-xl overflow-hidden bg-[#F4F2ED] border border-[var(--border)] shrink-0 hover:border-[var(--border-strong)] transition"
          >
            <GarmentSvg spuId={st.id} />
          </button>
          <div className="flex-1 min-w-0">
            <div className="text-[16px] font-extrabold leading-snug">{st.name}</div>
            <div className="text-[12.5px] text-[var(--ink-3)] mt-1 truncate">
              {st.tag} · {st.supplier}
            </div>
            <div className="flex items-center justify-between gap-2 mt-3">
              {profile.canSeeCost && st.costPriceCents ? (
                <span className="inline-flex items-center px-2.5 py-0.5 rounded-full text-[11.5px] font-bold bg-[var(--amber-soft)] text-[#92400E] num">
                  进价 {formatCents(st.costPriceCents)}
                </span>
              ) : (
                <span className="text-[12px] text-[var(--ink-3)]">零售款</span>
              )}
              <button
                type="button"
                onClick={p.onSwitchSpu}
                className="text-[12.5px] font-bold text-[var(--role-accent)] hover:underline px-1 py-1 shrink-0"
              >
                {p.catalog.length > 1 ? '换款' : '刷新'}
              </button>
            </div>
          </div>
        </div>
        <div className="mt-3.5 pt-3 border-t border-[var(--border)] flex items-center justify-between text-[12.5px] text-[var(--ink-3)]">
          <span>关联采购</span>
          <select
            value={draft.poRef}
            disabled={!showWrite}
            onChange={(e) => p.onChangePoRef(e.target.value)}
            className="bg-transparent font-bold text-[var(--ink-2)] text-right outline-none disabled:opacity-60"
          >
            {p.pos.filter((po) => po.status === 'confirmed' || po.status === 'draft').map((po) => (
              <option key={po.no} value={po.no}>{po.no}（{po.status === 'confirmed' ? '已订' : '草稿'}）</option>
            ))}
            <option value="NEW_PO">无采购单（现采）</option>
          </select>
        </div>
        <div className="mt-3 pt-3 border-t border-[var(--border)] hidden lg:flex items-center justify-between text-[12.5px]">
          <span className="text-[var(--ink-3)]">当前合计</span>
          <strong className="text-[15px] text-[var(--role-accent)] num">+{sum} 件</strong>
        </div>
      </div>

      {/* Right: Color selector & 3-row incremental matrix */}
      <div className="flex flex-col gap-3 min-w-0">
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
          <div className="flex items-center justify-between gap-2 mb-3.5 flex-wrap">
            <div className="flex gap-1.5 flex-wrap">
              {colors.map((c) => (
                <button
                  key={c}
                  type="button"
                  onClick={() => p.onChangeColor(c)}
                  className={`min-h-[32px] px-3 rounded-full text-[12.5px] font-bold inline-flex items-center gap-1.5 transition ${
                    draft.color === c ? 'bg-[var(--ink)] text-white' : 'bg-[var(--bg)] text-[var(--ink-2)] hover:bg-[#ECEAE4]'
                  }`}
                >
                  <span
                    className="w-2.5 h-2.5 rounded-full border border-black/20"
                    style={{ background: COLOR_HEX[c] ?? '#71717A' }}
                  />
                  {c}
                </button>
              ))}
            </div>
            <div className="flex gap-3">
              {showWrite && draft.undoStack.length > 0 && (
                <button type="button" onClick={p.onUndo} className="text-[12.5px] font-semibold text-[var(--ink-2)] hover:text-[var(--ink)]">
                  撤销
                </button>
              )}
              {showWrite && draft.redoStack.length > 0 && (
                <button type="button" onClick={p.onRedo} className="text-[12.5px] font-semibold text-[var(--ink-2)] hover:text-[var(--ink)]">
                  重做
                </button>
              )}
            </div>
          </div>

          <div className="overflow-x-auto pb-1">
            <div className="matrix-grid" style={{ gridTemplateColumns }}>
              {/* Header Row */}
              <div />
              {sizes.map((sz) => (
                <div
                  key={`h-${sz.sizeSystem}-${sz.sizeRaw}`}
                  data-testid="size-header"
                  className="text-center text-[13px] font-extrabold text-[var(--ink-2)] pb-1 whitespace-nowrap"
                >
                  {sz.sizeRaw.replace('EU ', '')}
                  {st.mixedSize && (
                    <small className="block text-[10px] font-semibold text-[var(--ink-3)]">
                      {sz.sizeSystem === 'eu' ? '欧码' : '国标'}
                    </small>
                  )}
                </div>
              ))}

              {/* Row 1: Original On-Hand */}
              <div className="text-[12px] font-bold text-[var(--ink-3)] flex items-center">原存</div>
              {sizes.map((sz) => {
                const c = getCell(sz);
                return (
                  <div
                    key={`o-${sz.sizeSystem}-${sz.sizeRaw}`}
                    className={`min-h-[42px] rounded-[10px] flex flex-col items-center justify-center text-[14px] font-bold num ${
                      c.isNewSku ? 'bg-[var(--blue-soft)] text-[var(--blue)]' : 'bg-[var(--card-soft)] text-[var(--ink-2)]'
                    }`}
                  >
                    {c.onHandGood}
                    {c.isNewSku ? (
                      <small className="text-[9.5px] font-semibold">新码</small>
                    ) : c.negativeDebtQty > 0 ? (
                      <small className="text-[9.5px] font-semibold text-[var(--rose)]">欠{c.negativeDebtQty}</small>
                    ) : c.purchaseInTransit > 0 ? (
                      <small className="text-[9.5px] font-semibold text-[var(--ink-3)]">途{c.purchaseInTransit}</small>
                    ) : null}
                  </div>
                );
              })}

              {/* Row 2: Current Delta */}
              <div className="text-[12px] font-bold text-[var(--role-accent)] flex items-center">本次</div>
              {sizes.map((sz) => {
                const dk = `${draft.color}|${sz.sizeSystem}|${sz.sizeRaw}`;
                const val = draft.deltas[dk] ?? 0;
                return (
                  <div
                    key={`d-${dk}`}
                    className={`min-h-[44px] rounded-[10px] border flex items-center justify-between px-1 gap-0.5 ${
                      val > 0
                        ? 'border-[var(--role-accent)] bg-[var(--role-soft)]'
                        : 'border-[var(--border-strong)] bg-white'
                    }`}
                  >
                    <button
                      type="button"
                      disabled={!showWrite}
                      aria-label={`${sz.sizeRaw} 减一`}
                      onClick={() => p.onPatchDelta(dk, 'DELTA_SKU_QTY', -1)}
                      className="w-7 h-9 rounded-md text-[16px] font-bold text-[var(--ink-2)] hover:bg-black/5 shrink-0 disabled:opacity-40"
                    >
                      −
                    </button>
                    <input
                      type="number"
                      min={0}
                      disabled={!showWrite}
                      aria-label={`${sz.sizeRaw} 数量`}
                      value={val}
                      onChange={(e) => p.onPatchDelta(dk, 'SET_SKU_QTY', Math.max(0, parseInt(e.target.value, 10) || 0))}
                      className="min-w-[26px] flex-1 w-full text-center text-[14.5px] font-extrabold bg-transparent outline-none num"
                    />
                    <button
                      type="button"
                      disabled={!showWrite}
                      aria-label={`${sz.sizeRaw} 加一`}
                      onClick={() => p.onPatchDelta(dk, 'DELTA_SKU_QTY', 1)}
                      className="w-7 h-9 rounded-md text-[16px] font-bold text-[var(--ink-2)] hover:bg-black/5 shrink-0 disabled:opacity-40"
                    >
                      +
                    </button>
                  </div>
                );
              })}

              {/* Row 3: Projected Stock */}
              <div className="text-[12px] font-bold text-[var(--green)] flex items-center">后计</div>
              {sizes.map((sz) => {
                const dk = `${draft.color}|${sz.sizeSystem}|${sz.sizeRaw}`;
                const val = draft.deltas[dk] ?? 0;
                const proj = getCell(sz).onHandGood + val;
                return (
                  <div
                    key={`p-${dk}`}
                    className={`min-h-[38px] rounded-[10px] flex items-center justify-center text-[14px] font-extrabold num ${
                      val > 0 ? 'bg-[var(--green-soft)] text-[var(--green)]' : 'text-[var(--ink-2)] bg-[var(--card-soft)]'
                    }`}
                  >
                    {proj}
                  </div>
                );
              })}
            </div>
          </div>

          {unalloc > 0 && (
            <div className="mt-3.5 p-3 rounded-xl bg-[var(--amber-soft)] text-[#92400E] text-[12.5px]">
              <strong>{draft.color} 待分码 {unalloc} 件</strong>，点尺码归进去：
              <div className="flex gap-1.5 flex-wrap mt-2">
                {sizes.map((sz) => (
                  <button
                    key={`u-${sz.sizeRaw}`}
                    type="button"
                    onClick={() => p.onAllocUnalloc(draft.color, sz.sizeSystem, sz.sizeRaw)}
                    className="min-h-[32px] px-3 rounded-full bg-white border border-amber-500 text-[12px] font-bold hover:bg-amber-50"
                  >
                    {sz.sizeRaw} +1
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>

        {showWrite && (
          <div className="flex justify-end">
            <button
              type="button"
              disabled={sum === 0}
              onClick={p.onOpenInboundConfirm}
              className="w-full lg:w-auto lg:min-w-[240px] min-h-[46px] px-6 rounded-[13px] bg-[var(--role-accent)] text-white text-[14.5px] font-bold disabled:opacity-40 hover:opacity-95 transition shadow-sm"
            >
              {sum > 0 ? `核对入库（共 ${sum} 件）` : '点格子或说话录入数量'}
            </button>
          </div>
        )}
      </div>
    </div>
  );
};

export const LookupView: React.FC<RoleViewsProps> = (p) => {
  const role = useAppStore((s) => s.role);
  const profile = getRoleProfile(role);
  const [q, setQ] = useState('');

  const filtered = p.catalog.filter((st) => {
    const kw = q.trim();
    return !kw || st.name.includes(kw) || (st.aliases ?? []).join(',').includes(kw);
  });

  return (
    <div className="flex flex-col gap-4">
      <div className="flex gap-2.5">
        <input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="搜款名或别名"
          className="flex-1 min-h-[44px] border border-[var(--border)] rounded-xl px-3.5 bg-white outline-none text-[14px] focus:border-[var(--role-accent)]"
        />
        <button
          type="button"
          onClick={() => p.onPhotoSearch('similar')}
          className="min-h-[44px] px-4 rounded-xl bg-[var(--role-accent)] text-white text-[13px] font-bold shrink-0 hover:opacity-95 transition"
        >
          拍照找款
        </button>
      </div>

      {p.lookupResult?.mode === 'compare' && (
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
          <div className="flex items-center justify-between mb-3">
            <span className="text-[14.5px] font-extrabold">这两件很像，请选一件</span>
            <button type="button" onClick={p.onClearLookup} className="text-[12.5px] font-semibold text-[var(--ink-3)]">
              收起
            </button>
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            {(p.lookupResult.candidates ?? []).map((c: any) => (
              <div key={c.style.id} className="border border-[var(--border)] rounded-xl p-3 bg-[var(--card-soft)] flex flex-col gap-2">
                <div className="h-[130px] rounded-lg overflow-hidden bg-white border border-[var(--border)]">
                  <GarmentSvg spuId={c.style.id} />
                </div>
                <div className="text-[13.5px] font-extrabold">{c.style.name}</div>
                <div className="text-[12px] font-bold text-[var(--role-accent)]">{c.diff}</div>
                <div className="text-[11.5px] text-[var(--ink-3)]">{c.style.supply}</div>
                {canPerformAction(role, 'inbound.allocate') ? (
                  <button type="button" onClick={() => p.onPickFoundForInbound(c.style.id)} className="min-h-[36px] rounded-lg bg-[var(--role-accent)] text-white text-[12.5px] font-bold">
                    就这件
                  </button>
                ) : canPerformAction(role, 'sales.confirm') ? (
                  <button type="button" onClick={() => p.onPickFoundForSales(c.style.id)} className="min-h-[36px] rounded-lg bg-[var(--role-accent)] text-white text-[12.5px] font-bold">
                    就这件
                  </button>
                ) : (
                  <span className="text-center text-[11.5px] py-1.5 rounded-full bg-[var(--bg)] text-[var(--ink-2)] font-bold">查看</span>
                )}
              </div>
            ))}
          </div>
        </div>
      )}

      {p.lookupResult?.mode === 'uncertain' && (
        <div className="px-4 py-3 rounded-xl bg-[var(--amber-soft)] text-[#92400E] text-[13px] font-semibold flex items-center justify-between">
          <span>这张图没看准，补拍领口或细节再试试</span>
          <button type="button" onClick={p.onClearLookup} className="font-bold underline ml-3">知道了</button>
        </div>
      )}

      {p.lookupResult?.mode === 'cold_start' && (
        <div className="px-4 py-3 rounded-xl bg-[var(--blue-soft)] text-[var(--blue)] text-[13px] font-semibold flex items-center justify-between">
          <span>图库暂无款图，已切为文字筛选</span>
          <button type="button" onClick={p.onClearLookup} className="font-bold underline ml-3">知道了</button>
        </div>
      )}

      <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
        <div className="flex items-center justify-between mb-3">
          <span className="text-[14.5px] font-extrabold">款式列表</span>
          <span className="text-[12px] text-[var(--ink-3)]">{filtered.length} 款</span>
        </div>
        {filtered.length === 0 ? (
          <div className="text-center py-8 text-[var(--ink-3)] text-[13px]">没有找到匹配款式</div>
        ) : (
          <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">
            {filtered.map((st) => (
              <div key={st.id} className="flex gap-3 items-center p-3 border border-[var(--border)] rounded-xl bg-[var(--card-soft)]">
                <div className="w-[56px] h-[68px] rounded-lg overflow-hidden bg-[#F4F2ED] border border-[var(--border)] shrink-0">
                  <GarmentSvg spuId={st.id} />
                </div>
                <div className="flex-1 min-w-0">
                  <div className="text-[14px] font-bold truncate">{st.name}</div>
                  <div className="text-[12px] text-[var(--ink-3)] mt-0.5 num">
                    售价 {formatCents(st.retailPriceCents)}
                    {profile.canSeeCost && st.costPriceCents ? ` · 进 ${formatCents(st.costPriceCents)}` : ''}
                  </div>
                </div>
                {canPerformAction(role, 'inbound.allocate') ? (
                  <button type="button" onClick={() => p.onPickFoundForInbound(st.id)} className="min-h-[34px] px-3 rounded-lg bg-white border border-[var(--border-strong)] text-[var(--ink-2)] text-[12px] font-bold shrink-0">
                    入库
                  </button>
                ) : canPerformAction(role, 'sales.confirm') ? (
                  <button type="button" onClick={() => p.onPickFoundForSales(st.id)} className="min-h-[34px] px-3 rounded-lg bg-white border border-[var(--border-strong)] text-[var(--ink-2)] text-[12px] font-bold shrink-0">
                    开单
                  </button>
                ) : null}
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
};

export const SalesView: React.FC<RoleViewsProps> = (p) => {
  const role = useAppStore((s) => s.role);
  const openModal = useAppStore((s) => s.openModal);
  const profile = getRoleProfile(role);
  const canDispatch = canPerformAction(role, 'shipment.dispatch');
  const [sub, setSub] = useState<'order' | 'after'>('order');
  const [afterType, setAfterType] = useState('exchange');
  const [warnOpen, setWarnOpen] = useState(true);

  const party = p.parties.find((x) => x.id === p.selectedPartyId);
  const firstStyle = p.catalog.find((x) => x.id === p.salesItems[0]?.spuId) ?? p.catalog[0];
  const retailUnit = firstStyle?.retailPriceCents || 29900;
  const wholesaleUnit = firstStyle?.wholesalePriceCents || retailUnit;
  const unit = !profile.canSeeWholesale || !party || party.priceTier === 'retail' ? retailUnit : wholesaleUnit;
  const net = p.salesItems.reduce((a, it) => a + it.qty * unit, 0);
  const latestSalesNo = p.history.find((h) => h.kind === '销售' || h.kind === '占货')?.no || '';

  const getAvail = (it: any) => {
    const c = p.matrixCells.find((m) => m.spuId === it.spuId && m.color === it.color && m.sizeSystem === it.sizeSystem && m.sizeRaw === it.sizeRaw);
    return c ? c.availableQty : 0;
  };

  return (
    <div>
      <div className="flex gap-2 mb-3.5">
        <button type="button" onClick={() => setSub('order')} className={`min-h-[34px] px-4 rounded-full text-[12.5px] font-bold border ${sub === 'order' ? 'bg-[var(--ink)] text-white border-[var(--ink)]' : 'bg-white text-[var(--ink-2)] border-[var(--border)]'}`}>
          开单
        </button>
        <button type="button" onClick={() => setSub('after')} className={`min-h-[34px] px-4 rounded-full text-[12.5px] font-bold border ${sub === 'after' ? 'bg-[var(--ink)] text-white border-[var(--ink)]' : 'bg-white text-[var(--ink-2)] border-[var(--border)]'}`}>
          退换
        </button>
      </div>

      {sub === 'after' ? (
        <div className="bg-white border border-[var(--border)] rounded-2xl p-5 shadow-sm max-w-[520px]">
          <div className="flex items-center justify-between mb-3.5">
            <span className="text-[15px] font-extrabold">退换申请</span>
            <span className="text-[12px] text-[var(--ink-3)]">{latestSalesNo ? `原单 ${latestSalesNo}` : '暂无原销售单'}</span>
          </div>
          <div className="flex gap-2 mb-4">
            {[
              ['return_goods', '退货'],
              ['exchange', '换货'],
              ['refund_only_allowance', '仅退款'],
            ].map(([k, l]) => (
              <button
                key={k}
                type="button"
                onClick={() => setAfterType(k)}
                className={`min-h-[34px] px-4 rounded-full text-[12.5px] font-bold ${afterType === k ? 'bg-[var(--ink)] text-white' : 'bg-[var(--bg)] text-[var(--ink-2)]'}`}
              >
                {l}
              </button>
            ))}
          </div>
          <button type="button" onClick={() => p.onSubmitAfterSales(afterType)} className="w-full min-h-[46px] rounded-[13px] bg-[var(--role-accent)] text-white text-[14.5px] font-bold">
            提交申请
          </button>
          <div className="text-[11.5px] text-[var(--ink-3)] text-center mt-2.5">提交后由仓库验货、财务结单</div>
        </div>
      ) : (
        <div className="flex flex-col gap-3 lg:grid lg:grid-cols-[1fr_360px] lg:gap-5 lg:items-start">
          <div className="flex flex-col gap-3">
            <button
              type="button"
              onClick={() => openModal('party', '选择客户', false)}
              className="w-full flex items-center justify-between px-4 py-3.5 bg-white border border-[var(--border)] rounded-2xl text-left hover:border-[var(--border-strong)] transition shadow-sm"
            >
              {party ? (
                <div>
                  <div className="font-extrabold text-[15px]">{party.name}</div>
                  <div className="text-[12px] text-[var(--ink-3)] mt-0.5">尾号 {party.tail}{profile.canSeeWholesale && party.priceTier !== 'retail' ? ' · 批发' : ''}</div>
                </div>
              ) : (
                <span className="font-bold text-[var(--ink-2)]">点击选择客户</span>
              )}
              <span className="text-[12.5px] font-bold text-[var(--role-accent)]">{party ? '换人' : '防重名 ▾'}</span>
            </button>

            {party?.openOrder && warnOpen && (
              <div className="px-3.5 py-2.5 rounded-xl bg-[var(--amber-soft)] text-[#92400E] text-[12.5px] font-semibold flex items-center justify-between">
                <span>这位客人已有{party.openOrder}</span>
                <button type="button" onClick={() => setWarnOpen(false)} className="font-bold ml-2">知道了</button>
              </div>
            )}

            <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
              <div className="text-[14px] font-extrabold mb-2">开单明细</div>
              {p.salesItems.length === 0 ? (
                <div className="text-center py-6 text-[var(--ink-3)] text-[13px]">暂无开单商品</div>
              ) : (
                p.salesItems.map((it, idx) => {
                  const av = getAvail(it);
                  return (
                    <div key={idx} className="flex items-center justify-between gap-2 py-3 border-b border-[var(--border)] last:border-b-0">
                      <div className="flex-1 min-w-0">
                        <div className="font-bold text-[14px]">{it.name} · {it.color} {it.sizeRaw}</div>
                        <div className="text-[12px] text-[var(--ink-3)] mt-0.5 num">
                          {formatCents(unit)} · 余{' '}
                          <span className={it.qty > av ? 'text-[var(--rose)] font-bold' : 'text-[var(--green)] font-bold'}>
                            {av}
                          </span>
                        </div>
                      </div>
                      <div className="flex items-center gap-2">
                        <button type="button" onClick={() => p.onSalesQty(idx, -1)} className="w-8 h-8 rounded-lg border border-[var(--border-strong)] font-bold hover:bg-[var(--bg)]">−</button>
                        <strong className="w-6 text-center num text-[14.5px]">{it.qty}</strong>
                        <button type="button" onClick={() => p.onSalesQty(idx, 1)} className="w-8 h-8 rounded-lg border border-[var(--border-strong)] font-bold hover:bg-[var(--bg)]">+</button>
                      </div>
                    </div>
                  );
                })
              )}
            </div>
          </div>

          <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm lg:sticky lg:top-0">
            <div className="flex justify-between items-center text-[13.5px] text-[var(--ink-2)] mb-2">
              <span>商品件数</span>
              <strong className="num">{p.salesItems.reduce((a, it) => a + it.qty, 0)} 件</strong>
            </div>
            <div className="flex justify-between items-center pt-2.5 mb-4 border-t border-[var(--border)] text-[16px]">
              <span className="text-[var(--ink-2)] font-semibold">合计金额</span>
              <strong className="text-[var(--role-accent)] text-[20px] num">{formatCents(net)}</strong>
            </div>
            {canDispatch ? (
              <div className="grid grid-cols-2 gap-2.5">
                <button type="button" onClick={() => p.onCommitSales(false)} className="min-h-[46px] rounded-[13px] border border-[var(--border-strong)] bg-white font-bold hover:bg-[var(--bg)]">
                  仅占货
                </button>
                <button type="button" onClick={() => p.onCommitSales(true)} className="min-h-[46px] rounded-[13px] bg-[var(--role-accent)] text-white font-bold hover:opacity-95">
                  开单并出库
                </button>
              </div>
            ) : (
              <div>
                <button type="button" onClick={() => p.onCommitSales(false)} className="w-full min-h-[46px] rounded-[13px] bg-[var(--role-accent)] text-white font-bold hover:opacity-95">
                  确认开单（占货）
                </button>
                <div className="text-center mt-2.5">
                  <button type="button" onClick={p.onParkSales} className="text-[12.5px] font-semibold text-[var(--ink-3)] hover:text-[var(--ink-2)]">先挂单</button>
                </div>
                <div className="text-[11.5px] text-[var(--ink-3)] text-center mt-1.5">确认后通知仓库发货</div>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
};

export const BuyerView: React.FC<RoleViewsProps> = (p) => {
  const role = useAppStore((s) => s.role);
  const [yuanMap, setYuanMap] = useState<Record<string, string>>({});
  const [barcode, setBarcode] = useState(p.catalog[0]?.barcode ?? '00123456');

  return (
    <div className="grid grid-cols-1 md:grid-cols-2 gap-4 items-start">
      {canPerformAction(role, 'purchase.confirm') && (
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
          <div className="text-[14.5px] font-extrabold mb-2.5">待确认采购单</div>
          {p.pos.length === 0 ? (
            <div className="text-center py-6 text-[var(--ink-3)] text-[13px]">暂无待确认采购单</div>
          ) : (
            p.pos.map((po) => (
              <div key={po.no} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
                <div>
                  <div className="font-bold">{po.no} · {po.supplier}</div>
                  <div className="text-[12px] text-[var(--ink-3)] num">{po.qty} 件 · {formatCents(po.pricedCents)}</div>
                </div>
                {po.status === 'draft' ? (
                  <button type="button" onClick={() => p.onConfirmPO(po.no)} className="min-h-[34px] px-3.5 rounded-lg bg-[var(--role-accent)] text-white text-[12px] font-bold">
                    确认
                  </button>
                ) : (
                  <span className="px-2.5 py-0.5 rounded-full text-[11px] font-bold bg-[var(--green-soft)] text-[#065F46]">已在途</span>
                )}
              </div>
            ))
          )}
        </div>
      )}

      {canPerformAction(role, 'purchase.patch_price') && (
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
          <div className="text-[14.5px] font-extrabold mb-2.5">待补进价</div>
          {p.pendingPrices.length === 0 ? (
            <div className="text-center py-6 text-[var(--ink-3)] text-[13px]">暂无待补进价明细</div>
          ) : (
            p.pendingPrices.map((l) => (
              <div key={l.key} className="flex items-center justify-between gap-2 py-2.5 border-b border-[var(--border)] last:border-b-0 flex-wrap">
                <div>
                  <div className="font-bold">{l.style}</div>
                  <div className="text-[12px] text-[var(--ink-3)]">{l.qty} 件{l.unitPriceCents ? ` · 已补 ${formatCents(l.unitPriceCents)}` : ''}</div>
                </div>
                {l.status === 'pending' ? (
                  <div className="flex gap-1.5">
                    <input
                      value={yuanMap[l.key] ?? '126'}
                      onChange={(e) => setYuanMap({ ...yuanMap, [l.key]: e.target.value })}
                      className="w-[82px] min-h-[34px] px-2 border border-[var(--border-strong)] rounded-lg text-[13px] num"
                    />
                    <button type="button" onClick={() => p.onPatchPrice(l.key, yuanMap[l.key] ?? '126')} className="min-h-[34px] px-3 rounded-lg bg-[var(--role-accent)] text-white text-[12px] font-bold">
                      确认
                    </button>
                  </div>
                ) : (
                  <span className="px-2.5 py-0.5 rounded-full text-[11px] font-bold bg-[var(--green-soft)] text-[#065F46]">已完成</span>
                )}
              </div>
            ))
          )}
        </div>
      )}

      {canPerformAction(role, 'sku.change_barcode') && (
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
          <div className="flex items-center justify-between mb-2.5">
            <span className="text-[14.5px] font-extrabold">改条码</span>
            <span className="text-[12px] text-[var(--ink-3)] num">现用 {p.catalog[0]?.barcode || '未设置'}</span>
          </div>
          {p.catalog.length === 0 ? (
            <div className="text-center py-4 text-[var(--ink-3)] text-[13px]">暂无款式档案</div>
          ) : (
            <div className="flex gap-2">
              <input value={barcode} onChange={(e) => setBarcode(e.target.value)} className="flex-1 min-h-[40px] px-3 border border-[var(--border-strong)] rounded-xl num" />
              <button type="button" onClick={() => p.onChangeBarcode(p.catalog[0].id, barcode)} className="min-h-[40px] px-4 rounded-xl border border-[var(--border-strong)] bg-white text-[13px] font-bold hover:bg-[var(--bg)]">
                保存
              </button>
            </div>
          )}
        </div>
      )}

      {canPerformAction(role, 'after_sales.close') && (
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
          <div className="text-[14.5px] font-extrabold mb-2.5">待结退换</div>
          {p.afterSales.length === 0 ? (
            <div className="text-center py-6 text-[var(--ink-3)] text-[13px]">暂无待结退换单</div>
          ) : (
            p.afterSales.map((a) => (
              <div key={a.asNo} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
                <div>
                  <div className="font-bold">{a.asNo}</div>
                  <div className="text-[12px] text-[var(--ink-3)]">
                    {a.goodsStatus === 'closed' ? '已结单' : a.goodsStatus === 'inspected' ? '仓库已验货' : '等待仓库验货'}
                  </div>
                </div>
                {a.goodsStatus === 'closed' ? (
                  <span className="px-2.5 py-0.5 rounded-full text-[11px] font-bold bg-[var(--green-soft)] text-[#065F46]">已结</span>
                ) : (
                  <button
                    type="button"
                    disabled={a.goodsStatus !== 'inspected'}
                    onClick={() => p.onCloseAS(a.asNo)}
                    className="min-h-[34px] px-3.5 rounded-lg bg-[var(--role-accent)] text-white text-[12px] font-bold disabled:opacity-40"
                  >
                    结单
                  </button>
                )}
              </div>
            ))
          )}
        </div>
      )}
    </div>
  );
};

export const WarehouseOpsView: React.FC<RoleViewsProps> = (p) => (
  <div className="grid grid-cols-1 md:grid-cols-2 gap-4 items-start">
    <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
      <div className="text-[14.5px] font-extrabold mb-2.5">待发包裹</div>
      {p.shipments.length === 0 ? (
        <div className="text-center py-6 text-[var(--ink-3)] text-[13px]">暂无待发包裹</div>
      ) : (
        p.shipments.map((sh) => (
          <div key={sh.shpNo} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
            <div>
              <div className="font-bold">{sh.party}</div>
              <div className="text-[12px] text-[var(--ink-3)]">{sh.color} {sh.sizeRaw} × {sh.qty}</div>
            </div>
            {sh.status === 'picking' ? (
              <button type="button" onClick={() => p.onPackShipment(sh.shpNo)} className="min-h-[34px] px-3.5 rounded-lg border border-[var(--border-strong)] text-[12px] font-bold">打包</button>
            ) : sh.status === 'packed' ? (
              <button type="button" onClick={() => p.onDispatchShipment(sh.shpNo)} className="min-h-[34px] px-3.5 rounded-lg bg-[var(--role-accent)] text-white text-[12px] font-bold">发货</button>
            ) : (
              <span className="px-2.5 py-0.5 rounded-full text-[11px] font-bold bg-[var(--green-soft)] text-[#065F46]">已发</span>
            )}
          </div>
        ))
      )}
    </div>

    <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
      <div className="text-[14.5px] font-extrabold mb-2.5">退货待验</div>
      {p.afterSales.length === 0 ? (
        <div className="text-center py-6 text-[var(--ink-3)] text-[13px]">暂无待验退货</div>
      ) : (
        p.afterSales.map((a) => (
          <div key={a.asNo} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
            <div>
              <div className="font-bold">{a.asNo}</div>
              <div className="text-[12px] text-[var(--ink-3)]">{a.color} {a.sizeRaw} × {a.qty}</div>
            </div>
            {a.goodsStatus === 'requested' || a.goodsStatus === 'awaiting_return' ? (
              <div className="flex gap-1.5">
                <button type="button" onClick={() => p.onInspectAS(a.asNo, true)} className="min-h-[34px] px-3 rounded-lg bg-[var(--green)] text-white text-[12px] font-bold">良品</button>
                <button type="button" onClick={() => p.onInspectAS(a.asNo, false)} className="min-h-[34px] px-3 rounded-lg bg-[var(--rose-soft)] text-[var(--rose)] text-[12px] font-bold">残次</button>
              </div>
            ) : (
              <span className="px-2.5 py-0.5 rounded-full text-[11px] font-bold bg-[var(--green-soft)] text-[#065F46]">已验</span>
            )}
          </div>
        ))
      )}
    </div>

    <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm md:col-span-2">
      <div className="flex items-center justify-between mb-2.5">
        <span className="text-[14.5px] font-extrabold">账实巡检</span>
        <button type="button" onClick={p.onRunAudit} className="text-[12.5px] font-bold text-[var(--role-accent)] hover:underline">执行巡检</button>
      </div>
      {p.auditResult ? (
        <div className="grid grid-cols-2 md:grid-cols-4 gap-3 text-[13px]">
          <div className="bg-[var(--card-soft)] border border-[var(--border)] rounded-xl p-3 flex justify-between items-center"><span className="text-[var(--ink-2)]">负库存欠货</span><strong className={p.auditResult.negDebtCount ? 'text-[var(--rose)]' : 'text-[var(--green)]'}>{p.auditResult.negDebtCount} 项</strong></div>
          <div className="bg-[var(--card-soft)] border border-[var(--border)] rounded-xl p-3 flex justify-between items-center"><span className="text-[var(--ink-2)]">待补进价</span><strong>{p.auditResult.pendingPriceCount} 项</strong></div>
          <div className="bg-[var(--card-soft)] border border-[var(--border)] rounded-xl p-3 flex justify-between items-center"><span className="text-[var(--ink-2)]">未结收货批</span><strong>{p.auditResult.openBatchCount} 批</strong></div>
          <div className="bg-[var(--card-soft)] border border-[var(--border)] rounded-xl p-3 flex justify-between items-center"><span className="text-[var(--ink-2)]">待验售后</span><strong>{p.auditResult.pendingAsCount} 单</strong></div>
        </div>
      ) : (
        <div className="text-[12.5px] text-[var(--ink-3)]">点击右上角检查异常账目</div>
      )}
    </div>
  </div>
);

export const FinanceView: React.FC<RoleViewsProps> = (p) => {
  const role = useAppStore((s) => s.role);
  const [channel, setChannel] = useState('支付宝');
  const [yuan, setYuan] = useState('300');
  const [hasShot, setHasShot] = useState(false);
  const salesRefs = p.history.filter((h) => h.kind === '销售' || h.kind === '占货').map((h) => h.no);
  const [refNo, setRefNo] = useState('');
  const activeRef = refNo || salesRefs[0] || 'SO-1002';

  const ar = p.parties.reduce((a, x) => a + (x.arCents || 0), 0);
  const ap = p.parties.reduce((a, x) => a + (x.apCents || 0), 0);

  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-2 gap-3.5">
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm"><small className="text-[12px] text-[var(--ink-3)] font-semibold">应收合计</small><div className="text-[24px] font-extrabold text-[var(--green)] num mt-1">{formatCents(ar)}</div></div>
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm"><small className="text-[12px] text-[var(--ink-3)] font-semibold">应付合计</small><div className="text-[24px] font-extrabold text-[var(--rose)] num mt-1">{formatCents(ap)}</div></div>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 gap-4 items-start">
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
          <div className="flex items-center justify-between mb-3 gap-2">
            <span className="text-[14.5px] font-extrabold shrink-0">登记收款</span>
            {salesRefs.length > 0 ? (
              <select value={activeRef} onChange={(e) => setRefNo(e.target.value)} className="text-[12px] text-[var(--ink-2)] bg-transparent font-mono outline-none">
                {salesRefs.map((no) => <option key={no} value={no}>{no}</option>)}
              </select>
            ) : (
              <input value={refNo} onChange={(e) => setRefNo(e.target.value)} placeholder="关联单号" className="w-[140px] text-right text-[12px] border border-[var(--border)] rounded-lg px-2 py-1 font-mono" />
            )}
          </div>
          <div className="flex gap-2.5 mb-3">
            <select value={channel} onChange={(e) => setChannel(e.target.value)} className="border border-[var(--border-strong)] rounded-xl px-3 min-h-[40px] bg-white">
              <option>支付宝</option><option>微信</option><option>银行卡</option><option>现金</option>
            </select>
            <input value={yuan} onChange={(e) => setYuan(e.target.value)} className="flex-1 border border-[var(--border-strong)] rounded-xl px-3 min-h-[40px] num" placeholder="金额(元)" />
          </div>
          <div className="grid grid-cols-2 gap-2.5">
            <button type="button" onClick={() => setHasShot(!hasShot)} className="min-h-[40px] rounded-xl bg-[var(--bg)] text-[var(--ink-2)] text-[12.5px] font-bold">
              {hasShot ? '已附截图' : '附截图'}
            </button>
            <button
              type="button"
              onClick={() => p.onConfirmVoucher(channel, Math.max(0, Math.round(Number(yuan) * 100)), activeRef)}
              className="min-h-[40px] rounded-xl bg-[var(--green)] text-white text-[12.5px] font-bold"
            >
              确认收款
            </button>
          </div>
          {hasShot && <div className="text-[11.5px] text-[var(--ink-3)] text-center mt-2">截图仅留证，请核对到账后再点确认</div>}
        </div>

        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
          <div className="text-[14.5px] font-extrabold mb-2.5">收付记录</div>
          {p.vouchers.length === 0 ? (
            <div className="text-center py-6 text-[var(--ink-3)] text-[13px]">暂无收付凭证</div>
          ) : (
            p.vouchers.map((v) => (
              <div key={v.no} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
                <div>
                  <div className="font-bold">
                    {v.no}
                    {v.isReversal && <span className="ml-1.5 px-1.5 py-0.5 rounded-full text-[10px] bg-[var(--rose-soft)] text-[var(--rose)]">红冲</span>}
                    {!v.isReversal && v.status === 'reversed' && <span className="ml-1.5 px-1.5 py-0.5 rounded-full text-[10px] bg-[var(--amber-soft)] text-[#92400E]">已冲</span>}
                  </div>
                  <div className="text-[12px] text-[var(--ink-3)]">{v.ref} · {v.channel}</div>
                </div>
                <div className="text-right">
                  <div className={`font-extrabold num ${v.amountCents < 0 ? 'text-[var(--rose)]' : ''}`}>{formatCents(v.amountCents)}</div>
                  {!v.isReversal && v.status === 'confirmed' && canPerformAction(role, 'payment.reverse') && (
                    <button type="button" onClick={() => p.onReverseVoucher(v.no)} className="text-[11.5px] font-semibold text-[var(--rose)]">冲销</button>
                  )}
                </div>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
};

export const AuditLedgerView: React.FC<RoleViewsProps> = (p) => (
  <div className="grid grid-cols-1 md:grid-cols-2 gap-4 items-start">
    <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
      <div className="flex items-center justify-between mb-2.5">
        <span className="text-[14.5px] font-extrabold">过账记录</span>
        <span className="px-2.5 py-0.5 rounded-full text-[11px] font-bold bg-[var(--bg)] text-[var(--ink-2)]">只读</span>
      </div>
      {p.history.length === 0 ? (
        <div className="text-center py-6 text-[var(--ink-3)] text-[13px]">暂无过账记录</div>
      ) : (
        p.history.map((h) => (
          <div key={h.no} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
            <div>
              <div className="font-bold">{h.no} · {h.kind}</div>
              <div className="text-[12px] text-[var(--ink-3)]">{h.summary} · {h.time}</div>
            </div>
            <span className="px-2 py-0.5 rounded-full text-[10.5px] font-bold bg-[var(--green-soft)] text-[#065F46]">{h.status}</span>
          </div>
        ))
      )}
    </div>
    <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
      <div className="flex items-center justify-between mb-2.5">
        <span className="text-[14.5px] font-extrabold">收付凭证</span>
        <span className="px-2.5 py-0.5 rounded-full text-[11px] font-bold bg-[var(--bg)] text-[var(--ink-2)]">只读</span>
      </div>
      {p.vouchers.length === 0 ? (
        <div className="text-center py-6 text-[var(--ink-3)] text-[13px]">暂无收付凭证</div>
      ) : (
        p.vouchers.map((v) => (
          <div key={v.no} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
            <div><div className="font-bold">{v.no}</div><div className="text-[12px] text-[var(--ink-3)]">{v.ref} · {v.channel}</div></div>
            <span className="px-2 py-0.5 rounded-full text-[10.5px] font-bold bg-[var(--bg)] text-[var(--ink-2)]">{v.status === 'confirmed' ? '已确认' : '已冲'}</span>
          </div>
        ))
      )}
    </div>
  </div>
);

export const OpsView: React.FC<RoleViewsProps> = (p) => {
  const traces = useAppStore((s) => s.traces);
  const openModal = useAppStore((s) => s.openModal);
  const ov = p.opsOverview ?? { purchaseOrderCount: 0, historyCount: 0, shipmentCount: 0, voucherCount: 0, negDebtTodos: 0, openBatchTodos: 0, pendingAsTodos: 0 };

  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-2 md:grid-cols-4 gap-3.5">
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm"><small className="text-[12px] text-[var(--ink-3)] font-semibold">采购单</small><div className="text-[22px] font-extrabold num mt-1">{ov.purchaseOrderCount}</div></div>
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm"><small className="text-[12px] text-[var(--ink-3)] font-semibold">过账单</small><div className="text-[22px] font-extrabold num mt-1">{ov.historyCount}</div></div>
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm"><small className="text-[12px] text-[var(--ink-3)] font-semibold">待发包</small><div className="text-[22px] font-extrabold num mt-1">{ov.shipmentCount}</div></div>
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm"><small className="text-[12px] text-[var(--ink-3)] font-semibold">收付凭证</small><div className="text-[22px] font-extrabold num mt-1">{ov.voucherCount}</div></div>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 gap-4 items-start">
        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm space-y-2 text-[13.5px]">
          <div className="text-[14.5px] font-extrabold mb-1">系统待办</div>
          <div className="flex justify-between"><span className="text-[var(--ink-2)]">负库存欠货</span><strong className={ov.negDebtTodos ? 'text-[var(--rose)]' : 'text-[var(--green)]'}>{ov.negDebtTodos}</strong></div>
          <div className="flex justify-between"><span className="text-[var(--ink-2)]">待分款收货批</span><strong>{ov.openBatchTodos}</strong></div>
          <div className="flex justify-between"><span className="text-[var(--ink-2)]">待验售后单</span><strong>{ov.pendingAsTodos}</strong></div>
        </div>

        <div className="bg-white border border-[var(--border)] rounded-2xl p-4 shadow-sm">
          <div className="flex items-center justify-between mb-2">
            <span className="text-[14.5px] font-extrabold">近期日志</span>
            <button type="button" onClick={() => openModal('diag', '排障信息', false)} className="text-[12.5px] font-bold text-[var(--role-accent)]">导出</button>
          </div>
          {traces.length === 0 ? (
            <div className="text-center py-4 text-[var(--ink-3)] text-[12.5px]">暂无日志</div>
          ) : (
            traces.slice(0, 8).map((t, i) => (
              <div key={i} className="flex justify-between py-1.5 text-[12.5px] border-b border-[var(--border)] last:border-b-0">
                <span className="text-[var(--ink-3)] num">{t.time}</span>
                <strong className="font-mono text-[11.5px]">{t.tag}</strong>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
};
