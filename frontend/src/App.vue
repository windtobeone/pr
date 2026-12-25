<template>
  <div v-if="loadingAuth" class="auth-screen">
    <div style="color: var(--text-secondary)">正在连接 NetOps Bastion...</div>
  </div>

  <LoginView
    v-else-if="!currentUser"
    :initialized="initialized"
    :bootstrap-error="bootstrapError"
    @authenticated="onAuthenticated"
    @retry-bootstrap="bootstrap"
  />

  <div v-else class="app-shell">
    <TopToolbar
      :user="currentUser"
      :split-mode="splitMode"
      :multi-exec-enabled="multiExecEnabled"
      @new-session="openNewSessionModal(null)"
      @quick-connect="showQuickConnect = true"
      @change-split="changeSplitMode"
      @toggle-multiexec="multiExecEnabled = !multiExecEnabled"
      @open-audit="showAudit = true"
      @open-settings="showSettings = true"
      @open-account="showAccount = true"
      @open-help="showHelp = true"
      @logout="handleLogout"
    />

    <div v-if="require2FA && !currentUser.totp_enabled" class="alert-info" style="border-radius: 0; text-align: center">
      安全策略要求绑定 2FA 双因素认证，请点击右上角 <strong>{{ currentUser.username }} | 2FA OFF</strong> 立即完成绑定。
      <button class="btn btn-sm" style="margin-left: 10px" @click="showAccount = true">立即设置</button>
    </div>

    <div v-if="bannerError" class="alert-error" style="border-radius: 0; display: flex; justify-content: space-between">
      <span>{{ bannerError }}</span>
      <button class="icon-btn" @click="bannerError = ''">✕</button>
    </div>

    <main class="workspace">
      <SessionSidebar
        :groups="groups"
        :sessions="sessions"
        @new-group="handleNewGroup"
        @edit-group="handleEditGroup"
        @delete-group="handleDeleteGroup"
        @move-group="handleMoveGroup"
        @new-session="openNewSessionModal"
        @clone-session="openCloneSessionModal"
        @edit-session="openEditSessionModal"
        @delete-session="handleDeleteSession"
        @move-session="handleMoveSession"
        @batch-delete-sessions="handleBatchDeleteSessions"
        @batch-move-sessions="handleBatchMoveSessions"
        @connect-session="connectSavedSession"
        @open-import-export="showImportExport = true"
      />

      <TerminalStage
        ref="terminalStageRef"
        :tabs="openTabs"
        :split-mode="splitMode"
        :focused-pane="focusedPane"
        :active-tab-by-pane="activeTabByPane"
        :multi-exec-enabled="multiExecEnabled"
        :quick-commands="quickCommands"
        @focus-pane="(p) => (focusedPane = p)"
        @select-tab="(p, id) => (activeTabByPane[p] = id)"
        @close-tab="closeTab"
        @close-other-tabs="closeOtherTabs"
        @close-all-tabs="closeAllTabs"
        @move-tab-pane="moveTabPane"
        @reconnect-tab="reconnectTab"
        @duplicate-tab="duplicateTab"
        @tab-state-change="updateTabState"
        @toggle-tab-multiexec="toggleTabMultiExec"
        @select-all-multiexec="selectAllMultiExec"
        @refresh-commands="loadQuickCommands"
        @session-updated="loadInventory"
        @tab-legacy-enabled="markTabLegacyEnabled"
      />
    </main>

    <SessionModal
      v-if="showSessionModal"
      :groups="groups"
      :editing-session="editingSession"
      :cloning-session="cloningSession"
      :default-group-id="defaultSessionGroupId"
      @close="showSessionModal = false"
      @saved="onSessionSaved"
    />

    <QuickConnectModal
      v-if="showQuickConnect"
      @close="showQuickConnect = false"
      @connected="onQuickConnected"
    />

    <ImportExportModal
      v-if="showImportExport"
      :groups="groups"
      :sessions="sessions"
      @close="showImportExport = false"
      @imported="loadInventory"
    />

    <AuditModal v-if="showAudit" @close="showAudit = false" />

    <SettingsModal
      v-if="showSettings"
      @close="showSettings = false"
      @open-help="showSettings = false; showHelp = true"
    />

    <AccountSecurityModal
      v-if="showAccount"
      :user="currentUser"
      @close="showAccount = false"
      @user-updated="onUserUpdated"
    />

    <HelpModal v-if="showHelp" @close="showHelp = false" />

    <DialogModal
      v-if="dialogState"
      :mode="dialogState.mode"
      :title="dialogState.title"
      :message="dialogState.message"
      :input-label="dialogState.inputLabel"
      :initial-value="dialogState.initialValue"
      :placeholder="dialogState.placeholder"
      :confirm-text="dialogState.confirmText"
      :danger="dialogState.danger"
      @confirm="onDialogConfirm"
      @cancel="dialogState = null"
    />
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, ref } from 'vue';
import { api, ApiError, setRequestSuccessHandler, setUnauthorizedHandler } from './api/client';
import AccountSecurityModal from './components/AccountSecurityModal.vue';
import AuditModal from './components/AuditModal.vue';
import DialogModal from './components/DialogModal.vue';
import HelpModal from './components/HelpModal.vue';
import ImportExportModal from './components/ImportExportModal.vue';
import LoginView from './components/LoginView.vue';
import QuickConnectModal from './components/QuickConnectModal.vue';
import SessionModal from './components/SessionModal.vue';
import SessionSidebar from './components/SessionSidebar.vue';
import SettingsModal from './components/SettingsModal.vue';
import TerminalStage from './components/TerminalStage.vue';
import TopToolbar from './components/TopToolbar.vue';
import { adjustFontSize, resetFontSize } from './utils/terminalPrefs';
import type {
  AuthUser,
  DeviceSession,
  OpenTerminalTab,
  QuickCommand,
  QuickConnectPayload,
  SessionGroup,
  SplitMode,
} from './types';

const loadingAuth = ref(true);
const initialized = ref(true);
const require2FA = ref(false);
const currentUser = ref<AuthUser | null>(null);
const bannerError = ref('');
const bootstrapError = ref('');

const groups = ref<SessionGroup[]>([]);
const sessions = ref<DeviceSession[]>([]);
const quickCommands = ref<QuickCommand[]>([]);

const splitMode = ref<SplitMode>('1x1');
const focusedPane = ref(0);
const multiExecEnabled = ref(false);
const openTabs = ref<OpenTerminalTab[]>([]);
const activeTabByPane = reactive<Record<number, string>>({});

const showSessionModal = ref(false);
const editingSession = ref<DeviceSession | null>(null);
const cloningSession = ref<DeviceSession | null>(null);
const defaultSessionGroupId = ref<number | null>(null);
const showQuickConnect = ref(false);
const showImportExport = ref(false);
const showAudit = ref(false);
const showSettings = ref(false);
const showAccount = ref(false);
const showHelp = ref(false);
const terminalStageRef = ref<InstanceType<typeof TerminalStage> | null>(null);

interface DialogState {
  mode: 'confirm' | 'prompt';
  title: string;
  message?: string;
  inputLabel?: string;
  initialValue?: string;
  placeholder?: string;
  confirmText?: string;
  danger?: boolean;
  onConfirm: (value: string) => Promise<void>;
}
const dialogState = ref<DialogState | null>(null);

let tabCounter = 1;

async function bootstrap() {
  loadingAuth.value = true;
  bootstrapError.value = '';
  try {
    const status = await api.authStatus();
    initialized.value = status.initialized;
    require2FA.value = status.require_2fa;
    currentUser.value = status.authenticated && status.user ? status.user : null;
    if (currentUser.value && (!require2FA.value || currentUser.value.totp_enabled)) {
      await loadInventory();
    }
  } catch (err) {
    bootstrapError.value = err instanceof ApiError ? err.message : '无法加载认证状态，请检查网络或稍后再试';
  } finally {
    loadingAuth.value = false;
  }
}

async function loadInventory() {
  try {
    const [gRes, sRes, cRes] = await Promise.all([api.listGroups(), api.listSessions(), api.listCommands()]);
    groups.value = gRes.groups;
    sessions.value = sRes.sessions;
    quickCommands.value = cRes.commands;
  } catch (err) {
    bannerError.value = err instanceof ApiError ? err.message : '加载设备列表失败';
  }
}

async function loadQuickCommands() {
  try {
    const cRes = await api.listCommands();
    quickCommands.value = cRes.commands;
  } catch (err) {
    bannerError.value = err instanceof ApiError ? err.message : '加载快捷命令失败';
  }
}

function clearAuthenticatedSessionState() {
  openTabs.value = [];
  for (const k of Object.keys(activeTabByPane)) {
    delete activeTabByPane[Number(k)];
  }
  groups.value = [];
  sessions.value = [];
  quickCommands.value = [];
  multiExecEnabled.value = false;
  focusedPane.value = 0;
  showSessionModal.value = false;
  editingSession.value = null;
  cloningSession.value = null;
  defaultSessionGroupId.value = null;
  showQuickConnect.value = false;
  showImportExport.value = false;
  showAudit.value = false;
  showSettings.value = false;
  showAccount.value = false;
  showHelp.value = false;
  dialogState.value = null;
  bannerError.value = '';
  currentUser.value = null;
}

async function onAuthenticated(user: AuthUser) {
  initialized.value = true;
  bootstrapError.value = '';
  currentUser.value = user;
  if (!require2FA.value || user.totp_enabled) {
    await loadInventory();
  }
}

async function onUserUpdated(user: AuthUser) {
  const became2FAEnabled = !currentUser.value?.totp_enabled && user.totp_enabled;
  currentUser.value = user;
  if (became2FAEnabled && require2FA.value) {
    bannerError.value = '';
    await loadInventory();
  }
}

async function handleLogout() {
  try {
    await api.logout();
  } catch {
    // ignore
  }
  clearAuthenticatedSessionState();
}

function openNewSessionModal(groupId: number | null = null) {
  editingSession.value = null;
  cloningSession.value = null;
  defaultSessionGroupId.value = groupId;
  showSessionModal.value = true;
}

function openCloneSessionModal(sess: DeviceSession) {
  editingSession.value = null;
  cloningSession.value = sess;
  defaultSessionGroupId.value = sess.group_id;
  showSessionModal.value = true;
}

function openEditSessionModal(sess: DeviceSession) {
  editingSession.value = sess;
  cloningSession.value = null;
  defaultSessionGroupId.value = sess.group_id;
  showSessionModal.value = true;
}

async function onSessionSaved() {
  showSessionModal.value = false;
  await loadInventory();
}

function handleNewGroup(parentId: number | null = null) {
  dialogState.value = {
    mode: 'prompt',
    title: parentId ? '新建子分组' : '新建设备分组',
    inputLabel: '分组名称',
    initialValue: '',
    placeholder: '例如：核心交换机 / 接入层',
    confirmText: '创建',
    onConfirm: async (name: string) => {
      try {
        await api.createGroup({ name, parent_id: parentId });
        await loadInventory();
      } catch (err) {
        bannerError.value = err instanceof ApiError ? err.message : '创建分组失败';
      }
    },
  };
}

function handleEditGroup(group: SessionGroup) {
  dialogState.value = {
    mode: 'prompt',
    title: '重命名分组',
    inputLabel: '分组名称',
    initialValue: group.name,
    placeholder: '输入分组名称',
    confirmText: '保存',
    onConfirm: async (name: string) => {
      try {
        await api.updateGroup(group.id, {
          name,
          parent_id: group.parent_id,
          sort_order: group.sort_order,
        });
        await loadInventory();
      } catch (err) {
        bannerError.value = err instanceof ApiError ? err.message : '修改分组失败';
      }
    },
  };
}

function handleDeleteGroup(group: SessionGroup) {
  dialogState.value = {
    mode: 'confirm',
    title: '确认删除分组',
    message: `确定删除分组 "${group.name}"？（其子分组将被级联删除，组内设备将保留并移至「未分组会话」）`,
    confirmText: '确认删除',
    danger: true,
    onConfirm: async () => {
      try {
        await api.deleteGroup(group.id);
        await loadInventory();
      } catch (err) {
        bannerError.value = err instanceof ApiError ? err.message : '删除分组失败';
      }
    },
  };
}

function handleDeleteSession(sess: DeviceSession) {
  dialogState.value = {
    mode: 'confirm',
    title: '确认删除设备会话',
    message: `确定删除设备会话 "${sess.name}" (${sess.protocol.toUpperCase()} ${sess.host}:${sess.port})？`,
    confirmText: '确认删除',
    danger: true,
    onConfirm: async () => {
      try {
        await api.deleteSession(sess.id);
        await loadInventory();
      } catch (err) {
        bannerError.value = err instanceof ApiError ? err.message : '删除设备失败';
      }
    },
  };
}

function handleBatchDeleteSessions(sessionIds: number[]) {
  if (sessionIds.length === 0) return;
  dialogState.value = {
    mode: 'confirm',
    title: '确认批量删除设备会话',
    message: `确定永久删除已选中的 ${sessionIds.length} 台设备会话？此操作不可恢复。`,
    confirmText: `确认删除 (${sessionIds.length})`,
    danger: true,
    onConfirm: async () => {
      bannerError.value = '';
      try {
        await api.batchDeleteSessions(sessionIds);
        await loadInventory();
      } catch (err) {
        bannerError.value = err instanceof ApiError ? err.message : '批量删除设备失败';
      }
    },
  };
}

async function handleBatchMoveSessions(sessionIds: number[], groupId: number | null) {
  if (sessionIds.length === 0) return;
  bannerError.value = '';
  try {
    await api.batchMoveSessions(sessionIds, groupId);
    await loadInventory();
  } catch (err) {
    bannerError.value = err instanceof ApiError ? err.message : '批量移动设备分组失败';
  }
}

async function handleMoveGroup(groupId: number, parentId: number | null) {
  bannerError.value = '';
  try {
    await api.moveGroup(groupId, parentId);
    await loadInventory();
  } catch (err) {
    bannerError.value = err instanceof ApiError ? err.message : '移动分组层级失败';
  }
}

async function handleMoveSession(sessionId: number, groupId: number | null) {
  bannerError.value = '';
  try {
    await api.moveSession(sessionId, groupId);
    await loadInventory();
  } catch (err) {
    bannerError.value = err instanceof ApiError ? err.message : '移动设备分组失败';
  }
}

async function onDialogConfirm(val: string) {
  const current = dialogState.value;
  dialogState.value = null;
  if (current) {
    await current.onConfirm(val);
  }
}

function openTerminalTab(meta: {
  title: string;
  protocol: OpenTerminalTab['protocol'];
  host: string;
  port: number;
  encoding: OpenTerminalTab['encoding'];
  legacySsh: boolean;
  notes: string;
  ticket: string;
  sourceSessionId?: number;
  quickSpec?: QuickConnectPayload;
  paneIndex?: number;
}) {
  const maxPanes = splitMode.value === '2x2' ? 4 : splitMode.value === '1x1' ? 1 : 2;
  const targetPane =
    typeof meta.paneIndex === 'number' && meta.paneIndex < maxPanes
      ? meta.paneIndex
      : focusedPane.value < maxPanes
        ? focusedPane.value
        : 0;
  const tabId = `tab-${tabCounter++}`;

  openTabs.value.push({
    tabId,
    title: meta.title,
    protocol: meta.protocol,
    host: meta.host,
    port: meta.port,
    encoding: meta.encoding,
    legacySsh: meta.legacySsh,
    notes: meta.notes,
    ticket: meta.ticket,
    sourceSessionId: meta.sourceSessionId,
    quickSpec: meta.quickSpec,
    paneIndex: targetPane,
    state: 'connecting',
    multiExecSelected: true,
  });
  activeTabByPane[targetPane] = tabId;
  terminalStageRef.value?.focusTabTerminal(tabId);
}

async function connectSavedSession(sess: DeviceSession) {
  bannerError.value = '';
  try {
    const res = await api.createTicketFromSession(sess.id);
    openTerminalTab({
      title: sess.name,
      protocol: sess.protocol,
      host: sess.host,
      port: sess.port,
      encoding: sess.encoding,
      legacySsh: sess.legacy_ssh,
      notes: sess.notes,
      ticket: res.ticket,
      sourceSessionId: sess.id,
    });
  } catch (err) {
    bannerError.value = err instanceof ApiError ? err.message : '创建终端连接失败';
  }
}

function onQuickConnected(payload: { ticket: string; spec: QuickConnectPayload }) {
  showQuickConnect.value = false;
  openTerminalTab({
    title: payload.spec.name || `${payload.spec.host} (${payload.spec.protocol.toUpperCase()})`,
    protocol: payload.spec.protocol,
    host: payload.spec.host,
    port: payload.spec.port,
    encoding: payload.spec.encoding,
    legacySsh: payload.spec.legacy_ssh,
    notes: payload.spec.notes || '',
    ticket: payload.ticket,
    quickSpec: { ...payload.spec },
  });
}

async function issueTicketForTab(tab: OpenTerminalTab): Promise<string> {
  if (tab.sourceSessionId) {
    const res = await api.createTicketFromSession(tab.sourceSessionId);
    return res.ticket;
  }
  if (tab.quickSpec) {
    const res = await api.createTicketQuick(tab.quickSpec);
    return res.ticket;
  }
  throw new Error('Missing connection source for tab');
}

const reconnectingTabs = new Set<string>();

async function reconnectTab(tabId: string) {
  const tab = openTabs.value.find((t) => t.tabId === tabId);
  if (!tab || reconnectingTabs.has(tabId)) return;
  reconnectingTabs.add(tabId);
  try {
    const ticket = await issueTicketForTab(tab);
    tab.ticket = ticket;
    terminalStageRef.value?.reconnectTabWithTicket(tabId, ticket);
  } catch (err) {
    bannerError.value = err instanceof ApiError ? err.message : '重连申请票据失败';
  } finally {
    reconnectingTabs.delete(tabId);
  }
}

async function duplicateTab(tabId: string) {
  const tab = openTabs.value.find((t) => t.tabId === tabId);
  if (!tab) return;
  try {
    const ticket = await issueTicketForTab(tab);
    openTerminalTab({
      title: tab.title,
      protocol: tab.protocol,
      host: tab.host,
      port: tab.port,
      encoding: tab.encoding,
      legacySsh: tab.legacySsh,
      notes: tab.notes,
      ticket,
      sourceSessionId: tab.sourceSessionId,
      quickSpec: tab.quickSpec ? { ...tab.quickSpec } : undefined,
      paneIndex: tab.paneIndex,
    });
  } catch (err) {
    bannerError.value = err instanceof ApiError ? err.message : '复制标签页失败';
  }
}

function closeTab(tabId: string) {
  const idx = openTabs.value.findIndex((t) => t.tabId === tabId);
  if (idx === -1) return;
  const removed = openTabs.value[idx];
  openTabs.value.splice(idx, 1);

  if (activeTabByPane[removed.paneIndex] === tabId) {
    const fallback = openTabs.value.find((t) => t.paneIndex === removed.paneIndex);
    if (fallback) {
      activeTabByPane[removed.paneIndex] = fallback.tabId;
    } else {
      delete activeTabByPane[removed.paneIndex];
    }
  }
}

function closeOtherTabs(tabId: string) {
  const keep = openTabs.value.find((t) => t.tabId === tabId);
  if (!keep) return;
  openTabs.value = [keep];
  for (const k of Object.keys(activeTabByPane)) {
    delete activeTabByPane[Number(k)];
  }
  activeTabByPane[keep.paneIndex] = keep.tabId;
  focusedPane.value = keep.paneIndex;
}

function closeAllTabs() {
  openTabs.value = [];
  for (const k of Object.keys(activeTabByPane)) {
    delete activeTabByPane[Number(k)];
  }
}

function moveTabPane(tabId: string, paneIndex: number) {
  const tab = openTabs.value.find((t) => t.tabId === tabId);
  if (!tab) return;
  const prevPane = tab.paneIndex;
  tab.paneIndex = paneIndex;
  activeTabByPane[paneIndex] = tab.tabId;
  focusedPane.value = paneIndex;
  if (activeTabByPane[prevPane] === tabId) {
    const nextInPrev = openTabs.value.find((t) => t.paneIndex === prevPane);
    if (nextInPrev) {
      activeTabByPane[prevPane] = nextInPrev.tabId;
    } else {
      delete activeTabByPane[prevPane];
    }
  }
}

function changeSplitMode(mode: SplitMode) {
  splitMode.value = mode;
  const maxPanes = mode === '2x2' ? 4 : mode === '1x1' ? 1 : 2;
  if (focusedPane.value >= maxPanes) {
    focusedPane.value = 0;
  }
  for (const tab of openTabs.value) {
    if (tab.paneIndex >= maxPanes) {
      tab.paneIndex = 0;
      if (!activeTabByPane[0]) {
        activeTabByPane[0] = tab.tabId;
      }
    }
  }
}

function updateTabState(tabId: string, state: OpenTerminalTab['state']) {
  const tab = openTabs.value.find((t) => t.tabId === tabId);
  if (tab) {
    tab.state = state;
  }
}

function markTabLegacyEnabled(tabId: string) {
  const tab = openTabs.value.find((t) => t.tabId === tabId);
  if (tab) {
    tab.legacySsh = true;
    if (tab.quickSpec) {
      tab.quickSpec.legacy_ssh = true;
    }
  }
}

function toggleTabMultiExec(tabId: string) {
  const tab = openTabs.value.find((t) => t.tabId === tabId);
  if (tab) {
    tab.multiExecSelected = !tab.multiExecSelected;
  }
}

function selectAllMultiExec(checked: boolean) {
  for (const tab of openTabs.value) {
    tab.multiExecSelected = checked;
  }
}

function hasOpenModal(): boolean {
  return Boolean(
    showSessionModal.value ||
      showQuickConnect.value ||
      showImportExport.value ||
      showAudit.value ||
      showSettings.value ||
      showAccount.value ||
      showHelp.value ||
      dialogState.value,
  );
}

function getFocusedActiveTab(): OpenTerminalTab | undefined {
  const maxPanes = splitMode.value === '2x2' ? 4 : splitMode.value === '1x1' ? 1 : 2;
  const paneIdx = focusedPane.value < maxPanes ? focusedPane.value : 0;
  const paneTabs = openTabs.value.filter((t) => (t.paneIndex < maxPanes ? t.paneIndex : 0) === paneIdx);
  const activeId = activeTabByPane[paneIdx] || paneTabs[0]?.tabId;
  return activeId ? paneTabs.find((t) => t.tabId === activeId) : undefined;
}

function handleGlobalKeydown(e: KeyboardEvent) {
  if (!currentUser.value) return;
  const key = e.key.toLowerCase();
  const ctrlOrMeta = e.ctrlKey || e.metaKey;

  // Smart Ctrl+R when terminal tabs exist: prevent accidental browser reload;
  // if active tab is disconnected, reconnect it immediately; if connected & inside terminal, allow bash \x12.
  if (ctrlOrMeta && !e.altKey && !e.shiftKey && key === 'r' && openTabs.value.length > 0 && !hasOpenModal()) {
    e.preventDefault();
    const activeTab = getFocusedActiveTab();
    if (activeTab && (activeTab.state === 'closed' || activeTab.state === 'error')) {
      e.stopPropagation();
      if (!e.repeat) {
        void reconnectTab(activeTab.tabId);
      }
      return;
    }
    const target = e.target as HTMLElement | null;
    const inTerminal = Boolean(target?.closest('.terminal-instance'));
    if (!inTerminal) {
      e.stopPropagation();
      if (!e.repeat) {
        terminalStageRef.value?.showHudNotice('当前会话在线（强制重连请按 Alt+R，刷新页面请按 F5）');
      }
    }
    return;
  }

  if (
    ctrlOrMeta &&
    !e.altKey &&
    !e.shiftKey &&
    (e.key === '=' ||
      e.key === '+' ||
      e.key === '-' ||
      e.key === '_' ||
      e.key === '0' ||
      e.code === 'Equal' ||
      e.code === 'Minus' ||
      e.code === 'Digit0' ||
      e.code === 'NumpadAdd' ||
      e.code === 'NumpadSubtract' ||
      e.code === 'Numpad0')
  ) {
    e.preventDefault();
    e.stopPropagation();
    if (e.key === '0' || e.code === 'Digit0' || e.code === 'Numpad0') {
      const size = resetFontSize();
      terminalStageRef.value?.showHudNotice(`终端字号已重置: ${size}px`);
    } else if (e.key === '-' || e.key === '_' || e.code === 'Minus' || e.code === 'NumpadSubtract') {
      const size = adjustFontSize(-1);
      terminalStageRef.value?.showHudNotice(`终端字号: ${size}px`);
    } else {
      const size = adjustFontSize(1);
      terminalStageRef.value?.showHudNotice(`终端字号: ${size}px`);
    }
    return;
  }

  if (ctrlOrMeta && e.shiftKey && !e.altKey && key === 'f') {
    e.preventDefault();
    e.stopPropagation();
    terminalStageRef.value?.toggleFocusedSearch();
    return;
  }

  if (e.key === 'F1') {
    e.preventDefault();
    showHelp.value = !showHelp.value;
    return;
  }
  if (!e.altKey || ctrlOrMeta) return;

  if (key === 'f') {
    e.preventDefault();
    e.stopPropagation();
    terminalStageRef.value?.toggleFocusedSearch();
    return;
  }
  if (key === 'h') {
    e.preventDefault();
    showHelp.value = !showHelp.value;
    return;
  }
  if (key === 'q') {
    e.preventDefault();
    showQuickConnect.value = true;
    return;
  }
  if (key === 'm') {
    e.preventDefault();
    multiExecEnabled.value = !multiExecEnabled.value;
    return;
  }

  const maxPanes = splitMode.value === '2x2' ? 4 : splitMode.value === '1x1' ? 1 : 2;
  const paneIdx = focusedPane.value < maxPanes ? focusedPane.value : 0;
  const paneTabs = openTabs.value.filter((t) => (t.paneIndex < maxPanes ? t.paneIndex : 0) === paneIdx);

  if (key === 'r') {
    e.preventDefault();
    e.stopPropagation();
    if (!e.repeat) {
      const activeId = activeTabByPane[paneIdx] || paneTabs[0]?.tabId;
      if (activeId) void reconnectTab(activeId);
    }
    return;
  }

  if (key === 'w') {
    e.preventDefault();
    const activeId = activeTabByPane[paneIdx] || paneTabs[0]?.tabId;
    if (activeId) closeTab(activeId);
    return;
  }

  if (key >= '1' && key <= '9') {
    const idx = Number(key) - 1;
    if (paneTabs[idx]) {
      e.preventDefault();
      activeTabByPane[paneIdx] = paneTabs[idx].tabId;
      terminalStageRef.value?.focusTabTerminal(paneTabs[idx].tabId);
    }
  }
}

onMounted(() => {
  setUnauthorizedHandler(() => {
    if (currentUser.value) {
      clearAuthenticatedSessionState();
      bootstrapError.value = '登录状态已过期，请重新登录';
    }
  });
  setRequestSuccessHandler(() => {
    if (bannerError.value) {
      bannerError.value = '';
    }
  });
  void bootstrap();
  window.addEventListener('keydown', handleGlobalKeydown, { capture: true });
});

onBeforeUnmount(() => {
  setUnauthorizedHandler(null);
  setRequestSuccessHandler(null);
  window.removeEventListener('keydown', handleGlobalKeydown, { capture: true });
});
</script>
