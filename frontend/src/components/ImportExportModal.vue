<template>
  <div class="modal-backdrop" @click.self="$emit('close')" @keydown.esc.prevent="$emit('close')">
    <div class="modal-card wide" style="max-width: 680px">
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
            <strong>2. 批量导入（支持 CSV 或 JSON，按 <code>group_path</code> 如 <code>机房/核心</code> 自动建组）</strong>
            <label class="btn btn-sm" style="cursor: pointer">
              选择 CSV / JSON 文件
              <input type="file" accept=".csv,.json,.txt" style="display: none" @change="onFilePicked" />
            </label>
          </div>

          <textarea
            v-model="rawText"
            class="input-field"
            rows="7"
            placeholder="粘贴 CSV 或 JSON 内容，或点击右上角选择本地文件..."
          ></textarea>

          <div style="display: flex; align-items: center; justify-content: space-between; font-size: 12px; color: var(--text-secondary)">
            <span>当前解析预览：<strong>{{ previewCount }}</strong> 台设备</span>
            <button class="btn btn-primary btn-sm" type="button" :disabled="importing || previewCount === 0" @click="runImport">
              {{ importing ? '导入中...' : '开始批量导入' }}
            </button>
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

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'imported'): void;
}>();

const rawText = ref('');
const errorMsg = ref('');
const infoMsg = ref('');
const importing = ref(false);

const parsedItems = computed(() => {
  try {
    return parseImportContent(rawText.value);
  } catch {
    return [];
  }
});

const previewCount = computed(() => parsedItems.value.length);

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
  let items;
  try {
    items = parseImportContent(rawText.value);
  } catch {
    errorMsg.value = '内容格式解析失败，请检查 JSON 或 CSV 格式';
    return;
  }
  if (items.length === 0) {
    errorMsg.value = '未解析到有效的设备记录';
    return;
  }
  importing.value = true;
  try {
    const res = await api.importSessions(items);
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
