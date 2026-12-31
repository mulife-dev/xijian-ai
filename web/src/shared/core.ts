export type RoleKey =
  | 'store-owner'
  | 'buyer'
  | 'retail-sales'
  | 'warehouse-keeper'
  | 'finance-auditor'
  | 'readonly-auditor'
  | 'observation-ops';

export type ViewKey =
  | 'inbound'
  | 'lookup'
  | 'sales'
  | 'buyer_po'
  | 'warehouse_ops'
  | 'finance'
  | 'audit_ledger'
  | 'ops';

export interface RoleProfile {
  key: RoleKey;
  label: string;
  shortDesc: string;
  accent: string;
  soft: string;
  defaultView: ViewKey;
  tabs: ViewKey[];
  tabLabels: Partial<Record<ViewKey, string>>;
  canSeeCost: boolean;
  canSeeWholesale: boolean;
  canWrite: boolean;
  micLabel: string;
  actions: string[];
  loginUser: string;
}

export const ROLE_ORDER: RoleKey[] = [
  'store-owner',
  'buyer',
  'retail-sales',
  'warehouse-keeper',
  'finance-auditor',
  'readonly-auditor',
  'observation-ops',
];

export const ROLE_PROFILES: Record<RoleKey, RoleProfile> = {
  'store-owner': {
    key: 'store-owner',
    label: '店主',
    shortDesc: '全部功能',
    accent: '#D94E2A',
    soft: '#FEF0EC',
    defaultView: 'inbound',
    tabs: ['inbound', 'lookup', 'sales', 'finance'],
    tabLabels: { inbound: '入库', lookup: '找款', sales: '开单', finance: '财务' },
    canSeeCost: true,
    canSeeWholesale: true,
    canWrite: true,
    micLabel: '说话',
    actions: [
      'inbound.allocate', 'purchase.confirm', 'purchase.patch_price', 'sku.change_barcode', 'style.manage',
      'sales.confirm', 'sales.park', 'shipment.dispatch',
      'after_sales.apply', 'after_sales.inspect', 'after_sales.close',
      'payment.confirm', 'payment.reverse', 'ledger.audit', 'obs.read',
    ],
    loginUser: 'owner',
  },
  buyer: {
    key: 'buyer',
    label: '买手',
    shortDesc: '采购·补价',
    accent: '#4338CA',
    soft: '#EEF2FF',
    defaultView: 'buyer_po',
    tabs: ['buyer_po', 'lookup'],
    tabLabels: { buyer_po: '采购补价', lookup: '找款' },
    canSeeCost: true,
    canSeeWholesale: true,
    canWrite: true,
    micLabel: '说话',
    actions: ['purchase.confirm', 'purchase.patch_price', 'sku.change_barcode', 'style.manage'],
    loginUser: 'buyer',
  },
  'retail-sales': {
    key: 'retail-sales',
    label: '零售销售',
    shortDesc: '开单占货',
    accent: '#0F766E',
    soft: '#ECFDF5',
    defaultView: 'sales',
    tabs: ['sales', 'lookup'],
    tabLabels: { sales: '开单', lookup: '找款' },
    canSeeCost: false,
    canSeeWholesale: false,
    canWrite: true,
    micLabel: '说开单',
    actions: ['sales.confirm', 'sales.park', 'after_sales.apply'],
    loginUser: 'sales',
  },
  'warehouse-keeper': {
    key: 'warehouse-keeper',
    label: '仓库',
    shortDesc: '入库·发货',
    accent: '#B45309',
    soft: '#FFFBEB',
    defaultView: 'inbound',
    tabs: ['inbound', 'warehouse_ops', 'lookup'],
    tabLabels: { inbound: '入库', warehouse_ops: '发货验货', lookup: '找款' },
    canSeeCost: false,
    canSeeWholesale: false,
    canWrite: true,
    micLabel: '说入库',
    actions: ['inbound.allocate', 'shipment.dispatch', 'after_sales.inspect', 'ledger.audit'],
    loginUser: 'warehouse',
  },
  'finance-auditor': {
    key: 'finance-auditor',
    label: '财务',
    shortDesc: '收付·结单',
    accent: '#7E22CE',
    soft: '#FAF5FF',
    defaultView: 'finance',
    tabs: ['finance', 'buyer_po'],
    tabLabels: { finance: '收付', buyer_po: '补价结单' },
    canSeeCost: true,
    canSeeWholesale: true,
    canWrite: true,
    micLabel: '说记账',
    actions: ['payment.confirm', 'payment.reverse', 'purchase.patch_price', 'after_sales.close', 'ledger.audit'],
    loginUser: 'finance',
  },
  'readonly-auditor': {
    key: 'readonly-auditor',
    label: '只读审计',
    shortDesc: '仅查看',
    accent: '#475569',
    soft: '#F1F5F9',
    defaultView: 'lookup',
    tabs: ['lookup', 'audit_ledger'],
    tabLabels: { lookup: '找款', audit_ledger: '台账' },
    canSeeCost: false,
    canSeeWholesale: false,
    canWrite: false,
    micLabel: '仅查账',
    actions: [],
    loginUser: 'auditor',
  },
  'observation-ops': {
    key: 'observation-ops',
    label: '运行观察',
    shortDesc: '日志待办',
    accent: '#0E7490',
    soft: '#ECFEFF',
    defaultView: 'ops',
    tabs: ['ops'],
    tabLabels: { ops: '观察' },
    canSeeCost: false,
    canSeeWholesale: false,
    canWrite: false,
    micLabel: '只读',
    actions: ['obs.read'],
    loginUser: 'ops',
  },
};

export function getRoleProfile(role: string): RoleProfile {
  return ROLE_PROFILES[role as RoleKey] ?? ROLE_PROFILES['readonly-auditor'];
}

export function canPerformAction(role: string, actionKey: string): boolean {
  if (role === 'terminal-ingestor') return false;
  return getRoleProfile(role).actions.includes(actionKey);
}

export function formatCents(cents: number): string {
  const n = Math.trunc(Number(cents) || 0);
  const neg = n < 0;
  const abs = Math.abs(n);
  const yuan = String(Math.floor(abs / 100)).replace(/\B(?=(\d{3})+(?!\d))/g, ',');
  const fen = String(abs % 100).padStart(2, '0');
  return `${neg ? '-' : ''}¥${yuan}.${fen}`;
}

export function parseYuanToCents(input: string): number | null {
  const s = String(input ?? '').trim().replace(/[¥￥,\s元块]/g, '');
  if (!s) return null;
  const m = s.match(/^(-)?(\d+)(?:\.(\d{1,2}))?$/);
  if (!m) return null;
  const sign = m[1] ? -1 : 1;
  return sign * (parseInt(m[2], 10) * 100 + parseInt((m[3] || '').padEnd(2, '0'), 10));
}

export interface DraftSnapshot {
  draftRev: number;
  deltas: Record<string, number>;
  unallocated: Record<string, number>;
}

export interface InboundDraft {
  draftId: string;
  draftRev: number;
  spuId: string;
  color: string;
  poRef: string;
  deltas: Record<string, number>;
  unallocated: Record<string, number>;
  fsm: string;
  confirmToken: string;
  undoStack: DraftSnapshot[];
  redoStack: DraftSnapshot[];
}

export interface DraftPatchOp {
  op: string;
  spu_id?: string;
  color?: string;
  size_system?: string;
  size_raw?: string;
  qty?: number;
  delta?: number;
  qty_delta?: number;
  line_id?: string;
  target_view?: string;
  field?: string;
  prompt?: string;
  options?: Array<{ label: string }>;
  channel?: string;
  amount_cents?: number;
  ref_order_id?: string;
}

export function applyDraftPatchWithFence(
  draft: InboundDraft,
  patchMsg: { draftId: string; baseRev: number; ops: DraftPatchOp[] },
): { applied: boolean; reason: string; draft: InboundDraft } {
  if (patchMsg.draftId !== draft.draftId) {
    return { applied: false, reason: 'STALE_DRAFT_ID', draft };
  }
  if (patchMsg.baseRev < draft.draftRev) {
    return { applied: false, reason: 'STALE_BASE_REV', draft };
  }
  const snap: DraftSnapshot = {
    draftRev: draft.draftRev,
    deltas: { ...draft.deltas },
    unallocated: { ...draft.unallocated },
  };
  const deltas = { ...draft.deltas };
  const unallocated = { ...draft.unallocated };
  let mutated = false;
  for (const op of patchMsg.ops) {
    const key = `${op.color ?? draft.color}|${op.size_system ?? 'alpha'}|${op.size_raw ?? ''}`;
    if (op.op === 'SET_SKU_QTY' && op.qty !== undefined) {
      deltas[key] = Math.max(0, Math.trunc(op.qty));
      mutated = true;
    } else if (op.op === 'DELTA_SKU_QTY' && op.delta !== undefined) {
      deltas[key] = Math.max(0, Math.trunc((deltas[key] ?? 0) + op.delta));
      mutated = true;
    } else if (op.op === 'SET_UNALLOCATED_QTY' && op.qty_delta !== undefined) {
      const c = op.color ?? draft.color;
      const v = Math.max(0, Math.trunc((unallocated[c] ?? 0) + op.qty_delta));
      if (v === 0) delete unallocated[c];
      else unallocated[c] = v;
      mutated = true;
    } else if (op.op === 'REMOVE_LINE' && op.line_id) {
      delete deltas[op.line_id];
      mutated = true;
    }
  }
  if (!mutated) return { applied: false, reason: 'NOOP', draft };
  const undoStack = [...(draft.undoStack ?? []), snap].slice(-10);
  return {
    applied: true,
    reason: 'OK',
    draft: {
      ...draft,
      deltas,
      unallocated,
      draftRev: draft.draftRev + 1,
      confirmToken: '',
      fsm: draft.fsm === 'AWAITING_CONFIRM' || draft.fsm === 'PREVIEW_VALIDATING' ? 'DRAFT_EDITING' : draft.fsm,
      undoStack,
      redoStack: [],
    },
  };
}

export function undoInboundDraft(draft: InboundDraft): { ok: boolean; draft: InboundDraft } {
  if (!draft.undoStack.length) return { ok: false, draft };
  const undoStack = draft.undoStack.slice(0, -1);
  const prev = draft.undoStack[draft.undoStack.length - 1];
  const redoStack = [
    ...draft.redoStack,
    { draftRev: draft.draftRev, deltas: { ...draft.deltas }, unallocated: { ...draft.unallocated } },
  ].slice(-10);
  return {
    ok: true,
    draft: {
      ...draft,
      deltas: { ...prev.deltas },
      unallocated: { ...prev.unallocated },
      draftRev: draft.draftRev + 1,
      confirmToken: '',
      fsm: 'DRAFT_EDITING',
      undoStack,
      redoStack,
    },
  };
}

export function redoInboundDraft(draft: InboundDraft): { ok: boolean; draft: InboundDraft } {
  if (!draft.redoStack.length) return { ok: false, draft };
  const redoStack = draft.redoStack.slice(0, -1);
  const nxt = draft.redoStack[draft.redoStack.length - 1];
  const undoStack = [
    ...draft.undoStack,
    { draftRev: draft.draftRev, deltas: { ...draft.deltas }, unallocated: { ...draft.unallocated } },
  ].slice(-10);
  return {
    ok: true,
    draft: {
      ...draft,
      deltas: { ...nxt.deltas },
      unallocated: { ...nxt.unallocated },
      draftRev: draft.draftRev + 1,
      confirmToken: '',
      fsm: 'DRAFT_EDITING',
      undoStack,
      redoStack,
    },
  };
}

export const ROLE_UTTERANCES: Record<RoleKey, Array<[string, string, boolean]>> = {
  'store-owner': [
    ['M 再加 2 件', '加数', false],
    ['XL 改为 1', '改数', false],
    ['进两件黑的', '待分码', false],
    ['180 块 3 件', '问歧义', false],
    ['给王姐开单', '开单', false],
    ['昨天那单今天支付宝付了300', '记收款', false],
  ],
  buyer: [
    ['查库存', '找款', false],
    ['180 块 3 件', '问歧义', false],
    ['M 再加 2 件', '测越权', true],
    ['给王姐开单', '测越权', true],
  ],
  'retail-sales': [
    ['给王姐开单', '开单', false],
    ['查库存', '找款', false],
    ['确认入库', '测越权', true],
    ['昨天那单今天支付宝付了300', '测越权', true],
  ],
  'warehouse-keeper': [
    ['M 再加 2 件', '加数', false],
    ['XL 改为 1', '改数', false],
    ['进两件黑的', '待分码', false],
    ['不是 M 是 L 加 2 件', '纠偏', false],
    ['去发货', '发货', false],
    ['给王姐开单', '测越权', true],
  ],
  'finance-auditor': [
    ['昨天那单今天支付宝付了300', '记收款', false],
    ['去采购', '补价', false],
    ['M 再加 2 件', '测越权', true],
    ['给王姐开单', '测越权', true],
  ],
  'readonly-auditor': [
    ['查库存', '查库', false],
    ['M 再加 2 件', '测越权', true],
    ['确认入库', '测越权', true],
  ],
  'observation-ops': [
    ['查库存', '测越权', true],
    ['M 再加 2 件', '测越权', true],
  ],
};
