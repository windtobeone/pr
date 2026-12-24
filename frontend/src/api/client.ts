import type {
  AuthStatus,
  AuthUser,
  AuditLog,
  DeviceSession,
  ImportMode,
  ImportSessionItem,
  QuickCommand,
  QuickConnectPayload,
  SessionFormPayload,
  SessionGroup,
} from '../types';

export class ApiError extends Error {
  status: number;
  code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

const REQUEST_TIMEOUT_MS = 15000;

let unauthorizedHandler: (() => void) | null = null;
let requestSuccessHandler: (() => void) | null = null;

export function setUnauthorizedHandler(handler: (() => void) | null) {
  unauthorizedHandler = handler;
}

export function setRequestSuccessHandler(handler: (() => void) | null) {
  requestSuccessHandler = handler;
}

const AUTH_CREDENTIAL_CHECK_PATHS = new Set([
  '/api/v1/auth/login',
  '/api/v1/auth/login/totp',
  '/api/v1/auth/password',
  '/api/v1/auth/2fa/disable',
]);

function canRetryTransientNetworkError(path: string, method: string): boolean {
  const m = method.toUpperCase();
  if (m === 'GET' || m === 'HEAD') return true;
  return m === 'POST' && path === '/api/v1/terminal/tickets';
}

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => window.setTimeout(resolve, ms));
}

async function request<T>(path: string, init: RequestInit = {}, timeoutMs = REQUEST_TIMEOUT_MS): Promise<T> {
  const headers: Record<string, string> = {
    ...(init.headers as Record<string, string> | undefined),
  };
  if (init.body && !headers['Content-Type']) {
    headers['Content-Type'] = 'application/json';
  }

  const method = init.method || 'GET';
  const maxAttempts = canRetryTransientNetworkError(path, method) ? 2 : 1;

  let resp: Response | null = null;
  for (let attempt = 1; attempt <= maxAttempts; attempt++) {
    let timedOut = false;
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      timedOut = true;
      controller.abort();
    }, timeoutMs);

    try {
      resp = await fetch(path, {
        ...init,
        headers,
        credentials: 'same-origin',
        signal: controller.signal,
      });
      break;
    } catch (err) {
      const isTimeout = timedOut || (err instanceof DOMException && err.name === 'AbortError');
      if (isTimeout) {
        throw new ApiError(
          0,
          'REQUEST_TIMEOUT',
          '请求超时（超过 15 秒未收到服务器响应），请检查网络或安全策略后重试',
        );
      }
      if (attempt < maxAttempts) {
        await delay(250);
        continue;
      }
      throw new ApiError(
        0,
        'NETWORK_ERROR',
        '网络连接中断或已被重置，请检查网络与服务状态后重试',
      );
    } finally {
      window.clearTimeout(timer);
    }
  }

  if (!resp) {
    throw new ApiError(0, 'NETWORK_ERROR', '网络连接中断或已被重置，请检查网络与服务状态后重试');
  }

  const text = await resp.text();
  let data: Record<string, unknown> = {};
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = {};
    }
  }

  if (!resp.ok) {
    const code = String(data.code || 'HTTP_ERROR');
    if (resp.status === 429 || code === 'RATE_LIMITED') {
      throw new ApiError(429, 'RATE_LIMITED', '请求过于频繁或账号已被临时限制，请稍后再试');
    }
    if (resp.status === 401 && !AUTH_CREDENTIAL_CHECK_PATHS.has(path)) {
      unauthorizedHandler?.();
      throw new ApiError(401, code, '登录状态已过期，请重新登录');
    }
    if (resp.status >= 502 && resp.status <= 504 && !data.error) {
      throw new ApiError(resp.status, 'GATEWAY_UNAVAILABLE', '网关或内网隧道暂不可达，请稍后再试');
    }
    throw new ApiError(
      resp.status,
      code,
      String(data.error || resp.statusText || '请求失败'),
    );
  }
  requestSuccessHandler?.();
  return data as T;
}

export const api = {
  authStatus(): Promise<AuthStatus> {
    return request('/api/v1/auth/status');
  },
  authSetup(username: string, password: string): Promise<{ status: string; user: AuthUser }> {
    return request('/api/v1/auth/setup', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    });
  },
  login(
    username: string,
    password: string,
  ): Promise<{ status: 'authenticated' | 'totp_required'; user?: AuthUser; challenge_token?: string }> {
    return request('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    });
  },
  loginTOTP(challenge_token: string, code: string): Promise<{ status: string; user: AuthUser }> {
    return request('/api/v1/auth/login/totp', {
      method: 'POST',
      body: JSON.stringify({ challenge_token, code }),
    });
  },
  logout(): Promise<{ status: string }> {
    return request('/api/v1/auth/logout', { method: 'POST' });
  },
  changePassword(current_password: string, new_password: string): Promise<{ status: string }> {
    return request('/api/v1/auth/password', {
      method: 'POST',
      body: JSON.stringify({ current_password, new_password }),
    });
  },
  setup2FA(): Promise<{ secret: string; otpauth_url: string }> {
    return request('/api/v1/auth/2fa/setup', { method: 'POST' });
  },
  enable2FA(code: string): Promise<{ status: string; totp_enabled: boolean }> {
    return request('/api/v1/auth/2fa/enable', {
      method: 'POST',
      body: JSON.stringify({ code }),
    });
  },
  disable2FA(password: string, code: string): Promise<{ status: string; totp_enabled: boolean }> {
    return request('/api/v1/auth/2fa/disable', {
      method: 'POST',
      body: JSON.stringify({ password, code }),
    });
  },

  listGroups(): Promise<{ groups: SessionGroup[] }> {
    return request('/api/v1/groups');
  },
  createGroup(payload: { name: string; parent_id?: number | null; sort_order?: number }): Promise<SessionGroup> {
    return request('/api/v1/groups', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },
  updateGroup(
    id: number,
    payload: { name: string; parent_id?: number | null; sort_order?: number },
  ): Promise<SessionGroup> {
    return request(`/api/v1/groups/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    });
  },
  deleteGroup(id: number): Promise<{ status: string }> {
    return request(`/api/v1/groups/${id}`, { method: 'DELETE' });
  },
  moveGroup(id: number, parent_id: number | null): Promise<SessionGroup> {
    return request(`/api/v1/groups/${id}/move`, {
      method: 'PATCH',
      body: JSON.stringify({ parent_id }),
    });
  },

  listSessions(): Promise<{ sessions: DeviceSession[] }> {
    return request('/api/v1/sessions');
  },
  createSession(payload: SessionFormPayload): Promise<DeviceSession> {
    return request('/api/v1/sessions', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },
  updateSession(id: number, payload: SessionFormPayload): Promise<DeviceSession> {
    return request(`/api/v1/sessions/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    });
  },
  deleteSession(id: number): Promise<{ status: string }> {
    return request(`/api/v1/sessions/${id}`, { method: 'DELETE' });
  },
  moveSession(id: number, group_id: number | null): Promise<DeviceSession> {
    return request(`/api/v1/sessions/${id}/move`, {
      method: 'PATCH',
      body: JSON.stringify({ group_id }),
    });
  },
  exportSessions(): Promise<{
    version: number;
    exported_at: string;
    groups: SessionGroup[];
    sessions: DeviceSession[];
  }> {
    return request('/api/v1/sessions/export');
  },
  importSessions(
    items: ImportSessionItem[],
    mode: ImportMode = 'upsert',
    pruneMissing = false,
  ): Promise<{
    created: number;
    updated: number;
    deleted: number;
    groups_created: number;
    errors: string[];
  }> {
    return request('/api/v1/sessions/import', {
      method: 'POST',
      body: JSON.stringify({ mode, prune_missing: pruneMissing, items }),
    });
  },
  batchDeleteSessions(ids: number[]): Promise<{ deleted: number }> {
    return request('/api/v1/sessions/batch-delete', {
      method: 'POST',
      body: JSON.stringify({ ids }),
    });
  },
  batchMoveSessions(ids: number[], group_id: number | null): Promise<{ updated: number }> {
    return request('/api/v1/sessions/batch-move', {
      method: 'POST',
      body: JSON.stringify({ ids, group_id }),
    });
  },
  deleteKnownHost(hostPort: string): Promise<{ status: string }> {
    const params = new URLSearchParams({ host_port: hostPort });
    return request(`/api/v1/ssh/known-hosts?${params.toString()}`, { method: 'DELETE' });
  },

  listCommands(): Promise<{ commands: QuickCommand[] }> {
    return request('/api/v1/commands');
  },
  createCommand(payload: {
    name: string;
    command: string;
    append_newline: boolean;
    category: string;
    sort_order?: number;
  }): Promise<QuickCommand> {
    return request('/api/v1/commands', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },
  updateCommand(
    id: number,
    payload: {
      name: string;
      command: string;
      append_newline: boolean;
      category: string;
      sort_order?: number;
    },
  ): Promise<QuickCommand> {
    return request(`/api/v1/commands/${id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    });
  },
  deleteCommand(id: number): Promise<{ status: string }> {
    return request(`/api/v1/commands/${id}`, { method: 'DELETE' });
  },

  createTicketFromSession(session_id: number): Promise<{ ticket: string; expires_in: number }> {
    return request('/api/v1/terminal/tickets', {
      method: 'POST',
      body: JSON.stringify({ session_id }),
    });
  },
  createTicketQuick(quick: QuickConnectPayload): Promise<{ ticket: string; expires_in: number }> {
    return request('/api/v1/terminal/tickets', {
      method: 'POST',
      body: JSON.stringify({ quick }),
    });
  },

  listAuditLogs(limit = 100, offset = 0, action = ''): Promise<{ logs: AuditLog[]; total: number }> {
    const params = new URLSearchParams({
      limit: String(limit),
      offset: String(offset),
    });
    if (action) params.set('action', action);
    return request(`/api/v1/audit/logs?${params.toString()}`);
  },
  getTranscript(id: number): Promise<{ id: number; content: string }> {
    return request(`/api/v1/audit/logs/${id}/transcript`);
  },
};

export function buildTerminalWSUrl(ticket: string, cols: number, rows: number): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const params = new URLSearchParams({
    ticket,
    cols: String(cols),
    rows: String(rows),
  });
  return `${proto}//${window.location.host}/api/v1/ws/terminal?${params.toString()}`;
}
