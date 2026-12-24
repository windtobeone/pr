import type { AuthType, DeviceSession, ImportSessionItem, SessionGroup } from '../types';

const CSV_HEADERS = [
  'group_path',
  'name',
  'protocol',
  'host',
  'port',
  'username',
  'legacy_ssh',
  'encoding',
  'telnet_auto_login',
  'notes',
];

const CSV_HEADERS_WITH_PASSWORD = [
  'group_path',
  'name',
  'protocol',
  'host',
  'port',
  'username',
  'password',
  'legacy_ssh',
  'encoding',
  'telnet_auto_login',
  'notes',
];

export function buildGroupPathMap(groups: SessionGroup[]): Map<number, string> {
  const byId = new Map<number, SessionGroup>();
  for (const g of groups) byId.set(g.id, g);

  const cache = new Map<number, string>();
  const resolve = (id: number, seen = new Set<number>()): string => {
    if (cache.has(id)) return cache.get(id)!;
    const g = byId.get(id);
    if (!g || seen.has(id)) return '';
    seen.add(id);
    const parentPath = g.parent_id ? resolve(g.parent_id, seen) : '';
    const full = parentPath ? `${parentPath}/${g.name}` : g.name;
    cache.set(id, full);
    return full;
  };

  for (const g of groups) {
    resolve(g.id);
  }
  return cache;
}

function neutralizeCSVFormula(val: string): string {
  if (/^[=+\-@\t\r]/.test(val)) {
    return `'${val}`;
  }
  return val;
}

function escapeCSVCell(val: string, neutralizeFormulas = true): string {
  const safe = neutralizeFormulas ? neutralizeCSVFormula(val) : val;
  if (/[",\r\n]/.test(safe)) {
    return `"${safe.replace(/"/g, '""')}"`;
  }
  return safe;
}

export function exportSessionsToCSV(
  groups: SessionGroup[],
  sessions: DeviceSession[],
  neutralizeFormulas = true,
): string {
  const pathMap = buildGroupPathMap(groups);
  const lines = [CSV_HEADERS.join(',')];
  for (const s of sessions) {
    const row = [
      s.group_id ? pathMap.get(s.group_id) || '' : '',
      s.name,
      s.protocol,
      s.host,
      String(s.port),
      s.username,
      s.legacy_ssh ? '1' : '0',
      s.encoding,
      s.telnet_auto_login ? '1' : '0',
      s.notes || '',
    ].map((cell) => escapeCSVCell(cell, neutralizeFormulas));
    lines.push(row.join(','));
  }
  return (neutralizeFormulas ? '\uFEFF' : '') + lines.join(neutralizeFormulas ? '\r\n' : '\n');
}

export function exportItemsToCSV(items: ImportSessionItem[]): string {
  const includePassword = items.some((it) => Boolean(it.password && it.password.length > 0));
  const headers = includePassword ? CSV_HEADERS_WITH_PASSWORD : CSV_HEADERS;
  const lines = [headers.join(',')];
  for (const s of items) {
    const base = [
      s.group_path || '',
      s.name || '',
      s.protocol,
      s.host || '',
      String(s.port || (s.protocol === 'telnet' ? 23 : 22)),
      s.username || '',
    ];
    if (includePassword) {
      base.push(s.password || '');
    }
    base.push(
      s.legacy_ssh ? '1' : '0',
      s.encoding || 'utf-8',
      s.telnet_auto_login ? '1' : '0',
      s.notes || '',
    );
    lines.push(base.map((cell) => escapeCSVCell(cell, false)).join(','));
  }
  return lines.join('\n');
}

export function exportSessionsToEditableJSON(groups: SessionGroup[], sessions: DeviceSession[]): string {
  const pathMap = buildGroupPathMap(groups);
  const items = sessions.map((s) => ({
    group_path: s.group_id ? pathMap.get(s.group_id) || '' : '',
    name: s.name,
    protocol: s.protocol,
    host: s.host,
    port: s.port,
    username: s.username,
    legacy_ssh: s.legacy_ssh,
    encoding: s.encoding,
    telnet_auto_login: s.telnet_auto_login,
    notes: s.notes || '',
  }));
  return JSON.stringify(items, null, 2);
}

export function exportItemsToEditableJSON(items: ImportSessionItem[]): string {
  const includePassword = items.some((it) => Boolean(it.password && it.password.length > 0));
  const mapped = items.map((s) => {
    const out: Record<string, unknown> = {
      group_path: s.group_path || '',
      name: s.name || '',
      protocol: s.protocol,
      host: s.host || '',
      port: s.port || (s.protocol === 'telnet' ? 23 : 22),
      username: s.username || '',
    };
    if (includePassword) {
      out.password = s.password || '';
    }
    out.legacy_ssh = Boolean(s.legacy_ssh);
    out.encoding = s.encoding || 'utf-8';
    out.telnet_auto_login = Boolean(s.telnet_auto_login);
    out.notes = s.notes || '';
    return out;
  });
  return JSON.stringify(mapped, null, 2);
}

export function parseCSVRows(text: string): string[][] {
  const clean = text.replace(/^\uFEFF/, '');
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = '';
  let inQuotes = false;

  for (let i = 0; i < clean.length; i++) {
    const ch = clean[i];
    if (inQuotes) {
      if (ch === '"') {
        if (clean[i + 1] === '"') {
          cell += '"';
          i++;
        } else {
          inQuotes = false;
        }
      } else {
        cell += ch;
      }
    } else if (ch === '"') {
      inQuotes = true;
    } else if (ch === ',') {
      row.push(cell);
      cell = '';
    } else if (ch === '\r') {
      if (clean[i + 1] === '\n') i++;
      row.push(cell);
      if (row.some((c) => c.trim() !== '')) rows.push(row);
      row = [];
      cell = '';
    } else if (ch === '\n') {
      row.push(cell);
      if (row.some((c) => c.trim() !== '')) rows.push(row);
      row = [];
      cell = '';
    } else {
      cell += ch;
    }
  }
  if (cell !== '' || row.length > 0) {
    row.push(cell);
    if (row.some((c) => c.trim() !== '')) rows.push(row);
  }
  return rows;
}

function toBool(v: string): boolean {
  const norm = v.trim().toLowerCase();
  return norm === '1' || norm === 'true' || norm === 'yes';
}

function parseOptionalAuthType(raw: unknown): AuthType | undefined {
  const s = String(raw || '').trim().toLowerCase();
  if (s === 'password' || s === 'private_key' || s === 'interactive') {
    return s;
  }
  return undefined;
}

function resolveTelnetAutoLogin(proto: 'ssh' | 'telnet', authType: AuthType | undefined, raw: unknown): boolean {
  if (proto !== 'telnet' || authType === 'interactive') return false;
  if (raw === undefined || raw === null || (typeof raw === 'string' && raw.trim() === '')) {
    return true;
  }
  if (typeof raw === 'boolean') return raw;
  return toBool(String(raw));
}

export function parseImportContent(rawText: string): ImportSessionItem[] {
  const trimmed = rawText.replace(/^\uFEFF/, '').trim();
  if (!trimmed) return [];

  if (trimmed.startsWith('{') || trimmed.startsWith('[')) {
    const parsed = JSON.parse(trimmed) as
      | ImportSessionItem[]
      | { groups?: SessionGroup[]; sessions?: Array<Partial<DeviceSession> & { group_path?: string; password?: string }> };

    if (Array.isArray(parsed)) {
      return parsed.map((item) => {
        const proto = item.protocol === 'telnet' ? 'telnet' : 'ssh';
        const authType = parseOptionalAuthType(item.auth_type);
        return {
          group_path: String(item.group_path || ''),
          name: String(item.name || item.host || ''),
          protocol: proto,
          host: String(item.host || ''),
          port: Number(item.port) || (proto === 'telnet' ? 23 : 22),
          username: String(item.username || ''),
          auth_type: authType,
          password: item.password ? String(item.password) : '',
          legacy_ssh: Boolean(item.legacy_ssh),
          encoding: item.encoding === 'gbk' ? 'gbk' : 'utf-8',
          telnet_auto_login: resolveTelnetAutoLogin(proto, authType, (item as { telnet_auto_login?: unknown }).telnet_auto_login),
          notes: String(item.notes || ''),
        };
      });
    }

    const pathMap = buildGroupPathMap(parsed.groups || []);
    return (parsed.sessions || []).map((s) => {
      const proto = s.protocol === 'telnet' ? 'telnet' : 'ssh';
      const authType = parseOptionalAuthType(s.auth_type);
      return {
        group_path: s.group_path ?? (s.group_id ? pathMap.get(s.group_id) || '' : ''),
        name: String(s.name || s.host || ''),
        protocol: proto,
        host: String(s.host || ''),
        port: Number(s.port) || (proto === 'telnet' ? 23 : 22),
        username: String(s.username || ''),
        auth_type: authType,
        password: s.password ? String(s.password) : '',
        legacy_ssh: Boolean(s.legacy_ssh),
        encoding: s.encoding === 'gbk' ? 'gbk' : 'utf-8',
        telnet_auto_login: resolveTelnetAutoLogin(proto, authType, s.telnet_auto_login),
        notes: String(s.notes || ''),
      };
    });
  }

  const rows = parseCSVRows(trimmed);
  if (rows.length < 2) return [];
  const header = rows[0].map((h) => h.trim().toLowerCase());
  const idx = (name: string) => header.indexOf(name);

  return rows.slice(1).map((cols) => {
    const get = (name: string) => {
      const i = idx(name);
      return i >= 0 && i < cols.length ? cols[i].trim() : '';
    };
    const proto = get('protocol').toLowerCase() === 'telnet' ? 'telnet' : 'ssh';
    const authType = parseOptionalAuthType(get('auth_type'));
    const portNum = Number(get('port')) || (proto === 'telnet' ? 23 : 22);
    return {
      group_path: get('group_path') || get('group'),
      name: get('name') || get('host'),
      protocol: proto,
      host: get('host'),
      port: portNum,
      username: get('username'),
      auth_type: authType,
      password: get('password'),
      legacy_ssh: toBool(get('legacy_ssh')),
      encoding: get('encoding').toLowerCase() === 'gbk' ? 'gbk' : 'utf-8',
      telnet_auto_login: resolveTelnetAutoLogin(proto, authType, get('telnet_auto_login')),
      notes: get('notes'),
    };
  });
}

function exactKey(host: string, protocol: string, port: number): string {
  return `${host.trim().toLowerCase()}|${protocol.trim().toLowerCase()}|${port}`;
}

/**
 * Mirrors backend upsert matching: exact (host, protocol, port) first, then unique host match
 * (unless the current import batch itself contains multiple entries for the same host).
 */
export function matchImportUpsertTarget(
  item: Pick<ImportSessionItem, 'host' | 'protocol' | 'port'>,
  sessions: DeviceSession[],
  batchHostCount = 1,
): DeviceSession | null {
  const hostLower = item.host.trim().toLowerCase();
  if (!hostLower) return null;
  const targetExact = exactKey(item.host, item.protocol, item.port);
  const exact = sessions.find((s) => exactKey(s.host, s.protocol, s.port) === targetExact);
  if (exact) return exact;
  if (batchHostCount > 1) return null;
  const sameHost = sessions.filter((s) => s.host.trim().toLowerCase() === hostLower);
  if (sameHost.length === 1) return sameHost[0];
  return null;
}

export const CSV_TEMPLATE_SAMPLE =
  '\uFEFFgroup_path,name,protocol,host,port,username,password,legacy_ssh,encoding,telnet_auto_login,notes\r\n' +
  '核心机房/汇聚层,Core-SW-01,ssh,192.168.10.1,22,admin,,1,utf-8,0,核心汇聚交换机\r\n' +
  '核心机房/接入层,Access-SW-02,telnet,192.168.10.2,23,netops,,0,gbk,1,老旧接入交换机\r\n';
