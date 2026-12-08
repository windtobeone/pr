<template>
  <div class="modal-backdrop" @click.self="$emit('close')" @keydown.esc.prevent="$emit('close')">
    <div class="modal-card wide" style="max-width: 780px">
      <div class="modal-header">
        <h3>⇄ 批量导入 / 导出设备会话</h3>
        <button class="icon-btn" type="button" @click="$emit('close')">✕</button>
      </div>

      <div class="modal-body">
        <div v-if="errorMsg" class="alert-error">{{ errorMsg }}</div>
        <div v-if="infoMsg" class="alert-info">{{ infoMsg }}</div>

        <!-- Export Section -->
        <div style="border: 1px solid var(--border-subtle); border-radius: 8px; padding: 12px; display: flex; flex-direction: column; gap: 8px">
          <strong>1. 导出设备清单（密码与私钥自动脱敏，安全备份）</strong>
          <div style="display: flex; gap: 8px; flex-wrap: wrap">
            <button class="btn btn-sm" type="button" @click="exportJSON">导出 JSON 备份</button>
            <button class="btn btn-sm" type="button" @click="exportCSV">导出 CSV 表格 (Excel 兼容)</button>
            <button class="btn btn-sm" type="button" @click="downloadTemplate">下载 CSV 导入模板</button>
          </div>
        </div>

        <!-- Import Section -->
        <div style="border: 1px solid var(--border-subtle); border-radius: 8px; padding: 12px; display: flex; flex-direction: column; gap: 10px">
          <div style="display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap">
            <div>
              <strong>2. 批量导入设备</strong>
              <div style="font-size: 11.5px; color: var(--text-secondary); margin-top: 2px">
                支持 CSV 表格或 JSON；分组路径用 <code>/</code> 分隔多级目录（如 <code>核心机房/汇聚层</code>），留空则归入未分组。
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
            rows="6"
            :placeholder="textareaPlaceholder"
          ></textarea>

          <div style="display: flex; align-items: center; justify-content: space-between; font-size: 12px; color: var(--text-secondary)">
            <span>
              当前解析预览：<strong>{{ parsedItems.length }}</strong> 台设备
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
                {{ importing ? '导入中...' : '开始批量导入' }}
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
                <tr v-for="(item, idx) in previewSlice" :key="idx">
                  <td>{{ item.group_path || '（未分组）' }}</td>
                  <td>{{ item.name || item.host || '-' }}</td>
                  <td><code>{{ item.protocol }}</code></td>
                  <td>{{ item.host }}:{{ item.port }}</td>
                  <td>{{ item.username || '-' }}</td>
                  <td>{{ item.encoding }}</td>
                  <td>{{ item.notes || '-' }}</td>
                </tr>
                <tr v-if="parsedItems.length > previewSlice.length">
                  <td colspan="7" style="text-align: center; color: var(--text-muted)">
                    ... 另有 {{ parsedItems.length - previewSlice.length }} 台设备待导入
                  </td>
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
import { computed, ref } from 'vue';
import { api, ApiError } from '../api/client';
import { CSV_TEMPLATE_SAMPLE, exportSessionsToCSV, parseImportContent } from '../utils/csv';
import type { ImportSessionItem } from '../types';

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
  '可点击上方「填入 CSV 示例」或「填入 JSON 示例」快速开始，例如：\n' + csvExampleDisplay;

const rawText = ref('');
const errorMsg = ref('');
const infoMsg = ref('');
const importing = ref(false);
const showFormatGuide = ref(false);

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
const previewSlice = computed(() => parsedItems.value.slice(0, 8));

function fillCSVExample() {
  errorMsg.value = '';
  rawText.value = csvExampleDisplay;
}

function fillJSONExample() {
  errorMsg.value = '';
  rawText.value = jsonExampleDisplay;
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
    triggerDownload(`netops-sessions-${new Date().toISOString().slice(0, 10)}.json`, JSON.stringify(data, null, 2), 'application/json');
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
    const res = await api.importSessions(parsedItems.value);
    infoMsg.value = `导入完成：新增 ${res.created} 台设备，新建 ${res.groups_created} 个分组` +
      (res.errors.length > 0 ? `；另有 ${res.errors.length} 条失败：${res.errors.slice(0, 3).join(' | ')}` : '');
    emit('imported');
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '导入失败';
  } finally {
    importing.value = false;
  }
}
</script>
