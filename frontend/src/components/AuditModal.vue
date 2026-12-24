<template>
  <div class="modal-backdrop" @click.self="$emit('close')">
    <div class="modal-card wide">
      <div class="modal-header">
        <h3>📋 操作审计日志与终端转录 (共 {{ total }} 条)</h3>
        <button class="icon-btn" @click="$emit('close')">✕</button>
      </div>

      <div class="modal-body">
        <div style="display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap">
          <div style="display: flex; align-items: center; gap: 8px">
            <select v-model="actionFilter" class="input-field" style="width: 240px; height: 30px; line-height: 28px" @change="onFilterChange">
              <option value="">全部事件</option>
              <option value="terminal_connect">终端连接 (terminal_connect)</option>
              <option value="auth_login">登录成功 (auth_login)</option>
              <option value="auth_login_failed">登录失败 (auth_login_failed)</option>
              <option value="auth_2fa_enabled">启用 2FA</option>
              <option value="session_create">新建会话</option>
              <option value="session_update">修改会话</option>
              <option value="session_delete">删除会话</option>
              <option value="session_batch_delete">批量删除会话</option>
              <option value="session_batch_move">批量移动会话</option>
              <option value="session_import">批量导入</option>
              <option value="ssh_host_key_reset">重置 SSH 指纹</option>
            </select>
            <button class="btn btn-sm" @click="loadLogs">刷新</button>
          </div>
          <div style="display: flex; align-items: center; gap: 6px; font-size: 12px; color: var(--text-secondary)">
            <span>第 {{ currentPage }} / {{ totalPages }} 页</span>
            <button class="btn btn-sm" :disabled="offset <= 0" @click="prevPage">上一页</button>
            <button class="btn btn-sm" :disabled="offset + PAGE_SIZE >= total" @click="nextPage">下一页</button>
          </div>
        </div>

        <div v-if="errorMsg" class="alert-error">{{ errorMsg }}</div>

        <div style="max-height: 320px; overflow: auto; border: 1px solid var(--border-subtle); border-radius: 6px">
          <table class="audit-table">
            <thead>
              <tr>
                <th>时间 (UTC)</th>
                <th>用户</th>
                <th>操作</th>
                <th>目标</th>
                <th>来源 IP</th>
                <th>详情 / 耗时</th>
                <th>转录</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="log in logs" :key="log.id">
                <td>{{ formatTime(log.created_at) }}</td>
                <td>{{ log.username }}</td>
                <td><code>{{ log.action }}</code></td>
                <td>{{ log.target || '-' }}</td>
                <td>{{ log.client_ip || '-' }}</td>
                <td>{{ log.detail || '-' }}</td>
                <td>
                  <button v-if="log.transcript_path" class="btn btn-sm" @click="viewTranscript(log)">
                    查看记录
                  </button>
                  <span v-else style="color: var(--text-muted)">-</span>
                </td>
              </tr>
              <tr v-if="logs.length === 0">
                <td colspan="7" style="text-align: center; color: var(--text-muted)">暂无审计记录</td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-if="transcriptLog" style="display: flex; flex-direction: column; gap: 6px">
          <div style="display: flex; align-items: center; justify-content: space-between; gap: 8px">
            <span style="font-weight: 600; font-size: 12.5px">
              终端转录 #{{ transcriptLog.id }} — {{ transcriptLog.target }}
            </span>
            <div style="display: flex; align-items: center; gap: 6px">
              <button class="btn btn-sm" @click="showRawTranscript = !showRawTranscript">
                {{ showRawTranscript ? '切换为纯文本 (去 ANSI)' : '查看原始输出流' }}
              </button>
              <button class="btn btn-sm" @click="transcriptLog = null">关闭转录</button>
            </div>
          </div>
          <pre class="transcript-pre">{{ displayedTranscript || '（无输出内容）' }}</pre>
        </div>
      </div>

      <div class="modal-footer">
        <button class="btn" @click="$emit('close')">关闭</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { api, ApiError } from '../api/client';
import type { AuditLog } from '../types';
import { stripAnsiTranscript } from '../utils/ansiClean';

defineEmits<{
  (e: 'close'): void;
}>();

const PAGE_SIZE = 50;

const logs = ref<AuditLog[]>([]);
const total = ref(0);
const offset = ref(0);
const actionFilter = ref('');
const errorMsg = ref('');
const transcriptLog = ref<AuditLog | null>(null);
const transcriptContent = ref('');
const showRawTranscript = ref(false);

let logsReqSeq = 0;
let transcriptReqSeq = 0;

const totalPages = computed(() => Math.max(1, Math.ceil(total.value / PAGE_SIZE)));
const currentPage = computed(() => Math.floor(offset.value / PAGE_SIZE) + 1);

const displayedTranscript = computed(() => {
  if (!transcriptContent.value) return '';
  return showRawTranscript.value ? transcriptContent.value : stripAnsiTranscript(transcriptContent.value);
});

function formatTime(iso: string): string {
  return iso.replace('T', ' ').replace('Z', '').slice(0, 19);
}

async function loadLogs() {
  const reqId = ++logsReqSeq;
  errorMsg.value = '';
  try {
    const res = await api.listAuditLogs(PAGE_SIZE, offset.value, actionFilter.value);
    if (reqId !== logsReqSeq) return;
    logs.value = res.logs;
    total.value = res.total;
  } catch (err) {
    if (reqId !== logsReqSeq) return;
    errorMsg.value = err instanceof ApiError ? err.message : '加载审计日志失败';
  }
}

function onFilterChange() {
  offset.value = 0;
  void loadLogs();
}

function prevPage() {
  if (offset.value <= 0) return;
  offset.value = Math.max(0, offset.value - PAGE_SIZE);
  void loadLogs();
}

function nextPage() {
  if (offset.value + PAGE_SIZE >= total.value) return;
  offset.value += PAGE_SIZE;
  void loadLogs();
}

async function viewTranscript(log: AuditLog) {
  const reqId = ++transcriptReqSeq;
  transcriptLog.value = log;
  transcriptContent.value = '加载中...';
  try {
    const res = await api.getTranscript(log.id);
    if (reqId !== transcriptReqSeq) return;
    transcriptContent.value = res.content;
  } catch (err) {
    if (reqId !== transcriptReqSeq) return;
    transcriptContent.value = err instanceof ApiError ? err.message : '加载转录失败';
  }
}

onMounted(loadLogs);
</script>

