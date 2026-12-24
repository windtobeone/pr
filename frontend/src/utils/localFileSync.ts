import { reactive } from 'vue';
import type { DeviceSession, SessionGroup } from '../types';
import { buildSyncedLocalFileContent } from './csv';

interface LocalFileWritable {
  write(data: string): Promise<void>;
  close(): Promise<void>;
}

interface LocalFileHandle {
  readonly name: string;
  getFile(): Promise<File>;
  createWritable(): Promise<LocalFileWritable>;
  queryPermission?: (desc: { mode: 'read' | 'readwrite' }) => Promise<'granted' | 'denied' | 'prompt'>;
  requestPermission?: (desc: { mode: 'read' | 'readwrite' }) => Promise<'granted' | 'denied' | 'prompt'>;
}

interface PickerWindow extends Window {
  showOpenFilePicker?: (options?: Record<string, unknown>) => Promise<LocalFileHandle[]>;
  showSaveFilePicker?: (options?: Record<string, unknown>) => Promise<LocalFileHandle>;
}

const IDB_NAME = 'netops_local_sync';
const IDB_STORE = 'handles';
const HANDLE_KEY = 'inventory_file';
const AUTO_SYNC_PREF_KEY = 'netops_local_sync_auto';

export interface LocalFileSyncState {
  supported: boolean;
  boundFileName: string;
  boundFormat: 'csv' | 'json' | '';
  permissionState: 'granted' | 'prompt' | 'none';
  autoWriteEnabled: boolean;
  syncing: boolean;
  lastSyncedAt: string;
  lastError: string;
}

function detectSupport(): boolean {
  if (typeof window === 'undefined') return false;
  const w = window as PickerWindow;
  return typeof w.showOpenFilePicker === 'function' && typeof w.showSaveFilePicker === 'function';
}

function loadAutoPref(): boolean {
  try {
    const raw = window.localStorage.getItem(AUTO_SYNC_PREF_KEY);
    return raw === null ? true : raw === '1';
  } catch {
    return true;
  }
}

export const localSyncState = reactive<LocalFileSyncState>({
  supported: detectSupport(),
  boundFileName: '',
  boundFormat: '',
  permissionState: 'none',
  autoWriteEnabled: loadAutoPref(),
  syncing: false,
  lastSyncedAt: '',
  lastError: '',
});

let activeHandle: LocalFileHandle | null = null;

function inferFormat(filename: string): 'csv' | 'json' {
  return filename.toLowerCase().endsWith('.json') ? 'json' : 'csv';
}

function openHandleDB(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(IDB_NAME, 1);
    req.onupgradeneeded = () => {
      const db = req.result;
      if (!db.objectStoreNames.contains(IDB_STORE)) {
        db.createObjectStore(IDB_STORE);
      }
    };
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}

async function saveHandleToIDB(handle: LocalFileHandle | null): Promise<void> {
  if (typeof indexedDB === 'undefined') return;
  try {
    const db = await openHandleDB();
    await new Promise<void>((resolve, reject) => {
      const tx = db.transaction(IDB_STORE, 'readwrite');
      const store = tx.objectStore(IDB_STORE);
      if (handle) {
        store.put(handle, HANDLE_KEY);
      } else {
        store.delete(HANDLE_KEY);
      }
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error);
    });
    db.close();
  } catch {
    // IndexedDB unavailable in private contexts; in-memory handle still works for current tab.
  }
}

async function loadHandleFromIDB(): Promise<LocalFileHandle | null> {
  if (typeof indexedDB === 'undefined') return null;
  try {
    const db = await openHandleDB();
    const handle = await new Promise<LocalFileHandle | null>((resolve, reject) => {
      const tx = db.transaction(IDB_STORE, 'readonly');
      const req = tx.objectStore(IDB_STORE).get(HANDLE_KEY);
      req.onsuccess = () => resolve((req.result as LocalFileHandle | undefined) ?? null);
      req.onerror = () => reject(req.error);
    });
    db.close();
    return handle;
  } catch {
    return null;
  }
}

export function setLocalAutoWrite(enabled: boolean): void {
  localSyncState.autoWriteEnabled = enabled;
  try {
    window.localStorage.setItem(AUTO_SYNC_PREF_KEY, enabled ? '1' : '0');
  } catch {
    // ignore storage errors
  }
}

export async function initLocalFileSync(): Promise<void> {
  if (!localSyncState.supported) return;
  const stored = await loadHandleFromIDB();
  if (!stored) return;
  activeHandle = stored;
  localSyncState.boundFileName = stored.name;
  localSyncState.boundFormat = inferFormat(stored.name);
  if (typeof stored.queryPermission === 'function') {
    try {
      const perm = await stored.queryPermission({ mode: 'readwrite' });
      localSyncState.permissionState = perm === 'granted' ? 'granted' : 'prompt';
      return;
    } catch {
      // ignore
    }
  }
  localSyncState.permissionState = 'prompt';
}

export async function bindExistingLocalFile(): Promise<{ ok: boolean; text?: string; error?: string }> {
  const w = window as PickerWindow;
  if (!w.showOpenFilePicker) {
    return { ok: false, error: '当前浏览器不支持本地文件直接绑定（请使用 Chrome / Edge 并通过 HTTPS 访问）' };
  }
  localSyncState.lastError = '';
  try {
    const handles = await w.showOpenFilePicker({
      multiple: false,
      types: [
        {
          description: 'NetOps 设备清单 (CSV / JSON)',
          accept: {
            'text/csv': ['.csv'],
            'application/json': ['.json'],
          },
        },
      ],
    });
    const handle = handles[0];
    if (!handle) return { ok: false };

    let perm: 'granted' | 'denied' | 'prompt' = 'granted';
    if (typeof handle.requestPermission === 'function') {
      perm = await handle.requestPermission({ mode: 'readwrite' });
    }
    if (perm !== 'granted') {
      return { ok: false, error: '未获得该本地文件的写入权限' };
    }

    activeHandle = handle;
    localSyncState.boundFileName = handle.name;
    localSyncState.boundFormat = inferFormat(handle.name);
    localSyncState.permissionState = 'granted';
    await saveHandleToIDB(handle);

    const file = await handle.getFile();
    const text = await file.text();
    return { ok: true, text };
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') {
      return { ok: false };
    }
    const msg = err instanceof Error ? err.message : '绑定本地文件失败';
    localSyncState.lastError = msg;
    return { ok: false, error: msg };
  }
}

export async function bindNewLocalFile(
  format: 'csv' | 'json',
  groups: SessionGroup[],
  sessions: DeviceSession[],
): Promise<{ ok: boolean; error?: string }> {
  const w = window as PickerWindow;
  if (!w.showSaveFilePicker) {
    return { ok: false, error: '当前浏览器不支持本地文件直接绑定（请使用 Chrome / Edge 并通过 HTTPS 访问）' };
  }
  localSyncState.lastError = '';
  try {
    const suggestedName = `netops-inventory.${format}`;
    const handle = await w.showSaveFilePicker({
      suggestedName,
      types:
        format === 'json'
          ? [{ description: 'JSON 设备清单', accept: { 'application/json': ['.json'] } }]
          : [{ description: 'CSV 设备清单', accept: { 'text/csv': ['.csv'] } }],
    });
    activeHandle = handle;
    localSyncState.boundFileName = handle.name;
    localSyncState.boundFormat = inferFormat(handle.name);
    localSyncState.permissionState = 'granted';
    await saveHandleToIDB(handle);

    await syncInventoryToBoundLocalFile(groups, sessions, true);
    return { ok: true };
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') {
      return { ok: false };
    }
    const msg = err instanceof Error ? err.message : '创建并绑定本地文件失败';
    localSyncState.lastError = msg;
    return { ok: false, error: msg };
  }
}

export async function restoreBoundFilePermission(): Promise<boolean> {
  if (!activeHandle) return false;
  localSyncState.lastError = '';
  try {
    if (typeof activeHandle.requestPermission === 'function') {
      const perm = await activeHandle.requestPermission({ mode: 'readwrite' });
      localSyncState.permissionState = perm === 'granted' ? 'granted' : 'prompt';
      return perm === 'granted';
    }
    localSyncState.permissionState = 'granted';
    return true;
  } catch (err) {
    localSyncState.lastError = err instanceof Error ? err.message : '恢复文件写入权限失败';
    return false;
  }
}

export async function readBoundLocalFileText(): Promise<{ ok: boolean; text?: string; error?: string }> {
  if (!activeHandle) {
    return { ok: false, error: '尚未绑定本地文件' };
  }
  localSyncState.lastError = '';
  try {
    if (localSyncState.permissionState !== 'granted') {
      const ok = await restoreBoundFilePermission();
      if (!ok) return { ok: false, error: '未授予本地文件读取权限' };
    }
    const file = await activeHandle.getFile();
    const text = await file.text();
    return { ok: true, text };
  } catch (err) {
    const msg = err instanceof Error ? err.message : '读取绑定文件失败';
    localSyncState.lastError = msg;
    return { ok: false, error: msg };
  }
}

export async function unbindLocalFile(): Promise<void> {
  activeHandle = null;
  localSyncState.boundFileName = '';
  localSyncState.boundFormat = '';
  localSyncState.permissionState = 'none';
  localSyncState.lastSyncedAt = '';
  localSyncState.lastError = '';
  await saveHandleToIDB(null);
}

export async function syncInventoryToBoundLocalFile(
  groups: SessionGroup[],
  sessions: DeviceSession[],
  force = false,
): Promise<boolean> {
  if (!activeHandle || !localSyncState.boundFormat) return false;
  if (!force && !localSyncState.autoWriteEnabled) return false;

  if (localSyncState.permissionState !== 'granted') {
    if (!force) return false;
    const ok = await restoreBoundFilePermission();
    if (!ok) return false;
  }

  localSyncState.syncing = true;
  localSyncState.lastError = '';
  try {
    let existingText = '';
    try {
      const existingFile = await activeHandle.getFile();
      existingText = await existingFile.text();
    } catch {
      existingText = '';
    }

    const content = buildSyncedLocalFileContent(groups, sessions, existingText, localSyncState.boundFormat);
    const writable = await activeHandle.createWritable();
    await writable.write(content);
    await writable.close();

    localSyncState.lastSyncedAt = new Date().toLocaleTimeString();
    return true;
  } catch (err) {
    localSyncState.lastError = err instanceof Error ? err.message : '写入本地文件失败';
    if (err instanceof DOMException && err.name === 'NotAllowedError') {
      localSyncState.permissionState = 'prompt';
    }
    return false;
  } finally {
    localSyncState.syncing = false;
  }
}

