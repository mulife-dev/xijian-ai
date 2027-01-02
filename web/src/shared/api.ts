import type { InboundDraft, DraftPatchOp } from './core';
import type { SSOClientConfig } from './sso';

export interface ApiContext {
  token: string;
  bookMode: 'prod' | 'demo';
  storeId: string;
  warehouseId: string;
}

export interface StoreOption {
  storeId: string;
  storeCode: string;
  storeName: string;
  warehouseId: string;
  warehouseCode: string;
  warehouseName: string;
  allowNegativeStock: boolean;
  isDefault?: boolean;
}

export class ApiError extends Error {
  status: number;
  businessCode: string;
  constructor(status: number, code: string, msg: string) {
    super(msg);
    this.status = status;
    this.businessCode = code;
  }
}

function makeTraceId(): string {
  return 'tr-' + Math.random().toString(16).slice(2, 10);
}

export function makeIdemKey(): string {
  return 'idem-' + Date.now().toString(36) + '-' + Math.random().toString(16).slice(2, 8);
}

export function resolveAppBasePath(pathname: string): string {
  if (pathname === '/xijian' || pathname.startsWith('/xijian/')) {
    return '/xijian';
  }
  return '';
}

export function appBasePath(): string {
  if (typeof window === 'undefined') return '';
  return resolveAppBasePath(window.location.pathname);
}

async function request<T>(
  ctx: ApiContext,
  method: string,
  path: string,
  body?: unknown,
  opts?: { idempotencyKey?: string },
): Promise<{ data: T; traceId: string }> {
  const traceId = makeTraceId();
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    'X-Client-App': 'xijian-ai',
    'X-Book-Mode': ctx.bookMode,
    'X-Store-Id': ctx.storeId,
    'X-Warehouse-Id': ctx.warehouseId,
    'X-Trace-Id': traceId,
  };
  if (ctx.token) headers.Authorization = `Bearer ${ctx.token}`;
  if (opts?.idempotencyKey) headers['X-Idempotency-Key'] = opts.idempotencyKey;

  // Send same-origin cookies so xijian-ai BFF can forward the platform runtime session
  // cookie to ClearLedger proxy endpoints. (/oauth/token stays strictly credentials: 'omit'.)
  const res = await fetch(`${appBasePath()}/api/xijian/v1${path}`, {
    method,
    headers,
    credentials: 'same-origin',
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  let json: any = {};
  if (text) {
    try {
      json = JSON.parse(text);
    } catch {
      json = { message: text };
    }
  }
  const respTrace = res.headers.get('X-Trace-Id') || traceId;
  if (!res.ok) {
    throw new ApiError(res.status, json.businessCode || 'ERR_HTTP', json.message || `请求失败 (${res.status})`);
  }
  return { data: json as T, traceId: respTrace };
}

export const api = {
  ssoConfig: () =>
    request<SSOClientConfig>(
      { token: '', bookMode: 'prod', storeId: '', warehouseId: '' },
      'GET',
      '/auth/sso-config',
    ),
  me: (ctx: ApiContext) =>
    request<{
      session: { username: string; displayName: string; role: string; tenantId?: string };
      ssoEnabled?: boolean;
      ledgerMode?: 'mock' | 'remote';
    }>(ctx, 'GET', '/auth/me'),
  stores: (ctx: ApiContext) =>
    request<{ items: StoreOption[]; ledgerMode?: 'mock' | 'remote'; ssoEnabled?: boolean }>(
      ctx,
      'GET',
      '/stores',
    ),
  login: (username: string, password: string) =>
    request<{ token: string; session: { username: string; displayName: string; role: string } }>(
      { token: '', bookMode: 'prod', storeId: 'S1', warehouseId: 'W1' },
      'POST',
      '/auth/login',
      { username, password },
    ),
  catalog: (ctx: ApiContext, q = '') =>
    request<{ items: any[] }>(ctx, 'GET', `/catalog${q ? `?q=${encodeURIComponent(q)}` : ''}`),
  photoLookup: (ctx: ApiContext, body: { sha256?: string; hint?: string; emptyGallery?: boolean }) =>
    request<any>(ctx, 'POST', '/lookup/photo', body),
  matrix: (ctx: ApiContext, spuId: string) =>
    request<{ cells: any[] }>(ctx, 'GET', `/inventory/matrix?spuId=${encodeURIComponent(spuId)}`),
  getActiveDraft: (ctx: ApiContext) =>
    request<InboundDraft>(ctx, 'GET', '/drafts/active'),
  putActiveDraft: (ctx: ApiContext, draft: InboundDraft) =>
    request<InboundDraft>(ctx, 'PUT', '/drafts/active', draft),
  patchDraft: (ctx: ApiContext, draftId: string, baseRev: number, ops: DraftPatchOp[]) =>
    request<{ applied: boolean; reason: string; draft: InboundDraft }>(ctx, 'POST', `/drafts/${draftId}/patch`, { draftId, baseRev, ops }),
  undoDraft: (ctx: ApiContext, draftId: string) =>
    request<{ ok: boolean; draft: InboundDraft }>(ctx, 'POST', `/drafts/${draftId}/undo`, {}),
  redoDraft: (ctx: ApiContext, draftId: string) =>
    request<{ ok: boolean; draft: InboundDraft }>(ctx, 'POST', `/drafts/${draftId}/redo`, {}),
  validatePreview: (ctx: ApiContext, draftId: string) =>
    request<{ totalQty: number; estimatedCents?: number; costStatus: string; confirmToken: string; lines: any[] }>(ctx, 'POST', `/drafts/${draftId}/validate-preview`, {}),
  commitInbound: (ctx: ApiContext, draftId: string, confirmToken: string, simulate409: boolean, idempotencyKey: string) =>
    request<{ result: { batchNo: string; totalQty: number }; draft: InboundDraft }>(
      ctx, 'POST', `/drafts/${draftId}/commit`, { confirmToken, simulate409 }, { idempotencyKey },
    ),
  parseNLU: (ctx: ApiContext, text: string, curView: string, context: { spuId: string; color: string }) =>
    request<{ allowed: boolean; parsed: { matchedRule: string; ops: DraftPatchOp[] } }>(ctx, 'POST', '/nlu/parse', { text, curView, context }),
  parties: (ctx: ApiContext) => request<{ items: any[] }>(ctx, 'GET', '/parties'),
  commitSales: (ctx: ApiContext, body: any) => request<any>(ctx, 'POST', '/sales/commit', body),
  listAfterSales: (ctx: ApiContext) => request<{ items: any[] }>(ctx, 'GET', '/after-sales'),
  createAfterSales: (ctx: ApiContext, body: any) => request<any>(ctx, 'POST', '/after-sales', body),
  inspectAfterSales: (ctx: ApiContext, asNo: string, good: boolean) => request<any>(ctx, 'POST', `/after-sales/${encodeURIComponent(asNo)}/inspect`, { good }),
  closeAfterSales: (ctx: ApiContext, asNo: string) => request<any>(ctx, 'POST', `/after-sales/${encodeURIComponent(asNo)}/close`, {}),
  listPO: (ctx: ApiContext) => request<{ items: any[] }>(ctx, 'GET', '/purchase-orders'),
  confirmPO: (ctx: ApiContext, no: string) => request<any>(ctx, 'POST', `/purchase-orders/${encodeURIComponent(no)}/confirm`, {}),
  pendingPrice: (ctx: ApiContext) => request<{ items: any[] }>(ctx, 'GET', '/purchase-lines/pending-price'),
  patchPrice: (ctx: ApiContext, key: string, yuan: string) => request<any>(ctx, 'POST', `/purchase-lines/${encodeURIComponent(key)}/patch-price`, { yuan }),
  changeBarcode: (ctx: ApiContext, spuId: string, barcode: string) => request<any>(ctx, 'POST', `/skus/${encodeURIComponent(spuId)}/barcode`, { barcode }),
  listShipments: (ctx: ApiContext) => request<{ items: any[] }>(ctx, 'GET', '/shipments'),
  packShipment: (ctx: ApiContext, no: string) => request<any>(ctx, 'POST', `/shipments/${encodeURIComponent(no)}/pack`, {}),
  dispatchShipment: (ctx: ApiContext, no: string) => request<any>(ctx, 'POST', `/shipments/${encodeURIComponent(no)}/dispatch`, {}),
  listVouchers: (ctx: ApiContext) => request<{ items: any[] }>(ctx, 'GET', '/vouchers'),
  confirmVoucher: (ctx: ApiContext, body: any) => request<any>(ctx, 'POST', '/vouchers/confirm', body),
  reverseVoucher: (ctx: ApiContext, no: string) => request<any>(ctx, 'POST', `/vouchers/${encodeURIComponent(no)}/reverse`, {}),
  auditHealth: (ctx: ApiContext) => request<any>(ctx, 'GET', '/audit/health'),
  opsOverview: (ctx: ApiContext) => request<any>(ctx, 'GET', '/ops/overview'),
  history: (ctx: ApiContext) => request<{ items: any[] }>(ctx, 'GET', '/history'),
  quota: (ctx: ApiContext) => request<Record<string, any>>(ctx, 'GET', '/quota'),
  simulateQuota: (ctx: ApiContext, body: { provider?: string; remainingPct?: number; trip429?: boolean }) =>
    request<Record<string, any>>(ctx, 'POST', '/quota/simulate', body),
  resetDemo: (ctx: ApiContext) => request<{ ok: boolean }>(ctx, 'POST', '/demo/reset', {}),
  traces: (ctx: ApiContext) => request<{ items: any[] }>(ctx, 'GET', '/traces'),
};
