<template>
  <div class="modal-backdrop" @click.self="$emit('close')" @keydown.esc.prevent="$emit('close')">
    <div class="modal-card wide" style="max-width: 920px">
      <div class="modal-header">
        <h3>⇄ 批量编辑 / 导入与导出（在线实时联动）</h3>
        <button class="icon-btn" type="button" @click="$emit('close')">✕</button>
      </div>

      <div class="modal-body">
        <div v-if="errorMsg" class="alert-error">{{ errorMsg }}</div>
        <div v-if="infoMsg" class="alert-info">{{ infoMsg }}</div>

        <!-- Export & File Load Section -->
        <div
          style="border: 1px solid var(--border-subtle); border-radius: 8px; padding: 10px 12px; display: flex; flex-direction: column; gap: 8px"
        >
          <div style="display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap">
            <strong>1. 导出备份 / 读取外部清单</strong>
            <span style="font-size: 11px; color: var(--text-muted)">
              导出自动脱敏密码与私钥 · 宿主机同步镜像于 <code>DATA_DIR/inventory.{json,csv}</code>
            </span>
          </div>
          <div style="display: flex; gap: 8px; flex-wrap: wrap; align-items: center">
            <button class="btn btn-sm" type="button" @click="exportJSON">导出 JSON 备份</button>
            <button class="btn btn-sm" type="button" @click="exportCSV">导出 CSV 表格 (Excel 兼容)</button>
            <button class="btn btn-sm" type="button" @click="downloadTemplate">下载 CSV 模板</button>
            <label class="btn btn-sm" style="cursor: pointer">
              从本地文件导入 (.csv/.json)
              <input type="file" accept=".csv,.json,.txt" style="display: none" @change="onFilePicked" />
            </label>
          </div>
        </div>

        <!-- Live Bidirectional Editor Section -->
        <div
          style="border: 1px solid var(--border-subtle); border-radius: 8px; padding: 12px; display: flex; flex-direction: column; gap: 10px"
        >
          <div style="display: flex; align-items: flex-start; justify-content: space-between; gap: 10px; flex-wrap: wrap">
            <div>
              <strong>2. 在线联动编辑台（自动读取左侧设备树）</strong>
              <div style="font-size: 11.5px; color: var(--text-muted); margin-top: 2px">
                打开即自动将左侧分组与设备生成为可编辑文本；直接批量改名、调分组、改备注后点应用即可按 IP 原地回写并保留原密码。
              </div>
            </div>
            <div style="display: flex; align-items: center; gap: 6px; flex-wrap: wrap">
              <div class="split-group" role="group" aria-label="编辑器格式切换">
                <button
                  type="button"
                  class="split-btn"
                  :class="{ active: editorFormat === 'csv' }"
                  @click="switchEditorFormat('csv')"
                >
                  CSV 表格
                </button>
                <button
                  type="button"
                  class="split-btn"
                  :class="{ active: editorFormat === 'json' }"
                  @click="switchEditorFormat('json')"
                >
                  JSON 清单
                </button>
              </div>
              <button
                class="btn btn-sm"
                type="button"
                :disabled="sessions.length === 0"
                @click="reloadFromSidebar(true)"
              >
                ↻ 重载当前设备
              </button>
              <button class="btn btn-sm" type="button" @click="fillExample">填入示例</button>
              <button class="btn btn-sm" type="button" @click="showFormatGuide = !showFormatGuide">
                {{ showFormatGuide ? '收起说明' : '格式说明' }}
              </button>
            </div>
          </div>

          <div
            v-if="showFormatGuide"
            style="background: var(--bg-app); border: 1px solid var(--border-subtle); border-radius: 6px; padding: 10px; display: flex; flex-direction: column; gap: 8px; font-size: 11.5px"
          >
            <div style="color: var(--text-secondary)">
              仅 <code>host</code> 必填，其余字段均有默认值（<code>protocol</code> 默认 <code>ssh</code>、<code>port</code> 默认 <code>22/23</code>、<code>encoding</code> 默认 <code>utf-8</code>；布尔值支持 <code>1/0</code> 或 <code>true/false</code>；分组路径用 <code>/</code> 分隔多级目录，留空归入未分组；<code>password</code> 列留空或不写则保留原已存密码）。
            </div>
            <div>
              <div style="color: var(--text-note); font-weight: 600; margin-bottom: 3px">CSV 格式示例：</div>
              <pre class="transcript-pre" style="max-height: 96px">{{ csvExampleDisplay }}</pre>
            </div>
            <div>
              <div style="color: var(--text-note); font-weight: 600; margin-bottom: 3px">JSON 格式示例：</div>
              <pre class="transcript-pre" style="max-height: 130px">{{ jsonExampleDisplay }}</pre>
            </div>
          </div>

          <textarea
            v-model="rawText"
            class="input-field inventory-editor-textarea"
            rows="8"
            spellcheck="false"
            :placeholder="textareaPlaceholder"
          ></textarea>

          <div style="display: flex; flex-direction: column; gap: 6px">
            <label class="checkbox-row" style="font-size: 12px">
              <input v-model="upsertByHost" type="checkbox" />
              <span>
                <strong>按 IP 智能识别更新（推荐）</strong>：先按 <code>IP + 协议 + 端口</code> 匹配，未命中且库内该 IP 唯一时直接按 <code>IP</code> 原地更新全部信息；未填密码则保留原密码不清空
              </span>
            </label>

            <label
              class="checkbox-row"
              style="font-size: 12px"
              :style="{ opacity: upsertByHost ? 1 : 0.55 }"
            >
              <input v-model="pruneMissing" type="checkbox" :disabled="!upsertByHost" />
              <span>
                <strong>完全同步模式</strong>：自动删除左侧存在但上方文本中已删掉的设备
                <span
                  v-if="upsertByHost && pruneMissing && missingSessions.length > 0"
                  class="badge-2fa danger"
                  style="margin-left: 4px"
                >
                  将删除 {{ missingSessions.length }} 台
                </span>
              </span>
            </label>
          </div>

          <!-- Inline confirmation box when prune_missing will delete devices -->
          <div
            v-if="confirmingPrune && missingSessions.length > 0"
            class="alert-error"
            style="display: flex; flex-direction: column; gap: 8px"
          >
            <div>
              <strong>⚠ 确认执行完全同步？</strong> 以下 <strong>{{ missingSessions.length }}</strong> 台设备未出现在上方文本中，将被永久删除：
            </div>
            <div style="font-size: 11.5px; line-height: 1.5; max-height: 90px; overflow: auto">
              <span v-for="(s, i) in missingSessions" :key="s.id">
                <code>{{ s.name }} ({{ s.host }}:{{ s.port }})</code><template v-if="i < missingSessions.length - 1">、</template>
              </span>
            </div>
            <div style="display: flex; gap: 8px; justify-content: flex-end">
              <button class="btn btn-sm" type="button" :disabled="importing" @click="confirmingPrune = false">
                取消
              </button>
              <button class="btn btn-danger btn-sm" type="button" :disabled="importing" @click="executeImport">
                {{ importing ? '同步中...' : `确认删除这 ${missingSessions.length} 台并同步` }}
              </button>
            </div>
          </div>

          <div
            style="display: flex; align-items: center; justify-content: space-between; font-size: 12px; color: var(--text-secondary); flex-wrap: wrap; gap: 8px"
          >
            <span>
              当前解析：<strong>{{ parsedItems.length }}</strong> 台设备
              <template v-if="parsedItems.length > 0 && upsertByHost">
                （新增 <strong style="color: var(--success-text)">{{ previewStats.create }}</strong> · 变更
                <strong style="color: var(--warning-text)">{{ previewStats.changed }}</strong> · 未变
                <strong>{{ previewStats.unchanged }}</strong>
                <template v-if="pruneMissing && missingSessions.length > 0">
                  · 将删除 <strong style="color: var(--danger-text)">{{ missingSessions.length }}</strong>
                </template>
                ）
              </template>
              <span v-if="parseFormatError" style="color: var(--danger-text); margin-left: 8px">
                （{{ parseFormatError }}）
              </span>
            </span>
            <div style="display: flex; align-items: center; gap: 6px; flex-wrap: wrap">
              <div v-if="allPreviewRows.length > 0" class="split-group" role="group" aria-label="预览过滤">
                <button
                  type="button"
                  class="split-btn"
                  :class="{ active: !onlyShowDiff }"
                  @click="onlyShowDiff = false"
                >
                  全部 ({{ allPreviewRows.length }})
                </button>
                <button
                  type="button"
                  class="split-btn"
                  :class="{ active: onlyShowDiff }"
                  @click="onlyShowDiff = true"
                >
                  仅看变动 ({{ diffPreviewCount }})
                </button>
              </div>
              <button v-if="rawText.trim()" class="btn btn-sm" type="button" @click="rawText = ''">清空</button>
              <button
                class="btn btn-primary btn-sm"
                type="button"
                :disabled="importing || parsedItems.length === 0 || Boolean(parseFormatError)"
                @click="onClickApply"
              >
                {{ applyButtonText }}
              </button>
            </div>
          </div>

          <!-- Full Scrollable Parsed Preview Table (no row cap) -->
          <div
            v-if="allPreviewRows.length > 0"
            style="max-height: 260px; overflow: auto; border: 1px solid var(--border-subtle); border-radius: 6px"
          >
            <table class="audit-table">
              <thead>
                <tr>
                  <th>操作</th>
                  <th>分组路径</th>
                  <th>名称</th>
                  <th>协议</th>
                  <th>地址:端口</th>
                  <th>用户名</th>
                  <th>编码</th>
                  <th>备注</th>
                </tr>
              </thead>
              <tbody>
                <tr v-if="displayedPreviewRows.length === 0">
                  <td colspan="8" style="text-align: center; color: var(--text-muted); padding: 14px">
                    当前文本与左侧设备列表完全一致，无变动项
                  </td>
                </tr>
                <tr
                  v-for="row in displayedPreviewRows"
                  :key="row.key"
                  :style="row.action === 'delete' ? { background: 'var(--danger-bg)' } : undefined"
                >
                  <td style="white-space: nowrap">
                    <span v-if="row.action === 'create'" class="badge-2fa on">新增</span>
                    <span
                      v-else-if="row.action === 'update'"
                      class="badge-2fa off"
                      :title="`将按 IP 更新（变更字段：${row.changedFields.join('、')}）`"
                    >
                      变更
                    </span>
                    <span v-else-if="row.action === 'delete'" class="badge-2fa danger" title="完全同步模式将删除此设备">
                      将删除
                    </span>
                    <span v-else class="mini-tag" title="与现有配置一致">未变</span>
                  </td>
                  <td>{{ row.groupPath || '（未分组）' }}</td>
                  <td>
                    {{ row.name || row.host || '-' }}
                    <span
                      v-if="row.prevName && row.prevName !== (row.name || row.host)"
                      style="font-size: 11px; color: var(--text-muted)"
                    >
                      (原: {{ row.prevName }})
                    </span>
                  </td>
                  <td>
                    <code>{{ row.protocol }}</code>
                  </td>
                  <td>{{ row.host }}:{{ row.port }}</td>
                  <td>{{ row.username || '-' }}</td>
                  <td>{{ row.encoding }}</td>
                  <td>{{ row.notes || '-' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <div class="modal-footer">
        <button class="btn" type="button" @click="$emit('close')">关闭</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { api, ApiError } from '../api/client';
import {
  buildGroupPathMap,
  CSV_TEMPLATE_SAMPLE,
  exportItemsToCSV,
  exportItemsToEditableJSON,
  exportSessionsToCSV,
  exportSessionsToEditableJSON,
  matchImportUpsertTarget,
  parseImportContent,
} from '../utils/csv';
import type { DeviceSession, ImportSessionItem, SessionGroup } from '../types';

type EditorFormat = 'csv' | 'json';

const FORMAT_STORAGE_KEY = 'netops.inventoryEditorFormat';

const props = defineProps<{
  groups: SessionGroup[];
  sessions: DeviceSession[];
}>();

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'imported'): void;
}>();

const csvExampleDisplay =
  'group_path,name,protocol,host,port,username,password,legacy_ssh,encoding,telnet_auto_login,notes\n' +
  '核心机房/汇聚层,Core-SW-01,ssh,192.168.10.1,22,admin,MyPass123,1,utf-8,0,核心汇聚交换机\n' +
  '核心机房/接入层,Access-SW-02,telnet,192.168.10.2,23,netops,,0,gbk,1,老旧接入交换机';

const jsonExampleDisplay = JSON.stringify(
  [
    {
      group_path: '核心机房/汇聚层',
      name: 'Core-SW-01',
      protocol: 'ssh',
      host: '192.168.10.1',
      port: 22,
      username: 'admin',
      password: '',
      legacy_ssh: true,
      encoding: 'utf-8',
      notes: '核心汇聚交换机',
    },
    {
      group_path: '核心机房/接入层',
      name: 'Access-SW-02',
      protocol: 'telnet',
      host: '192.168.10.2',
      port: 23,
      username: 'netops',
      encoding: 'gbk',
      telnet_auto_login: true,
      notes: '老旧接入交换机',
    },
  ],
  null,
  2,
);

const textareaPlaceholder =
  '在此直接编辑 CSV 或 JSON 设备清单（也可点击上方「从本地文件导入」或「填入示例」），完成后点击右下角应用同步...';

function loadSavedFormat(): EditorFormat {
  try {
    return window.localStorage.getItem(FORMAT_STORAGE_KEY) === 'json' ? 'json' : 'csv';
  } catch {
    return 'csv';
  }
}

const editorFormat = ref<EditorFormat>(loadSavedFormat());
const rawText = ref('');
const lastGeneratedText = ref('');
const errorMsg = ref('');
const infoMsg = ref('');
const importing = ref(false);
const showFormatGuide = ref(false);
const upsertByHost = ref(true);
const pruneMissing = ref(false);
const confirmingPrune = ref(false);
const onlyShowDiff = ref(false);
const pendingAutoReload = ref(false);

const groupPathMap = computed(() => buildGroupPathMap(props.groups));

function buildCurrentSnapshotText(fmt: EditorFormat): string {
  if (props.sessions.length === 0) return '';
  if (fmt === 'json') {
    return exportSessionsToEditableJSON(props.groups, props.sessions);
  }
  return exportSessionsToCSV(props.groups, props.sessions, false);
}

function reloadFromSidebar(showHint = false) {
  errorMsg.value = '';
  confirmingPrune.value = false;
  const text = buildCurrentSnapshotText(editorFormat.value);
  rawText.value = text;
  lastGeneratedText.value = text;
  if (showHint) {
    infoMsg.value = `已从左侧设备树重新生成 ${props.sessions.length} 台设备（${editorFormat.value.toUpperCase()} 格式）`;
  }
}

onMounted(() => {
  if (props.sessions.length > 0) {
    reloadFromSidebar(false);
  }
});

watch(
  [() => props.groups, () => props.sessions],
  () => {
    if (pendingAutoReload.value) {
      pendingAutoReload.value = false;
      reloadFromSidebar(false);
    }
  },
);

watch(upsertByHost, (val) => {
  if (!val) {
    pruneMissing.value = false;
  }
  confirmingPrune.value = false;
});

watch([rawText, pruneMissing], () => {
  confirmingPrune.value = false;
});

function switchEditorFormat(next: EditorFormat) {
  if (editorFormat.value === next) return;
  errorMsg.value = '';
  try {
    window.localStorage.setItem(FORMAT_STORAGE_KEY, next);
  } catch {
    // ignore storage quota errors
  }

  const trimmed = rawText.value.trim();
  if (!trimmed || rawText.value === lastGeneratedText.value) {
    editorFormat.value = next;
    reloadFromSidebar(false);
    return;
  }

  if (parseFormatError.value) {
    errorMsg.value = '当前文本存在语法错误，请修正后再切换格式，或点击「重载当前设备」重置';
    return;
  }

  const converted =
    next === 'json'
      ? exportItemsToEditableJSON(parsedItems.value)
      : exportItemsToCSV(parsedItems.value);
  editorFormat.value = next;
  rawText.value = converted;
  lastGeneratedText.value = '';
}

function fillExample() {
  errorMsg.value = '';
  infoMsg.value = '';
  rawText.value = editorFormat.value === 'json' ? jsonExampleDisplay : csvExampleDisplay;
  lastGeneratedText.value = '';
}

const parsedResult = computed<{ items: ImportSessionItem[]; error: string }>(() => {
  if (!rawText.value.trim()) return { items: [], error: '' };
  try {
    return { items: parseImportContent(rawText.value), error: '' };
  } catch {
    return { items: [], error: '格式无法解析，请核对 JSON 语法或 CSV 表头' };
  }
});

const parsedItems = computed(() => parsedResult.value.items);
const parseFormatError = computed(() => parsedResult.value.error);

function computeChangedFields(item: ImportSessionItem, matched: DeviceSession): string[] {
  const changes: string[] = [];
  const origGroupPath = matched.group_id ? groupPathMap.value.get(matched.group_id) || '' : '';
  const nextGroupPath = item.group_path.trim().replace(/^\/+|\/+$/g, '');
  if (origGroupPath !== nextGroupPath) changes.push('分组');
  const nextName = (item.name || item.host).trim();
  if (matched.name !== nextName) changes.push('名称');
  if (matched.protocol !== item.protocol) changes.push('协议');
  if (matched.host.trim().toLowerCase() !== item.host.trim().toLowerCase()) changes.push('IP');
  if (matched.port !== item.port) changes.push('端口');
  if (matched.username !== item.username.trim()) changes.push('用户名');
  if (item.password && item.password.length > 0) changes.push('密码');
  if (matched.legacy_ssh !== Boolean(item.legacy_ssh)) changes.push('Legacy');
  if (matched.encoding !== item.encoding) changes.push('编码');
  if (matched.telnet_auto_login !== Boolean(item.telnet_auto_login)) changes.push('自动登录');
  if ((matched.notes || '') !== (item.notes || '')) changes.push('备注');
  return changes;
}

interface PreviewDisplayRow {
  key: string;
  action: 'create' | 'update' | 'unchanged' | 'delete';
  changedFields: string[];
  prevName?: string;
  groupPath: string;
  name: string;
  protocol: string;
  host: string;
  port: number;
  username: string;
  encoding: string;
  notes: string;
}

const previewMatchedList = computed(() => {
  const hostCounts = new Map<string, number>();
  for (const item of parsedItems.value) {
    const h = item.host.trim().toLowerCase();
    if (h) hostCounts.set(h, (hostCounts.get(h) || 0) + 1);
  }
  return parsedItems.value.map((item, idx) => {
    const h = item.host.trim().toLowerCase();
    const matched = upsertByHost.value
      ? matchImportUpsertTarget(item, props.sessions, hostCounts.get(h) || 1)
      : null;
    const changedFields = matched ? computeChangedFields(item, matched) : [];
    return { idx, item, matched, changedFields };
  });
});

const missingSessions = computed(() => {
  if (!upsertByHost.value || parsedItems.value.length === 0) return [];
  const matchedIds = new Set<number>();
  for (const r of previewMatchedList.value) {
    if (r.matched) matchedIds.add(r.matched.id);
  }
  return props.sessions.filter((s) => !matchedIds.has(s.id));
});

const previewStats = computed(() => {
  let create = 0;
  let changed = 0;
  let unchanged = 0;
  for (const r of previewMatchedList.value) {
    if (!r.matched) {
      create++;
    } else if (r.changedFields.length > 0) {
      changed++;
    } else {
      unchanged++;
    }
  }
  return { create, changed, unchanged };
});

const allPreviewRows = computed<PreviewDisplayRow[]>(() => {
  const rows: PreviewDisplayRow[] = previewMatchedList.value.map((r) => ({
    key: `item-${r.idx}`,
    action: !r.matched ? 'create' : r.changedFields.length > 0 ? 'update' : 'unchanged',
    changedFields: r.changedFields,
    prevName: r.matched?.name,
    groupPath: r.item.group_path,
    name: r.item.name,
    protocol: r.item.protocol,
    host: r.item.host,
    port: r.item.port,
    username: r.item.username,
    encoding: r.item.encoding,
    notes: r.item.notes,
  }));

  if (upsertByHost.value && pruneMissing.value && missingSessions.value.length > 0) {
    for (const s of missingSessions.value) {
      rows.unshift({
        key: `del-${s.id}`,
        action: 'delete',
        changedFields: [],
        groupPath: s.group_id ? groupPathMap.value.get(s.group_id) || '' : '',
        name: s.name,
        protocol: s.protocol,
        host: s.host,
        port: s.port,
        username: s.username,
        encoding: s.encoding,
        notes: s.notes,
      });
    }
  }
  return rows;
});

const diffPreviewCount = computed(() => allPreviewRows.value.filter((r) => r.action !== 'unchanged').length);

const displayedPreviewRows = computed(() => {
  if (!onlyShowDiff.value) return allPreviewRows.value;
  return allPreviewRows.value.filter((r) => r.action !== 'unchanged');
});

const applyButtonText = computed(() => {
  if (importing.value) return '同步中...';
  if (!upsertByHost.value) return '开始纯新增导入';
  if (pruneMissing.value && missingSessions.value.length > 0) {
    return `完全同步（含删除 ${missingSessions.value.length} 台）`;
  }
  return '应用修改 / 智能更新';
});

function triggerDownload(filename: string, content: string, mime: string) {
  const blob = new Blob([content], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}

async function exportJSON() {
  errorMsg.value = '';
  try {
    const data = await api.exportSessions();
    triggerDownload(
      `netops-sessions-${new Date().toISOString().slice(0, 10)}.json`,
      JSON.stringify(data, null, 2),
      'application/json',
    );
    infoMsg.value = `已导出 ${data.sessions.length} 台设备（JSON 格式，不含凭证密文）`;
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '导出失败';
  }
}

async function exportCSV() {
  errorMsg.value = '';
  try {
    const data = await api.exportSessions();
    const csv = exportSessionsToCSV(data.groups, data.sessions, true);
    triggerDownload(`netops-sessions-${new Date().toISOString().slice(0, 10)}.csv`, csv, 'text/csv;charset=utf-8');
    infoMsg.value = `已导出 ${data.sessions.length} 台设备（CSV 格式）`;
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '导出失败';
  }
}

function downloadTemplate() {
  triggerDownload('netops-import-template.csv', CSV_TEMPLATE_SAMPLE, 'text/csv;charset=utf-8');
}

function onFilePicked(e: Event) {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;
  const reader = new FileReader();
  reader.onload = () => {
    const text = String(reader.result || '');
    const trimmed = text.replace(/^\uFEFF/, '').trim();
    if (trimmed.startsWith('{') || trimmed.startsWith('[')) {
      editorFormat.value = 'json';
    } else {
      editorFormat.value = 'csv';
    }
    rawText.value = text.replace(/^\uFEFF/, '');
    lastGeneratedText.value = '';
    infoMsg.value = `已载入文件 ${file.name}，核对下方预览后点击应用即可同步`;
  };
  reader.readAsText(file);
  input.value = '';
}

function onClickApply() {
  errorMsg.value = '';
  infoMsg.value = '';
  if (parseFormatError.value) {
    errorMsg.value = parseFormatError.value;
    return;
  }
  if (parsedItems.value.length === 0) {
    errorMsg.value = '未解析到有效的设备记录';
    return;
  }
  if (upsertByHost.value && pruneMissing.value && missingSessions.value.length > 0 && !confirmingPrune.value) {
    confirmingPrune.value = true;
    return;
  }
  void executeImport();
}

async function executeImport() {
  errorMsg.value = '';
  infoMsg.value = '';
  confirmingPrune.value = false;
  importing.value = true;
  try {
    const mode = upsertByHost.value ? 'upsert' : 'append';
    const shouldPrune = upsertByHost.value && pruneMissing.value;
    const res = await api.importSessions(parsedItems.value, mode, shouldPrune);
    const parts = [`新增 ${res.created} 台`];
    if (res.updated > 0) parts.push(`更新 ${res.updated} 台`);
    if (res.deleted > 0) parts.push(`删除 ${res.deleted} 台`);
    if (res.groups_created > 0) parts.push(`新建 ${res.groups_created} 个分组`);
    infoMsg.value =
      `同步完成：${parts.join('，')}` +
      (res.errors.length > 0 ? `；另有 ${res.errors.length} 条失败：${res.errors.slice(0, 3).join(' | ')}` : '');
    if (res.errors.length === 0) {
      pendingAutoReload.value = true;
    }
    emit('imported');
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '导入同步失败';
  } finally {
    importing.value = false;
  }
}
</script>
