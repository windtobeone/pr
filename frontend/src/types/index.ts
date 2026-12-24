export interface AuthUser {
  id: number;
  username: string;
  totp_enabled: boolean;
}

export interface AuthStatus {
  initialized: boolean;
  authenticated: boolean;
  require_2fa: boolean;
  user?: AuthUser;
}

export interface SessionGroup {
  id: number;
  name: string;
  parent_id: number | null;
  sort_order: number;
  created_at: string;
}

export type ProtocolType = 'ssh' | 'telnet';
export type AuthType = 'password' | 'private_key' | 'interactive';
export type EncodingType = 'utf-8' | 'gbk';

export interface DeviceSession {
  id: number;
  group_id: number | null;
  name: string;
  protocol: ProtocolType;
  host: string;
  port: number;
  username: string;
  auth_type: AuthType;
  has_password: boolean;
  has_private_key: boolean;
  has_passphrase: boolean;
  legacy_ssh: boolean;
  encoding: EncodingType;
  telnet_auto_login: boolean;
  notes: string;
  created_at: string;
  updated_at: string;
}

export interface SessionFormPayload {
  group_id: number | null;
  name: string;
  protocol: ProtocolType;
  host: string;
  port: number;
  username: string;
  auth_type: AuthType;
  password: string;
  private_key: string;
  passphrase: string;
  clear_password?: boolean;
  clear_private_key?: boolean;
  clear_passphrase?: boolean;
  legacy_ssh: boolean;
  encoding: EncodingType;
  telnet_auto_login: boolean;
  notes: string;
}

export interface QuickConnectPayload {
  name: string;
  protocol: ProtocolType;
  host: string;
  port: number;
  username: string;
  auth_type: AuthType;
  password: string;
  private_key: string;
  passphrase: string;
  legacy_ssh: boolean;
  encoding: EncodingType;
  telnet_auto_login: boolean;
  notes: string;
}

export type ImportMode = 'upsert' | 'append';

export interface ImportSessionItem {
  group_path: string;
  name: string;
  protocol: ProtocolType;
  host: string;
  port: number;
  username: string;
  auth_type?: AuthType;
  password?: string;
  legacy_ssh: boolean;
  encoding: EncodingType;
  telnet_auto_login: boolean;
  notes: string;
}

export interface QuickCommand {
  id: number;
  name: string;
  command: string;
  append_newline: boolean;
  category: string;
  sort_order: number;
  created_at: string;
}

export interface AuditLog {
  id: number;
  user_id: number | null;
  username: string;
  action: string;
  target: string;
  client_ip: string;
  detail: string;
  transcript_path: string;
  duration_ms: number;
  created_at: string;
}

export type SplitMode = '1x1' | '1x2' | '2x1' | '2x2';

export interface OpenTerminalTab {
  tabId: string;
  title: string;
  protocol: ProtocolType;
  host: string;
  port: number;
  encoding: EncodingType;
  legacySsh: boolean;
  notes: string;
  ticket: string;
  sourceSessionId?: number;
  quickSpec?: QuickConnectPayload;
  paneIndex: number;
  state: 'connecting' | 'connected' | 'closed' | 'error';
  multiExecSelected: boolean;
}
