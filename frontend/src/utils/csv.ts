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

function escapeCSVCell(val: string): string {
  const safe = neutralizeCSVFormula(val);
  if (/[",\r\n]/.test(safe)) {
    return `"${safe.replace(/"/g, '""')}"`;
  }
  return safe;
}

export function exportSessionsToCSV(groups: SessionGroup[], sessions: DeviceSession[]): string {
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
    ].map(escapeCSVCell);
    lines.push(row.join(','));
  }
  return '\uFEFF' + lines.join('\r\n');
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

export function parseImportContent(rawText: string): ImportSessionItem[] {
  const trimmed = rawText.replace(/^\uFEFF/, '').trim();
  if (!trimmed) return [];

  if (trimmed.startsWith('{') || trimmed.startsWith('[')) {
    const parsed = JSON.parse(trimmed) as
      | ImportSessionItem[]
      | { groups?: SessionGroup[]; sessions?: Array<Partial<DeviceSession> & { group_path?: string; password?: string }> };

    if (Array.isArray(parsed)) {
      return parsed.map((item) => ({
        group_path: String(item.group_path || ''),
        name: String(item.name || item.host || ''),
        protocol: item.protocol === 'telnet' ? 'telnet' : 'ssh',
        host: String(item.host || ''),
        port: Number(item.port) || (item.protocol === 'telnet' ? 23 : 22),
        username: String(item.username || ''),
        auth_type: parseOptionalAuthType(item.auth_type),
        password: item.password ? String(item.password) : '',
        legacy_ssh: Boolean(item.legacy_ssh),
        encoding: item.encoding === 'gbk' ? 'gbk' : 'utf-8',
        telnet_auto_login: Boolean(item.telnet_auto_login),
        notes: String(item.notes || ''),
      }));
    }

    const pathMap = buildGroupPathMap(parsed.groups || []);
    return (parsed.sessions || []).map((s) => ({
      group_path: s.group_path ?? (s.group_id ? pathMap.get(s.group_id) || '' : ''),
      name: String(s.name || s.host || ''),
      protocol: s.protocol === 'telnet' ? 'telnet' : 'ssh',
      host: String(s.host || ''),
      port: Number(s.port) || (s.protocol === 'telnet' ? 23 : 22),
      username: String(s.username || ''),
      auth_type: parseOptionalAuthType(s.auth_type),
      password: s.password ? String(s.password) : '',
      legacy_ssh: Boolean(s.legacy_ssh),
      encoding: s.encoding === 'gbk' ? 'gbk' : 'utf-8',
      telnet_auto_login: Boolean(s.telnet_auto_login),
      notes: String(s.notes || ''),
    }));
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
    const portNum = Number(get('port')) || (proto === 'telnet' ? 23 : 22);
    return {
      group_path: get('group_path') || get('group'),
      name: get('name') || get('host'),
      protocol: proto,
      host: get('host'),
      port: portNum,
      username: get('username'),
      auth_type: parseOptionalAuthType(get('auth_type')),
      password: get('password'),
      legacy_ssh: toBool(get('legacy_ssh')),
      encoding: get('encoding').toLowerCase() === 'gbk' ? 'gbk' : 'utf-8',
      telnet_auto_login: toBool(get('telnet_auto_login')),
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

function extractLocalPasswordMaps(existingText: string): {
  hasPasswordField: boolean;
  wasJsonArray: boolean;
  byExact: Map<string, string>;
  byHost: Map<string, string[]>;
} {
  const byExact = new Map<string, string>();
  const byHost = new Map<string, string[]>();
  const trimmed = existingText.replace(/^\uFEFF/, '').trim();
  if (!trimmed) {
    return { hasPasswordField: false, wasJsonArray: false, byExact, byHost };
  }

  let hasPasswordField = false;
  let wasJsonArray = false;

  try {
    if (trimmed.startsWith('[')) {
      wasJsonArray = true;
      const arr = JSON.parse(trimmed) as Array<Record<string, unknown>>;
      for (const item of arr) {
        if ('password' in item) hasPasswordField = true;
        const pw = typeof item.password === 'string' ? item.password : '';
        const host = String(item.host || '').trim().toLowerCase();
        if (!host || !pw) continue;
        const proto = String(item.protocol || 'ssh').toLowerCase() === 'telnet' ? 'telnet' : 'ssh';
        const port = Number(item.port) || (proto === 'telnet' ? 23 : 22);
        byExact.set(exactKey(host, proto, port), pw);
        const list = byHost.get(host) || [];
        list.push(pw);
        byHost.set(host, list);
      }
      return { hasPasswordField, wasJsonArray, byExact, byHost };
    }
    if (trimmed.startsWith('{')) {
      const obj = JSON.parse(trimmed) as { sessions?: Array<Record<string, unknown>> };
      for (const item of obj.sessions || []) {
        if ('password' in item) hasPasswordField = true;
        const pw = typeof item.password === 'string' ? item.password : '';
        const host = String(item.host || '').trim().toLowerCase();
        if (!host || !pw) continue;
        const proto = String(item.protocol || 'ssh').toLowerCase() === 'telnet' ? 'telnet' : 'ssh';
        const port = Number(item.port) || (proto === 'telnet' ? 23 : 22);
        byExact.set(exactKey(host, proto, port), pw);
        const list = byHost.get(host) || [];
        list.push(pw);
        byHost.set(host, list);
      }
      return { hasPasswordField, wasJsonArray, byExact, byHost };
    }
  } catch {
    // Fall through to CSV parser
  }

  const rows = parseCSVRows(trimmed);
  if (rows.length >= 1) {
    const header = rows[0].map((h) => h.trim().toLowerCase());
    const pwIdx = header.indexOf('password');
    if (pwIdx >= 0) {
      hasPasswordField = true;
      const hostIdx = header.indexOf('host');
      const protoIdx = header.indexOf('protocol');
      const portIdx = header.indexOf('port');
      for (const cols of rows.slice(1)) {
        const pw = pwIdx < cols.length ? cols[pwIdx] : '';
        const host = hostIdx >= 0 && hostIdx < cols.length ? cols[hostIdx].trim().toLowerCase() : '';
        if (!host || !pw) continue;
        const proto =
          protoIdx >= 0 && protoIdx < cols.length && cols[protoIdx].trim().toLowerCase() === 'telnet'
            ? 'telnet'
            : 'ssh';
        const port = (portIdx >= 0 && portIdx < cols.length ? Number(cols[portIdx]) : 0) || (proto === 'telnet' ? 23 : 22);
        byExact.set(exactKey(host, proto, port), pw);
        const list = byHost.get(host) || [];
        list.push(pw);
        byHost.set(host, list);
      }
    }
  }

  return { hasPasswordField, wasJsonArray, byExact, byHost };
}

function lookupLocalPassword(
  s: DeviceSession,
  maps: { byExact: Map<string, string>; byHost: Map<string, string[]> },
): string {
  const exact = maps.byExact.get(exactKey(s.host, s.protocol, s.port));
  if (exact !== undefined) return exact;
  const hostPws = maps.byHost.get(s.host.trim().toLowerCase());
  if (hostPws && hostPws.length === 1) return hostPws[0];
  return '';
}

/**
 * Generates updated CSV or JSON content for reverse-syncing UI changes back to a bound local file.
 * Preserves any plaintext `password` cells that already existed in the user's local file by IP match,
 * while never exporting decrypted server credentials.
 */
export function buildSyncedLocalFileContent(
  groups: SessionGroup[],
  sessions: DeviceSession[],
  existingText: string,
  format: 'csv' | 'json',
): string {
  const pwMaps = extractLocalPasswordMaps(existingText);
  const pathMap = buildGroupPathMap(groups);

  if (format === 'json') {
    if (pwMaps.wasJsonArray) {
      const arr = sessions.map((s) => {
        const item: Record<string, unknown> = {
          group_path: s.group_id ? pathMap.get(s.group_id) || '' : '',
          name: s.name,
          protocol: s.protocol,
          host: s.host,
          port: s.port,
          username: s.username,
          auth_type: s.auth_type,
          legacy_ssh: s.legacy_ssh,
          encoding: s.encoding,
          telnet_auto_login: s.telnet_auto_login,
          notes: s.notes || '',
        };
        if (pwMaps.hasPasswordField) {
          item.password = lookupLocalPassword(s, pwMaps);
        }
        return item;
      });
      return JSON.stringify(arr, null, 2) + '\n';
    }

    const mappedSessions = sessions.map((s) => {
      if (!pwMaps.hasPasswordField) return s;
      const localPw = lookupLocalPassword(s, pwMaps);
      return localPw ? { ...s, password: localPw } : s;
    });
    return (
      JSON.stringify(
        {
          version: 1,
          exported_at: new Date().toISOString(),
          groups,
          sessions: mappedSessions,
        },
        null,
        2,
      ) + '\n'
    );
  }

  if (!pwMaps.hasPasswordField) {
    return exportSessionsToCSV(groups, sessions);
  }

  const lines = [CSV_HEADERS_WITH_PASSWORD.join(',')];
  for (const s of sessions) {
    const row = [
      s.group_id ? pathMap.get(s.group_id) || '' : '',
      s.name,
      s.protocol,
      s.host,
      String(s.port),
      s.username,
      lookupLocalPassword(s, pwMaps),
      s.legacy_ssh ? '1' : '0',
      s.encoding,
      s.telnet_auto_login ? '1' : '0',
      s.notes || '',
    ].map(escapeCSVCell);
    lines.push(row.join(','));
  }
  return '\uFEFF' + lines.join('\r\n');
}

export const CSV_TEMPLATE_SAMPLE =
  '\uFEFFgroup_path,name,protocol,host,port,username,password,legacy_ssh,encoding,telnet_auto_login,notes\r\n' +
  '核心机房/汇聚层,Core-SW-01,ssh,192.168.10.1,22,admin,,1,utf-8,0,核心汇聚交换机\r\n' +
  '核心机房/接入层,Access-SW-02,telnet,192.168.10.2,23,netops,,0,gbk,1,老旧接入交换机\r\n';
