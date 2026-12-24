<template>
  <div class="modal-backdrop" @click.self="$emit('close')" @keydown.esc.prevent="$emit('close')">
    <div class="modal-card wide" style="max-width: 860px">
      <div class="modal-header">
        <h3>⇄ 批量导入 / 导出与文件反向同步</h3>
        <button class="icon-btn" type="button" @click="$emit('close')">✕</button>
      </div>

      <div class="modal-body">
        <div v-if="errorMsg" class="alert-error">{{ errorMsg }}</div>
        <div v-if="infoMsg" class="alert-info">{{ infoMsg }}</div>

        <!-- Export & Load Section -->
        <div
          style="border: 1px solid var(--border-subtle); border-radius: 8px; padding: 12px; display: flex; flex-direction: column; gap: 10px"
        >
          <strong>1. 导出设备清单（密码与私钥自动脱敏，安全备份）</strong>
          <div style="display: flex; gap: 8px; flex-wrap: wrap">
            <button class="btn btn-sm" type="button" @click="exportJSON">导出 JSON 备份</button>
            <button class="btn btn-sm" type="button" @click="exportCSV">导出 CSV 表格 (Excel 兼容)</button>
            <button class="btn btn-sm" type="button" @click="downloadTemplate">下载 CSV 导入模板</button>
            <button class="btn btn-sm" type="button" @click="loadCurrentIntoEditor('csv')">载入当前 CSV 到下方编辑</button>
            <button class="btn btn-sm" type="button" @click="loadCurrentIntoEditor('json')">载入当前 JSON 到下方编辑</button>
          </div>
        </div>

        <!-- Import Section -->
        <div
          style="border: 1px solid var(--border-subtle); border-radius: 8px; padding: 12px; display: flex; flex-direction: column; gap: 10px"
        >
          <div style="display: flex; align-items: flex-start; justify-content: space-between; gap: 10px; flex-wrap: wrap">
            <div>
              <strong>2. 批量导入 / 按 IP 智能更新设备</strong>
              <div style="font-size: 11.5px; color: var(--text-muted); margin-top: 2px">
                支持 CSV 或 JSON；分组路径用 <code>/</code> 分隔多级目录，留空归入未分组。开启按 IP 更新时，导回修改后的清单可直接原地修改名称/分组/备注等信息且保留原已存密码。
              </div>
            </div>
            <div style="display: flex; align-items: center; gap: 6px; flex-wrap: wrap">
              <button class="btn btn-sm" type="button" @click="fillCSVExample">填入 CSV 示例</button>
              <button class="btn btn-sm" type="button" @click="fillJSONExample">填入 JSON 示例</button>
              <button class="btn btn-sm" type="button" @click="showFormatGuide = !showFormatGuide">
                {{ showFormatGuide ? '收起格式示例' : '查看格式示例' }}
              </button>
              <label class="btn btn-sm" style="cursor: pointer">
                选择本地文件
                <input type="file" accept=".csv,.json,.txt" style="display: none" @change="onFilePicked" />
              </label>
            </div>
          </div>

          <label class="checkbox-row" style="font-size: 12px">
            <input v-model="upsertByHost" type="checkbox" />
            <span>
              <strong>按 IP 智能识别更新（推荐）</strong>：先按 <code>IP + 协议 + 端口</code> 匹配，未命中且库内该 IP 唯一时直接按 <code>IP</code> 更新全部信息；导入密码留空则保留原密码不清空
            </span>
          </label>

          <div
            v-if="showFormatGuide"
            style="background: var(--bg-app); border: 1px solid var(--border-subtle); border-radius: 6px; padding: 10px; display: flex; flex-direction: column; gap: 8px; font-size: 11.5px"
          >
            <div style="color: var(--text-secondary)">
              仅 <code>host</code> 必填，其余字段均有默认值（<code>protocol</code> 默认 <code>ssh</code>、<code>port</code> 默认 <code>22/23</code>、<code>encoding</code> 默认 <code>utf-8</code>；布尔值支持 <code>1/0</code> 或 <code>true/false</code>）：
            </div>
            <div>
              <div style="color: var(--text-note); font-weight: 600; margin-bottom: 3px">CSV 格式示例：</div>
              <pre class="transcript-pre" style="max-height: 110px">{{ csvExampleDisplay }}</pre>
            </div>
            <div>
              <div style="color: var(--text-note); font-weight: 600; margin-bottom: 3px">JSON 格式示例：</div>
              <pre class="transcript-pre" style="max-height: 140px">{{ jsonExampleDisplay }}</pre>
            </div>
          </div>

          <textarea
            v-model="rawText"
            class="input-field"
            rows="5"
            :placeholder="textareaPlaceholder"
          ></textarea>

          <div style="display: flex; align-items: center; justify-content: space-between; font-size: 12px; color: var(--text-secondary); flex-wrap: wrap; gap: 8px">
            <span>
              当前解析预览：<strong>{{ parsedItems.length }}</strong> 台设备
              <template v-if="parsedItems.length > 0 && upsertByHost">
                （新增 <strong style="color: var(--success-text)">{{ previewStats.create }}</strong> · 按 IP 更新
                <strong style="color: var(--warning-text)">{{ previewStats.update }}</strong>）
              </template>
              <span v-if="parseFormatError" style="color: var(--danger-text); margin-left: 8px">（{{ parseFormatError }}）</span>
            </span>
            <div style="display: flex; gap: 6px">
              <button v-if="rawText.trim()" class="btn btn-sm" type="button" @click="rawText = ''">清空</button>
              <button
                class="btn btn-primary btn-sm"
                type="button"
                :disabled="importing || parsedItems.length === 0"
                @click="runImport"
              >
                {{ importing ? '导入中...' : upsertByHost ? '开始智能导入 / 更新' : '开始纯新增导入' }}
              </button>
            </div>
          </div>

          <!-- Parsed Preview Table -->
          <div
            v-if="parsedItems.length > 0"
            style="max-height: 170px; overflow: auto; border: 1px solid var(--border-subtle); border-radius: 6px"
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
                <tr v-for="(row, idx) in previewRows" :key="idx">
                  <td>
                    <span v-if="row.matched" class="badge-2fa off" :title="`将按 IP 更新原设备: ${row.matched.name}`">
                      更新
                    </span>
                    <span v-else class="badge-2fa on">新增</span>
                  </td>
                  <td>{{ row.item.group_path || '（未分组）' }}</td>
                  <td>
                    {{ row.item.name || row.item.host || '-' }}
                    <span
                      v-if="row.matched && row.matched.name !== (row.item.name || row.item.host)"
                      style="font-size: 11px; color: var(--text-muted)"
                    >
                      (原: {{ row.matched.name }})
                    </span>
                  </td>
                  <td><code>{{ row.item.protocol }}</code></td>
                  <td>{{ row.item.host }}:{{ row.item.port }}</td>
                  <td>{{ row.item.username || '-' }}</td>
                  <td>{{ row.item.encoding }}</td>
                  <td>{{ row.item.notes || '-' }}</td>
                </tr>
                <tr v-if="parsedItems.length > previewRows.length">
                  <td colspan="8" style="text-align: center; color: var(--text-muted)">
                    ... 另有 {{ parsedItems.length - previewRows.length }} 台设备待处理
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <!-- Reverse Sync Section -->
        <div
          style="border: 1px solid var(--border-subtle); border-radius: 8px; padding: 12px; display: flex; flex-direction: column; gap: 10px"
        >
          <div style="display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap">
            <strong>3. 反向联动：左侧修改自动映射到 JSON / CSV 文件</strong>
            <span
              v-if="localSyncState.boundFileName"
              class="badge-2fa"
              :class="localSyncState.permissionState === 'granted' ? 'on' : 'off'"
            >
              {{ localSyncState.permissionState === 'granted' ? '本地自动同步中' : '需点击恢复写入授权' }}
            </span>
          </div>

          <div style="font-size: 11.5px; color: var(--text-muted); line-height: 1.5">
            • <strong>服务端自动镜像（已始终开启）</strong>：每次在左侧增删改设备、拖拽分组或批量操作，宿主机自动实时同步脱敏快照至
            <code>DATA_DIR/inventory.json</code> 与 <code>DATA_DIR/inventory.csv</code>。<br />
            • <strong>电脑本地文件直连回写（Chrome / Edge HTTPS）</strong>：绑定你电脑上的 CSV 或 JSON 后，左侧任何修改会自动覆写回该本地文件（若原文件含 <code>password</code> 列将按 IP 保留原密码不被清空）。
          </div>

          <div v-if="localSyncState.supported" style="display: flex; flex-direction: column; gap: 8px">
            <div style="display: flex; gap: 8px; flex-wrap: wrap; align-items: center">
              <button class="btn btn-sm" type="button" @click="onBindExistingLocal">🔗 绑定已有本地 CSV/JSON</button>
              <button class="btn btn-sm" type="button" @click="onBindNewLocal('csv')">💾 新建并绑定 CSV</button>
              <button class="btn btn-sm" type="button" @click="onBindNewLocal('json')">💾 新建并绑定 JSON</button>
              <template v-if="localSyncState.boundFileName">
                <button
                  v-if="localSyncState.permissionState !== 'granted'"
                  class="btn btn-primary btn-sm"
                  type="button"
                  @click="onRestorePermission"
                >
                  🔓 恢复写入授权
                </button>
                <button class="btn btn-sm" type="button" @click="onLoadFromBoundFile">⬇ 从绑定文件读取预览</button>
                <button class="btn btn-sm" type="button" :disabled="localSyncState.syncing" @click="onSyncNowToBoundFile">
                  {{ localSyncState.syncing ? '写入中...' : '⬆ 立即写回本地文件' }}
                </button>
                <button class="btn btn-danger btn-sm" type="button" @click="onUnbindLocal">解除绑定</button>
              </template>
            </div>

            <div
              v-if="localSyncState.boundFileName"
              style="display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; font-size: 12px; color: var(--text-secondary)"
            >
              <span>
                当前绑定：<code>{{ localSyncState.boundFileName }}</code>
                <span v-if="localSyncState.lastSyncedAt" style="margin-left: 8px; color: var(--text-muted)">
                  上次同步: {{ localSyncState.lastSyncedAt }}
                </span>
              </span>
              <label class="checkbox-row" style="font-size: 12px">
                <input
                  type="checkbox"
                  :checked="localSyncState.autoWriteEnabled"
                  @change="setLocalAutoWrite(($event.target as HTMLInputElement).checked)"
                />
                <span>左侧发生修改时自动实时回写</span>
              </label>
            </div>
            <div v-if="localSyncState.lastError" style="font-size: 11.5px; color: var(--danger-text)">
              本地同步提示：{{ localSyncState.lastError }}
            </div>
          </div>

          <div v-else style="font-size: 12px; color: var(--text-muted)">
            当前浏览器不支持 File System Access API 本地直接覆写（请使用桌面版 Chrome / Edge 并通过 HTTPS 访问，或直接使用上方手动导出与宿主机 <code>DATA_DIR/inventory.{json,csv}</code> 自动镜像）。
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
import { computed, ref } from 'vue';
import { api, ApiError } from '../api/client';
import {
  CSV_TEMPLATE_SAMPLE,
  exportSessionsToCSV,
  matchImportUpsertTarget,
  parseImportContent,
} from '../utils/csv';
import {
  bindExistingLocalFile,
  bindNewLocalFile,
  localSyncState,
  readBoundLocalFileText,
  restoreBoundFilePermission,
  setLocalAutoWrite,
  syncInventoryToBoundLocalFile,
  unbindLocalFile,
} from '../utils/localFileSync';
import type { DeviceSession, ImportSessionItem, SessionGroup } from '../types';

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
  '可点击上方「载入当前 CSV」「填入示例」或选择文件，修改名称/分组/备注后直接按 IP 覆盖更新...';

const rawText = ref('');
const errorMsg = ref('');
const infoMsg = ref('');
const importing = ref(false);
const showFormatGuide = ref(false);
const upsertByHost = ref(true);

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

const previewMatchedList = computed(() => {
  const hostCounts = new Map<string, number>();
  for (const item of parsedItems.value) {
    const h = item.host.trim().toLowerCase();
    if (h) hostCounts.set(h, (hostCounts.get(h) || 0) + 1);
  }
  return parsedItems.value.map((item) => {
    const h = item.host.trim().toLowerCase();
    return {
      item,
      matched: upsertByHost.value
        ? matchImportUpsertTarget(item, props.sessions, hostCounts.get(h) || 1)
        : null,
    };
  });
});

const previewStats = computed(() => {
  let create = 0;
  let update = 0;
  for (const r of previewMatchedList.value) {
    if (r.matched) update++;
    else create++;
  }
  return { create, update };
});

const previewRows = computed(() => previewMatchedList.value.slice(0, 8));

function fillCSVExample() {
  errorMsg.value = '';
  rawText.value = csvExampleDisplay;
}

function fillJSONExample() {
  errorMsg.value = '';
  rawText.value = jsonExampleDisplay;
}

function loadCurrentIntoEditor(format: 'csv' | 'json') {
  errorMsg.value = '';
  if (format === 'csv') {
    rawText.value = exportSessionsToCSV(props.groups, props.sessions).replace(/^\uFEFF/, '');
    infoMsg.value = `已将当前 ${props.sessions.length} 台设备载入编辑器（CSV 格式），直接修改后点击导入即可按 IP 原地更新`;
  } else {
    rawText.value = JSON.stringify(
      {
        version: 1,
        groups: props.groups,
        sessions: props.sessions,
      },
      null,
      2,
    );
    infoMsg.value = `已将当前 ${props.sessions.length} 台设备载入编辑器（JSON 格式），直接修改后点击导入即可按 IP 原地更新`;
  }
}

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
    const csv = exportSessionsToCSV(data.groups, data.sessions);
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
    rawText.value = String(reader.result || '');
  };
  reader.readAsText(file);
  input.value = '';
}

async function onBindExistingLocal() {
  errorMsg.value = '';
  infoMsg.value = '';
  const res = await bindExistingLocalFile();
  if (!res.ok) {
    if (res.error) errorMsg.value = res.error;
    return;
  }
  if (res.text && res.text.trim()) {
    rawText.value = res.text;
    infoMsg.value = `已绑定本地文件 ${localSyncState.boundFileName} 并载入内容；可直接点击导入同步，后续左侧所有修改也将自动回写此文件`;
  } else {
    infoMsg.value = `已绑定本地文件 ${localSyncState.boundFileName}，左侧任何设备修改都将自动回写`;
  }
}

async function onBindNewLocal(format: 'csv' | 'json') {
  errorMsg.value = '';
  infoMsg.value = '';
  const res = await bindNewLocalFile(format, props.groups, props.sessions);
  if (!res.ok) {
    if (res.error) errorMsg.value = res.error;
    return;
  }
  infoMsg.value = `已创建并绑定 ${localSyncState.boundFileName}，并已写入当前全部 ${props.sessions.length} 台设备`;
}

async function onRestorePermission() {
  errorMsg.value = '';
  const ok = await restoreBoundFilePermission();
  if (ok) {
    infoMsg.value = `已恢复 ${localSyncState.boundFileName} 的本地读写权限`;
  } else {
    errorMsg.value = '未能恢复本地文件读写权限';
  }
}

async function onLoadFromBoundFile() {
  errorMsg.value = '';
  const res = await readBoundLocalFileText();
  if (!res.ok) {
    errorMsg.value = res.error || '读取绑定文件失败';
    return;
  }
  rawText.value = res.text || '';
  infoMsg.value = `已从 ${localSyncState.boundFileName} 读取最新内容，确认预览无误后点击导入更新`;
}

async function onSyncNowToBoundFile() {
  errorMsg.value = '';
  const ok = await syncInventoryToBoundLocalFile(props.groups, props.sessions, true);
  if (ok) {
    infoMsg.value = `已将当前 ${props.sessions.length} 台设备写入 ${localSyncState.boundFileName}`;
  } else {
    errorMsg.value = localSyncState.lastError || '写入本地文件失败';
  }
}

async function onUnbindLocal() {
  await unbindLocalFile();
  infoMsg.value = '已解除本地文件绑定';
}

async function runImport() {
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
  importing.value = true;
  try {
    const mode = upsertByHost.value ? 'upsert' : 'append';
    const res = await api.importSessions(parsedItems.value, mode);
    const parts = [`新增 ${res.created} 台`];
    if (res.updated > 0) parts.push(`更新 ${res.updated} 台`);
    if (res.groups_created > 0) parts.push(`新建 ${res.groups_created} 个分组`);
    infoMsg.value =
      `导入完成：${parts.join('，')}` +
      (res.errors.length > 0 ? `；另有 ${res.errors.length} 条失败：${res.errors.slice(0, 3).join(' | ')}` : '');
    emit('imported');
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '导入失败';
  } finally {
    importing.value = false;
  }
}
</script>
