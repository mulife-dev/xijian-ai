import Dexie, { type Table } from 'dexie';
import type { InboundDraft } from './core';

export interface LocalDraftRow {
  key: string; // `${bookMode}|${storeId}|${warehouseId}`
  draft: InboundDraft;
  synced: boolean;
  archived: boolean;
  updatedAt: number;
}

class XijianLocalDB extends Dexie {
  drafts!: Table<LocalDraftRow, string>;
  constructor() {
    super('xijian_ai_local_v1');
    this.version(1).stores({
      drafts: 'key, archived, updatedAt',
    });
  }
}

export const localDB = new XijianLocalDB();

export async function requestPersistentStorage(): Promise<boolean> {
  if (typeof navigator === 'undefined' || !navigator.storage?.persist) return false;
  try {
    return await navigator.storage.persist();
  } catch {
    return false;
  }
}

export async function saveLocalDraft(
  bookMode: 'prod' | 'demo',
  storeId: string,
  warehouseId: string,
  draft: InboundDraft,
  synced: boolean,
): Promise<void> {
  try {
    const key = `${bookMode}|${storeId}|${warehouseId}`;
    await localDB.drafts.put({ key, draft, synced, archived: false, updatedAt: Date.now() });
  } catch {
    // Ignore storage errors in restricted iframe or privacy browsing modes.
  }
}

export async function archiveOldLocalDrafts(maxAgeMs = 7 * 24 * 60 * 60 * 1000): Promise<number> {
  try {
    const cutoff = Date.now() - maxAgeMs;
    const olds = await localDB.drafts.where('updatedAt').below(cutoff).toArray();
    let n = 0;
    for (const row of olds) {
      if (!row.archived) {
        await localDB.drafts.update(row.key, { archived: true });
        n++;
      }
    }
    return n;
  } catch {
    return 0;
  }
}
