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
  onPhotoSearch: (hint: 'similar' | 'blur') => void;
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
  const density = useAppStore((s) => s.density);
  const openModal = useAppStore((s) => s.openModal);
  const profile = getRoleProfile(role);
  const showWrite = canPerformAction(role, 'inbound.allocate');

  const st = p.catalog.find((x) => x.id === draft.spuId) ?? p.catalog[0];
  if (!st) return <div className="p-4 text-center text-[var(--ink-3)]">加载款式中…</div>;

  const sizes: Array<{ sizeSystem: string; sizeRaw: string; isNew?: boolean }> = st.sizes ?? [];
  const colors: string[] = st.colors ?? ['黑色'];
  const getCell = (sz: { sizeSystem: string; sizeRaw: string; isNew?: boolean }) =>
    p.matrixCells.find(
      (c) => c.color === draft.color && c.sizeSystem === sz.sizeSystem && c.sizeRaw === sz.sizeRaw,
    ) ?? { onHandGood: 0, purchaseInTransit: 0, negativeDebtQty: 0, isNewSku: sz.isNew };

  const sum = Object.values(draft.deltas).reduce((a, b) => a + (b || 0), 0);
  const unalloc = draft.unallocated?.[draft.color] ?? 0;

  return (
    <div>
      <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm mb-3">
        <div className="flex gap-3 items-center">
          <button
            type="button"
            onClick={() => openModal('zoom', '款式大图', true)}
            className="w-[72px] h-[88px] rounded-xl overflow-hidden bg-[#F4F2ED] border border-[var(--border)] shrink-0"
          >
            <GarmentSvg spuId={st.id} />
          </button>
          <div className="flex-1 min-w-0">
            <div className="text-[15.5px] font-extrabold leading-tight">{st.name}</div>
            <div className="text-[12px] text-[var(--ink-3)] mt-1 truncate">
              {st.tag} · {st.supplier}
            </div>
            <div className="flex items-center justify-between mt-2.5">
              {profile.canSeeCost && st.costPriceCents ? (
                <span className="inline-flex items-center px-2 py-0.5 rounded-full text-[11px] font-bold bg-[var(--amber-soft)] text-[#92400E] num">
                  进价 {formatCents(st.costPriceCents)}
                </span>
              ) : (
                <span className="text-[11.5px] text-[var(--ink-3)]">零售款</span>
              )}
              <button
                type="button"
                onClick={p.onSwitchSpu}
                className="text-[12px] font-bold text-[var(--role-accent)] px-1 py-1"
              >
                {st.id === 'SPU-04' ? '切回黑裙' : '换款'}
              </button>
            </div>
          </div>
        </div>
        <div className="mt-2.5 pt-2.5 border-t border-[var(--border)] flex items-center justify-between text-[12px] text-[var(--ink-3)]">
          <span>关联采购</span>
          <select
            value={draft.poRef}
            disabled={!showWrite}
            onChange={(e) => p.onChangePoRef(e.target.value)}
            className="bg-transparent font-bold text-[var(--ink-2)] text-right outline-none"
          >
            <option value="PO-1001">PO-1001（已订）</option>
            <option value="NEW_PO">无采购单（现采）</option>
          </select>
        </div>
      </div>

      <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm mb-3">
        <div className="flex items-center justify-between gap-2 mb-3">
          <div className="flex gap-1.5 flex-wrap">
            {colors.map((c) => (
              <button
                key={c}
                type="button"
                onClick={() => p.onChangeColor(c)}
                className={`min-h-[30px] px-2.5 rounded-full text-[12px] font-bold inline-flex items-center gap-1.5 ${
                  draft.color === c ? 'bg-[var(--ink)] text-white' : 'bg-[var(--bg)] text-[var(--ink-2)]'
                }`}
              >
                <span
                  className="w-2 h-2 rounded-full border border-black/20"
                  style={{ background: COLOR_HEX[c] ?? '#71717A' }}
                />
                {c}
              </button>
            ))}
          </div>
          <div className="flex gap-2">
            {showWrite && draft.undoStack.length > 0 && (
              <button type="button" onClick={p.onUndo} className="text-[12px] font-semibold text-[var(--ink-3)]">
                撤销
              </button>
            )}
            {showWrite && draft.redoStack.length > 0 && (
              <button type="button" onClick={p.onRedo} className="text-[12px] font-semibold text-[var(--ink-3)]">
                重做
              </button>
            )}
          </div>
        </div>

        <div className="overflow-x-auto">
          <div className={`matrix-grid d-${density}`}>
            <div />
            {sizes.map((sz) => (
              <div key={`${sz.sizeSystem}-${sz.sizeRaw}`} className="text-center text-[12.5px] font-extrabold text-[var(--ink-2)] pb-1">
                {sz.sizeRaw.replace('EU ', '')}
                {st.mixedSize && (
                  <small className="block text-[9.5px] font-semibold text-[var(--ink-3)]">
                    {sz.sizeSystem === 'eu' ? '欧码' : '国标'}
                  </small>
                )}
              </div>
            ))}

            <div className="text-[11px] font-bold text-[var(--ink-3)] flex items-center">原存</div>
            {sizes.map((sz) => {
              const c = getCell(sz);
              return (
                <div
                  key={`o-${sz.sizeSystem}-${sz.sizeRaw}`}
                  className={`min-h-[38px] rounded-[10px] flex flex-col items-center justify-center text-[13px] font-bold num ${
                    c.isNewSku ? 'bg-[var(--blue-soft)] text-[var(--blue)]' : 'bg-[var(--card-soft)] text-[var(--ink-2)]'
                  }`}
                >
                  {c.onHandGood}
                  {c.isNewSku ? (
                    <small className="text-[9px] font-semibold">新码</small>
                  ) : c.negativeDebtQty > 0 ? (
                    <small className="text-[9px] font-semibold text-[var(--rose)]">欠{c.negativeDebtQty}</small>
                  ) : c.purchaseInTransit > 0 ? (
                    <small className="text-[9px] font-semibold text-[var(--ink-3)]">途{c.purchaseInTransit}</small>
                  ) : null}
                </div>
              );
            })}

            <div className="text-[11px] font-bold text-[var(--role-accent)] flex items-center">本次</div>
            {sizes.map((sz) => {
              const dk = `${draft.color}|${sz.sizeSystem}|${sz.sizeRaw}`;
              const val = draft.deltas[dk] ?? 0;
              return (
                <div
                  key={`d-${dk}`}
                  className={`min-h-[44px] rounded-[10px] border flex items-center justify-between px-0.5 ${
                    val > 0
                      ? 'border-[var(--role-accent)] bg-[var(--role-soft)]'
                      : 'border-[var(--border-strong)] bg-white'
                  }`}
                >
                  <button
                    type="button"
                    disabled={!showWrite}
                    onClick={() => p.onPatchDelta(dk, 'DELTA_SKU_QTY', -1)}
                    className="w-5 h-8 text-[14px] font-bold text-[var(--ink-2)]"
                  >
                    −
                  </button>
                  <input
                    type="number"
                    min={0}
                    disabled={!showWrite}
                    value={val}
                    onChange={(e) => p.onPatchDelta(dk, 'SET_SKU_QTY', Math.max(0, parseInt(e.target.value, 10) || 0))}
                    className="w-5 text-center text-[14px] font-extrabold bg-transparent outline-none num"
                  />
                  <button
                    type="button"
                    disabled={!showWrite}
                    onClick={() => p.onPatchDelta(dk, 'DELTA_SKU_QTY', 1)}
                    className="w-5 h-8 text-[14px] font-bold text-[var(--ink-2)]"
                  >
                    +
                  </button>
                </div>
              );
            })}

            <div className="text-[11px] font-bold text-[var(--green)] flex items-center">后计</div>
            {sizes.map((sz) => {
              const dk = `${draft.color}|${sz.sizeSystem}|${sz.sizeRaw}`;
              const val = draft.deltas[dk] ?? 0;
              const proj = getCell(sz).onHandGood + val;
              return (
                <div
                  key={`p-${dk}`}
                  className={`min-h-[36px] rounded-[10px] flex items-center justify-center text-[13.5px] font-extrabold num ${
                    val > 0 ? 'bg-[var(--green-soft)] text-[var(--green)]' : 'text-[var(--ink-2)]'
                  }`}
                >
                  {proj}
                </div>
              );
            })}
          </div>
        </div>

        {unalloc > 0 && (
          <div className="mt-3 p-2.5 rounded-xl bg-[var(--amber-soft)] text-[#92400E] text-[12px]">
            <strong>{draft.color} 待分码 {unalloc} 件</strong>，点尺码归进去：
            <div className="flex gap-1.5 flex-wrap mt-1.5">
              {sizes.map((sz) => (
                <button
                  key={`u-${sz.sizeRaw}`}
                  type="button"
                  onClick={() => p.onAllocUnalloc(draft.color, sz.sizeSystem, sz.sizeRaw)}
                  className="min-h-[30px] px-2.5 rounded-full bg-white border border-amber-500 text-[11.5px] font-bold"
                >
                  {sz.sizeRaw} +1
                </button>
              ))}
            </div>
          </div>
        )}
      </div>

      {showWrite && (
        <button
          type="button"
          disabled={sum === 0}
          onClick={p.onOpenInboundConfirm}
          className="w-full min-h-[46px] rounded-[13px] bg-[var(--role-accent)] text-white text-[14px] font-bold disabled:opacity-40"
        >
          {sum > 0 ? `核对入库（共 ${sum} 件）` : '点格子或说话录入数量'}
        </button>
      )}
    </div>
  );
};

export const LookupView: React.FC<RoleViewsProps> = (p) => {
  const role = useAppStore((s) => s.role);
  const emptyGallery = useAppStore((s) => s.emptyGallery);
  const profile = getRoleProfile(role);
  const [q, setQ] = useState('');

  const filtered = p.catalog.filter((st) => {
    const kw = q.trim();
    return !kw || st.name.includes(kw) || (st.aliases ?? []).join(',').includes(kw);
  });

  return (
    <div>
      {emptyGallery && (
        <div className="px-3 py-2 rounded-xl bg-[var(--amber-soft)] text-[#92400E] text-[12px] font-semibold mb-2.5">
          图库还没有款图，先按文字找款
        </div>
      )}
      <div className="flex gap-2 mb-3">
        <input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="搜款名或别名"
          className="flex-1 min-h-[42px] border border-[var(--border)] rounded-xl px-3 bg-white outline-none text-[13.5px]"
        />
        <button
          type="button"
          disabled={emptyGallery}
          onClick={() => p.onPhotoSearch('similar')}
          className="min-h-[42px] px-3.5 rounded-xl bg-[var(--role-accent)] text-white text-[12.5px] font-bold disabled:opacity-40"
        >
          拍照找款
        </button>
      </div>

      {p.lookupResult?.mode === 'compare' && !emptyGallery && (
        <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 mb-3 shadow-sm">
          <div className="flex items-center justify-between mb-2.5">
            <span className="text-[14px] font-extrabold">这两件很像，请选一件</span>
            <button type="button" onClick={p.onClearLookup} className="text-[12px] font-semibold text-[var(--ink-3)]">
              收起
            </button>
          </div>
          <div className="grid grid-cols-2 gap-2.5">
            {(p.lookupResult.candidates ?? []).map((c: any) => (
              <div key={c.style.id} className="border border-[var(--border)] rounded-xl p-2 bg-[var(--card-soft)] flex flex-col gap-1.5">
                <div className="h-[108px] rounded-lg overflow-hidden bg-white border border-[var(--border)]">
                  <GarmentSvg spuId={c.style.id} />
                </div>
                <div className="text-[12.5px] font-extrabold">{c.style.name}</div>
                <div className="text-[11px] font-bold text-[var(--role-accent)]">{c.diff}</div>
                <div className="text-[10.5px] text-[var(--ink-3)]">{c.style.supply}</div>
                {canPerformAction(role, 'inbound.allocate') ? (
                  <button type="button" onClick={() => p.onPickFoundForInbound(c.style.id)} className="min-h-[34px] rounded-lg bg-[var(--role-accent)] text-white text-[12px] font-bold">
                    就这件
                  </button>
                ) : canPerformAction(role, 'sales.confirm') ? (
                  <button type="button" onClick={() => p.onPickFoundForSales(c.style.id)} className="min-h-[34px] rounded-lg bg-[var(--role-accent)] text-white text-[12px] font-bold">
                    就这件
                  </button>
                ) : (
                  <span className="text-center text-[11px] py-1 rounded-full bg-[var(--bg)] text-[var(--ink-2)] font-bold">查看</span>
                )}
              </div>
            ))}
          </div>
        </div>
      )}

      {p.lookupResult?.mode === 'uncertain' && (
        <div className="px-3 py-2.5 rounded-xl bg-[var(--amber-soft)] text-[#92400E] text-[12px] font-semibold mb-3 flex items-center justify-between">
          <span>这张图没看准，补拍领口或细节再试试</span>
          <button type="button" onClick={p.onClearLookup} className="font-bold underline ml-2">好</button>
        </div>
      )}

      <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm">
        <div className="flex items-center justify-between mb-2">
          <span className="text-[14px] font-extrabold">款式列表</span>
          <span className="text-[11.5px] text-[var(--ink-3)]">{filtered.length} 款</span>
        </div>
        {filtered.length === 0 ? (
          <div className="text-center py-6 text-[var(--ink-3)] text-[12.5px]">没有找到匹配款式</div>
        ) : (
          filtered.map((st) => (
            <div key={st.id} className="flex gap-2.5 items-center py-2.5 border-b border-[var(--border)] last:border-b-0">
              <div className="w-[50px] h-[60px] rounded-lg overflow-hidden bg-[#F4F2ED] border border-[var(--border)] shrink-0">
                <GarmentSvg spuId={st.id} />
              </div>
              <div className="flex-1 min-w-0">
                <div className="text-[13.5px] font-bold truncate">{st.name}</div>
                <div className="text-[12px] text-[var(--ink-3)] mt-0.5 num">
                  售价 {formatCents(st.retailPriceCents)}
                  {profile.canSeeCost && st.costPriceCents ? ` · 进 ${formatCents(st.costPriceCents)}` : ''}
                </div>
              </div>
              {canPerformAction(role, 'inbound.allocate') ? (
                <button type="button" onClick={() => p.onPickFoundForInbound(st.id)} className="min-h-[34px] px-3 rounded-lg bg-[var(--bg)] text-[var(--ink-2)] text-[12px] font-bold">
                  入库
                </button>
              ) : canPerformAction(role, 'sales.confirm') ? (
                <button type="button" onClick={() => p.onPickFoundForSales(st.id)} className="min-h-[34px] px-3 rounded-lg bg-[var(--bg)] text-[var(--ink-2)] text-[12px] font-bold">
                  开单
                </button>
              ) : null}
            </div>
          ))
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
  const unit = !profile.canSeeWholesale || !party || party.priceTier === 'retail' ? 29900 : 16800;
  const net = p.salesItems.reduce((a, it) => a + it.qty * unit, 0);

  const getAvail = (it: any) => {
    const c = p.matrixCells.find((m) => m.spuId === it.spuId && m.color === it.color && m.sizeSystem === it.sizeSystem && m.sizeRaw === it.sizeRaw);
    return c ? c.availableQty : 0;
  };

  return (
    <div>
      <div className="flex gap-1.5 mb-3">
        <button type="button" onClick={() => setSub('order')} className={`min-h-[32px] px-3.5 rounded-full text-[12.5px] font-bold border ${sub === 'order' ? 'bg-[var(--ink)] text-white border-[var(--ink)]' : 'bg-white text-[var(--ink-2)] border-[var(--border)]'}`}>
          开单
        </button>
        <button type="button" onClick={() => setSub('after')} className={`min-h-[32px] px-3.5 rounded-full text-[12.5px] font-bold border ${sub === 'after' ? 'bg-[var(--ink)] text-white border-[var(--ink)]' : 'bg-white text-[var(--ink-2)] border-[var(--border)]'}`}>
          退换
        </button>
      </div>

      {sub === 'after' ? (
        <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm">
          <div className="flex items-center justify-between mb-3">
            <span className="text-[14px] font-extrabold">退换申请</span>
            <span className="text-[11.5px] text-[var(--ink-3)]">原单 SO-1002</span>
          </div>
          <div className="flex gap-2 mb-3">
            {[
              ['return_goods', '退货'],
              ['exchange', '换货'],
              ['refund_only_allowance', '仅退款'],
            ].map(([k, l]) => (
              <button
                key={k}
                type="button"
                onClick={() => setAfterType(k)}
                className={`min-h-[32px] px-3 rounded-full text-[12px] font-bold ${afterType === k ? 'bg-[var(--ink)] text-white' : 'bg-[var(--bg)] text-[var(--ink-2)]'}`}
              >
                {l}
              </button>
            ))}
          </div>
          <button type="button" onClick={() => p.onSubmitAfterSales(afterType)} className="w-full min-h-[46px] rounded-[13px] bg-[var(--role-accent)] text-white text-[14px] font-bold">
            提交申请
          </button>
          <div className="text-[11px] text-[var(--ink-3)] text-center mt-2">提交后由仓库验货、财务结单</div>
        </div>
      ) : (
        <>
          <button
            type="button"
            onClick={() => openModal('party', '选择客户', false)}
            className="w-full flex items-center justify-between px-3.5 py-3 bg-white border border-[var(--border)] rounded-2xl mb-3 text-left"
          >
            {party ? (
              <div>
                <div className="font-extrabold">{party.name}</div>
                <div className="text-[11.5px] text-[var(--ink-3)]">尾号 {party.tail}{profile.canSeeWholesale && party.priceTier !== 'retail' ? ' · 批发' : ''}</div>
              </div>
            ) : (
              <span className="font-bold text-[var(--ink-2)]">点击选择客户</span>
            )}
            <span className="text-[12px] font-bold text-[var(--role-accent)]">{party ? '换人' : '防重名 ▾'}</span>
          </button>

          {party?.openOrder && warnOpen && (
            <div className="px-3 py-2 rounded-xl bg-[var(--amber-soft)] text-[#92400E] text-[12px] font-semibold mb-2.5 flex items-center justify-between">
              <span>这位客人已有{party.openOrder}</span>
              <button type="button" onClick={() => setWarnOpen(false)} className="font-bold">知道了</button>
            </div>
          )}

          <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm mb-3">
            {p.salesItems.map((it, idx) => {
              const av = getAvail(it);
              return (
                <div key={idx} className="flex items-center justify-between gap-2 py-2.5 border-b border-[var(--border)] last:border-b-0">
                  <div className="flex-1 min-w-0">
                    <div className="font-bold text-[13.5px]">{it.name} · {it.color} {it.sizeRaw}</div>
                    <div className="text-[11.5px] text-[var(--ink-3)] num">
                      {formatCents(unit)} · 余{' '}
                      <span className={it.qty > av ? 'text-[var(--rose)] font-bold' : 'text-[var(--green)] font-bold'}>
                        {av}
                      </span>
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5">
                    <button type="button" onClick={() => p.onSalesQty(idx, -1)} className="w-7 h-7 rounded-lg border border-[var(--border)] font-bold">−</button>
                    <strong className="w-5 text-center num">{it.qty}</strong>
                    <button type="button" onClick={() => p.onSalesQty(idx, 1)} className="w-7 h-7 rounded-lg border border-[var(--border)] font-bold">+</button>
                  </div>
                </div>
              );
            })}
            <div className="flex justify-between items-center pt-2.5 mt-2 border-t border-[var(--border)] text-[15px]">
              <span className="text-[var(--ink-2)]">合计</span>
              <strong className="text-[var(--role-accent)] num">{formatCents(net)}</strong>
            </div>
          </div>

          {canDispatch ? (
            <div className="grid grid-cols-2 gap-2.5">
              <button type="button" onClick={() => p.onCommitSales(false)} className="min-h-[46px] rounded-[13px] border border-[var(--border-strong)] bg-white font-bold">
                仅占货
              </button>
              <button type="button" onClick={() => p.onCommitSales(true)} className="min-h-[46px] rounded-[13px] bg-[var(--role-accent)] text-white font-bold">
                开单并出库
              </button>
            </div>
          ) : (
            <div>
              <button type="button" onClick={() => p.onCommitSales(false)} className="w-full min-h-[46px] rounded-[13px] bg-[var(--role-accent)] text-white font-bold">
                确认开单（占货）
              </button>
              <div className="text-center mt-2">
                <button type="button" onClick={p.onParkSales} className="text-[12px] font-semibold text-[var(--ink-3)]">先挂单</button>
              </div>
              <div className="text-[11px] text-[var(--ink-3)] text-center mt-1.5">确认后通知仓库发货</div>
            </div>
          )}
        </>
      )}
    </div>
  );
};

export const BuyerView: React.FC<RoleViewsProps> = (p) => {
  const role = useAppStore((s) => s.role);
  const [yuanMap, setYuanMap] = useState<Record<string, string>>({});
  const [barcode, setBarcode] = useState(p.catalog[0]?.barcode ?? '00123456');

  return (
    <div>
      {canPerformAction(role, 'purchase.confirm') && (
        <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm mb-3">
          <div className="text-[14px] font-extrabold mb-2">待确认采购单</div>
          {p.pos.map((po) => (
            <div key={po.no} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
              <div>
                <div className="font-bold">{po.no} · {po.supplier}</div>
                <div className="text-[11.5px] text-[var(--ink-3)] num">{po.qty} 件 · {formatCents(po.pricedCents)}</div>
              </div>
              {po.status === 'draft' ? (
                <button type="button" onClick={() => p.onConfirmPO(po.no)} className="min-h-[34px] px-3 rounded-lg bg-[var(--role-accent)] text-white text-[12px] font-bold">
                  确认
                </button>
              ) : (
                <span className="px-2.5 py-0.5 rounded-full text-[11px] font-bold bg-[var(--green-soft)] text-[#065F46]">已在途</span>
              )}
            </div>
          ))}
        </div>
      )}

      {canPerformAction(role, 'purchase.patch_price') && (
        <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm mb-3">
          <div className="text-[14px] font-extrabold mb-2">待补进价</div>
          {p.pendingPrices.map((l) => (
            <div key={l.key} className="flex items-center justify-between gap-2 py-2.5 border-b border-[var(--border)] last:border-b-0 flex-wrap">
              <div>
                <div className="font-bold">{l.style}</div>
                <div className="text-[11.5px] text-[var(--ink-3)]">{l.qty} 件{l.unitPriceCents ? ` · 已补 ${formatCents(l.unitPriceCents)}` : ''}</div>
              </div>
              {l.status === 'pending' ? (
                <div className="flex gap-1.5">
                  <input
                    value={yuanMap[l.key] ?? '126'}
                    onChange={(e) => setYuanMap({ ...yuanMap, [l.key]: e.target.value })}
                    className="w-[76px] min-h-[34px] px-2 border border-[var(--border-strong)] rounded-lg text-[13px] num"
                  />
                  <button type="button" onClick={() => p.onPatchPrice(l.key, yuanMap[l.key] ?? '126')} className="min-h-[34px] px-3 rounded-lg bg-[var(--role-accent)] text-white text-[12px] font-bold">
                    确认
                  </button>
                </div>
              ) : (
                <span className="px-2.5 py-0.5 rounded-full text-[11px] font-bold bg-[var(--green-soft)] text-[#065F46]">已完成</span>
              )}
            </div>
          ))}
        </div>
      )}

      {canPerformAction(role, 'sku.change_barcode') && (
        <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm mb-3">
          <div className="flex items-center justify-between mb-2">
            <span className="text-[14px] font-extrabold">改条码</span>
            <span className="text-[11.5px] text-[var(--ink-3)] num">现用 {p.catalog[0]?.barcode ?? ''}</span>
          </div>
          <div className="flex gap-2">
            <input value={barcode} onChange={(e) => setBarcode(e.target.value)} className="flex-1 min-h-[38px] px-3 border border-[var(--border-strong)] rounded-xl num" />
            <button type="button" onClick={() => p.onChangeBarcode('SPU-01', barcode)} className="min-h-[38px] px-3.5 rounded-xl border border-[var(--border-strong)] bg-white text-[12.5px] font-bold">
              保存
            </button>
          </div>
        </div>
      )}

      {canPerformAction(role, 'after_sales.close') && (
        <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm">
          <div className="text-[14px] font-extrabold mb-2">待结退换</div>
          {p.afterSales.map((a) => (
            <div key={a.asNo} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
              <div>
                <div className="font-bold">{a.asNo}</div>
                <div className="text-[11.5px] text-[var(--ink-3)]">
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
                  className="min-h-[34px] px-3 rounded-lg bg-[var(--role-accent)] text-white text-[12px] font-bold disabled:opacity-40"
                >
                  结单
                </button>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
};

export const WarehouseOpsView: React.FC<RoleViewsProps> = (p) => (
  <div>
    <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm mb-3">
      <div className="text-[14px] font-extrabold mb-2">待发包裹</div>
      {p.shipments.map((sh) => (
        <div key={sh.shpNo} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
          <div>
            <div className="font-bold">{sh.party}</div>
            <div className="text-[11.5px] text-[var(--ink-3)]">{sh.color} {sh.sizeRaw} × {sh.qty}</div>
          </div>
          {sh.status === 'picking' ? (
            <button type="button" onClick={() => p.onPackShipment(sh.shpNo)} className="min-h-[34px] px-3 rounded-lg border border-[var(--border-strong)] text-[12px] font-bold">打包</button>
          ) : sh.status === 'packed' ? (
            <button type="button" onClick={() => p.onDispatchShipment(sh.shpNo)} className="min-h-[34px] px-3 rounded-lg bg-[var(--role-accent)] text-white text-[12px] font-bold">发货</button>
          ) : (
            <span className="px-2.5 py-0.5 rounded-full text-[11px] font-bold bg-[var(--green-soft)] text-[#065F46]">已发</span>
          )}
        </div>
      ))}
    </div>

    <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm mb-3">
      <div className="text-[14px] font-extrabold mb-2">退货待验</div>
      {p.afterSales.map((a) => (
        <div key={a.asNo} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
          <div>
            <div className="font-bold">{a.asNo}</div>
            <div className="text-[11.5px] text-[var(--ink-3)]">{a.color} {a.sizeRaw} × {a.qty}</div>
          </div>
          {a.goodsStatus === 'requested' || a.goodsStatus === 'awaiting_return' ? (
            <div className="flex gap-1.5">
              <button type="button" onClick={() => p.onInspectAS(a.asNo, true)} className="min-h-[34px] px-2.5 rounded-lg bg-[var(--green)] text-white text-[12px] font-bold">良品</button>
              <button type="button" onClick={() => p.onInspectAS(a.asNo, false)} className="min-h-[34px] px-2.5 rounded-lg bg-[var(--rose-soft)] text-[var(--rose)] text-[12px] font-bold">残次</button>
            </div>
          ) : (
            <span className="px-2.5 py-0.5 rounded-full text-[11px] font-bold bg-[var(--green-soft)] text-[#065F46]">已验</span>
          )}
        </div>
      ))}
    </div>

    <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm">
      <div className="flex items-center justify-between mb-2">
        <span className="text-[14px] font-extrabold">账实巡检</span>
        <button type="button" onClick={p.onRunAudit} className="text-[12px] font-bold text-[var(--role-accent)]">巡检</button>
      </div>
      {p.auditResult ? (
        <div className="space-y-1 text-[13px]">
          <div className="flex justify-between"><span className="text-[var(--ink-2)]">负库存欠货</span><strong className={p.auditResult.negDebtCount ? 'text-[var(--rose)]' : 'text-[var(--green)]'}>{p.auditResult.negDebtCount} 项</strong></div>
          <div className="flex justify-between"><span className="text-[var(--ink-2)]">待补进价</span><strong>{p.auditResult.pendingPriceCount} 项</strong></div>
          <div className="flex justify-between"><span className="text-[var(--ink-2)]">未结收货批</span><strong>{p.auditResult.openBatchCount} 批</strong></div>
          <div className="flex justify-between"><span className="text-[var(--ink-2)]">待验售后</span><strong>{p.auditResult.pendingAsCount} 单</strong></div>
        </div>
      ) : (
        <div className="text-[11.5px] text-[var(--ink-3)]">点右上角检查异常账目</div>
      )}
    </div>
  </div>
);

export const FinanceView: React.FC<RoleViewsProps> = (p) => {
  const role = useAppStore((s) => s.role);
  const [channel, setChannel] = useState('支付宝');
  const [yuan, setYuan] = useState('300');
  const [hasShot, setHasShot] = useState(false);

  const ar = p.parties.reduce((a, x) => a + (x.arCents || 0), 0);
  const ap = p.parties.reduce((a, x) => a + (x.apCents || 0), 0);

  return (
    <div>
      <div className="grid grid-cols-2 gap-2.5 mb-3">
        <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5"><small className="text-[11.5px] text-[var(--ink-3)] font-semibold">应收</small><div className="text-[20px] font-extrabold text-[var(--green)] num">{formatCents(ar)}</div></div>
        <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5"><small className="text-[11.5px] text-[var(--ink-3)] font-semibold">应付</small><div className="text-[20px] font-extrabold text-[var(--rose)] num">{formatCents(ap)}</div></div>
      </div>

      <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm mb-3">
        <div className="flex items-center justify-between mb-2">
          <span className="text-[14px] font-extrabold">登记收款</span>
          <span className="text-[11.5px] text-[var(--ink-3)]">SO-1002</span>
        </div>
        <div className="flex gap-2 mb-2.5">
          <select value={channel} onChange={(e) => setChannel(e.target.value)} className="border border-[var(--border-strong)] rounded-xl px-2.5 min-h-[38px] bg-white">
            <option>支付宝</option><option>微信</option><option>银行卡</option><option>现金</option>
          </select>
          <input value={yuan} onChange={(e) => setYuan(e.target.value)} className="flex-1 border border-[var(--border-strong)] rounded-xl px-3 min-h-[38px] num" placeholder="金额(元)" />
        </div>
        <div className="grid grid-cols-2 gap-2">
          <button type="button" onClick={() => setHasShot(!hasShot)} className="min-h-[36px] rounded-xl bg-[var(--bg)] text-[var(--ink-2)] text-[12px] font-bold">
            {hasShot ? '已附截图' : '附截图'}
          </button>
          <button
            type="button"
            onClick={() => p.onConfirmVoucher(channel, Math.max(0, Math.round(Number(yuan) * 100)), 'SO-1002')}
            className="min-h-[36px] rounded-xl bg-[var(--green)] text-white text-[12px] font-bold"
          >
            确认收款
          </button>
        </div>
        {hasShot && <div className="text-[11px] text-[var(--ink-3)] text-center mt-2">截图仅留证，请核对到账后再点确认</div>}
      </div>

      <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm">
        <div className="text-[14px] font-extrabold mb-2">收付记录</div>
        {p.vouchers.map((v) => (
          <div key={v.no} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
            <div>
              <div className="font-bold">
                {v.no}
                {v.isReversal && <span className="ml-1.5 px-1.5 py-0.5 rounded-full text-[10px] bg-[var(--rose-soft)] text-[var(--rose)]">红冲</span>}
                {!v.isReversal && v.status === 'reversed' && <span className="ml-1.5 px-1.5 py-0.5 rounded-full text-[10px] bg-[var(--amber-soft)] text-[#92400E]">已冲</span>}
              </div>
              <div className="text-[11.5px] text-[var(--ink-3)]">{v.ref} · {v.channel}</div>
            </div>
            <div className="text-right">
              <div className={`font-extrabold num ${v.amountCents < 0 ? 'text-[var(--rose)]' : ''}`}>{formatCents(v.amountCents)}</div>
              {!v.isReversal && v.status === 'confirmed' && canPerformAction(role, 'payment.reverse') && (
                <button type="button" onClick={() => p.onReverseVoucher(v.no)} className="text-[11px] font-semibold text-[var(--rose)]">冲销</button>
              )}
            </div>
          </div>
        ))}
      </div>
    </div>
  );
};

export const AuditLedgerView: React.FC<RoleViewsProps> = (p) => (
  <div>
    <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm mb-3">
      <div className="flex items-center justify-between mb-2">
        <span className="text-[14px] font-extrabold">过账记录</span>
        <span className="px-2 py-0.5 rounded-full text-[10.5px] font-bold bg-[var(--bg)] text-[var(--ink-2)]">只读</span>
      </div>
      {p.history.map((h) => (
        <div key={h.no} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
          <div>
            <div className="font-bold">{h.no} · {h.kind}</div>
            <div className="text-[11.5px] text-[var(--ink-3)]">{h.summary} · {h.time}</div>
          </div>
          <span className="px-2 py-0.5 rounded-full text-[10.5px] font-bold bg-[var(--green-soft)] text-[#065F46]">{h.status}</span>
        </div>
      ))}
    </div>
    <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm">
      <div className="flex items-center justify-between mb-2">
        <span className="text-[14px] font-extrabold">收付凭证</span>
        <span className="px-2 py-0.5 rounded-full text-[10.5px] font-bold bg-[var(--bg)] text-[var(--ink-2)]">只读</span>
      </div>
      {p.vouchers.map((v) => (
        <div key={v.no} className="flex items-center justify-between py-2.5 border-b border-[var(--border)] last:border-b-0">
          <div><div className="font-bold">{v.no}</div><div className="text-[11.5px] text-[var(--ink-3)]">{v.ref} · {v.channel}</div></div>
          <span className="px-2 py-0.5 rounded-full text-[10.5px] font-bold bg-[var(--bg)] text-[var(--ink-2)]">{v.status === 'confirmed' ? '已确认' : '已冲'}</span>
        </div>
      ))}
    </div>
  </div>
);

export const OpsView: React.FC<RoleViewsProps> = (p) => {
  const traces = useAppStore((s) => s.traces);
  const openModal = useAppStore((s) => s.openModal);
  const ov = p.opsOverview ?? { purchaseOrderCount: 0, historyCount: 0, shipmentCount: 0, voucherCount: 0, negDebtTodos: 0, openBatchTodos: 0, pendingAsTodos: 0 };

  return (
    <div>
      <div className="grid grid-cols-2 gap-2.5 mb-3">
        <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5"><small className="text-[11.5px] text-[var(--ink-3)] font-semibold">采购单</small><div className="text-[20px] font-extrabold num">{ov.purchaseOrderCount}</div></div>
        <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5"><small className="text-[11.5px] text-[var(--ink-3)] font-semibold">过账单</small><div className="text-[20px] font-extrabold num">{ov.historyCount}</div></div>
        <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5"><small className="text-[11.5px] text-[var(--ink-3)] font-semibold">待发包</small><div className="text-[20px] font-extrabold num">{ov.shipmentCount}</div></div>
        <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5"><small className="text-[11.5px] text-[var(--ink-3)] font-semibold">收付凭证</small><div className="text-[20px] font-extrabold num">{ov.voucherCount}</div></div>
      </div>

      <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm mb-3 space-y-1.5 text-[13px]">
        <div className="text-[14px] font-extrabold mb-1">系统待办</div>
        <div className="flex justify-between"><span className="text-[var(--ink-2)]">负库存欠货</span><strong className={ov.negDebtTodos ? 'text-[var(--rose)]' : 'text-[var(--green)]'}>{ov.negDebtTodos}</strong></div>
        <div className="flex justify-between"><span className="text-[var(--ink-2)]">待分款收货批</span><strong>{ov.openBatchTodos}</strong></div>
        <div className="flex justify-between"><span className="text-[var(--ink-2)]">待验售后单</span><strong>{ov.pendingAsTodos}</strong></div>
      </div>

      <div className="bg-white border border-[var(--border)] rounded-2xl p-3.5 shadow-sm">
        <div className="flex items-center justify-between mb-2">
          <span className="text-[14px] font-extrabold">近期日志</span>
          <button type="button" onClick={() => openModal('diag', '排障信息', false)} className="text-[12px] font-bold text-[var(--role-accent)]">导出</button>
        </div>
        {traces.slice(0, 6).map((t, i) => (
          <div key={i} className="flex justify-between py-1 text-[12px]">
            <span className="text-[var(--ink-3)] num">{t.time}</span>
            <strong className="font-mono text-[11px]">{t.tag}</strong>
          </div>
        ))}
      </div>
    </div>
  );
};
