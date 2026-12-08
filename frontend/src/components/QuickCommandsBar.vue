<template>
  <div class="quickbar">
    <div class="quickbar-left">
      <button
        class="icon-btn"
        :title="terminalPrefs.quickBarOpen ? '收起常用命令栏' : '展开常用命令栏'"
        @click="terminalPrefs.quickBarOpen = !terminalPrefs.quickBarOpen"
      >
        ⚡ {{ terminalPrefs.quickBarOpen ? '▾' : '▸' }}
      </button>

      <template v-if="terminalPrefs.quickBarOpen">
        <select v-model="selectedCategory" class="input-field quickbar-cat">
          <option value="">全部分类</option>
          <option v-for="cat in categories" :key="cat" :value="cat">{{ cat }}</option>
        </select>

        <div class="quickbar-pills">
          <button
            v-for="cmd in filteredCommands"
            :key="cmd.id"
            class="quick-cmd-pill"
            :title="`${cmd.command}${cmd.append_newline ? ' (+Enter)' : ''}`"
            @click="$emit('execute', cmd)"
          >
            {{ cmd.name }}
          </button>
          <span v-if="filteredCommands.length === 0" style="color: var(--text-muted); font-size: 11px">
            暂无命令，点击右侧「管理」添加
          </span>
        </div>
      </template>
      <span v-else style="font-size: 11px; color: var(--text-muted)">常用命令栏已折叠</span>
    </div>

    <div class="quickbar-right">
      <button class="btn btn-sm" style="height: 24px; font-size: 11px" @click="showManager = true">
        ⚙ 管理命令 ({{ commands.length }})
      </button>
    </div>

    <!-- Quick Commands Manager Modal -->
    <div v-if="showManager" class="modal-backdrop" @click.self="closeManager" @keydown.esc.prevent="closeManager">
      <div class="modal-card wide" style="max-width: 720px">
        <div class="modal-header">
          <h3>⚡ 管理常用快捷命令</h3>
          <button class="icon-btn" type="button" @click="closeManager">✕</button>
        </div>

        <div class="modal-body">
          <div v-if="errMsg" class="alert-error">{{ errMsg }}</div>

          <form class="form-grid" novalidate @submit.prevent="saveCommand">
            <div class="form-group">
              <label>按钮名称</label>
              <input v-model="form.name" class="input-field" placeholder="如：华为查看版本" />
            </div>
            <div class="form-group">
              <label>分类</label>
              <input v-model="form.category" class="input-field" placeholder="华为/H3C / 思科 / Linux / 通用" />
            </div>
            <div class="form-group full">
              <label>发送命令正文</label>
              <input v-model="form.command" class="input-field" placeholder="如：display version" />
            </div>
            <div class="form-group full" style="flex-direction: row; align-items: center; justify-content: space-between">
              <label class="checkbox-row">
                <input v-model="form.append_newline" type="checkbox" />
                <span>发送后自动追加回车 (Enter)</span>
              </label>
              <div style="display: flex; gap: 6px">
                <button v-if="editingId" class="btn btn-sm" type="button" @click="resetForm">取消编辑</button>
                <button class="btn btn-primary btn-sm" type="submit">{{ editingId ? '保存修改' : '添加命令' }}</button>
              </div>
            </div>
          </form>

          <div style="max-height: 260px; overflow: auto; border: 1px solid var(--border-subtle); border-radius: 6px">
            <table class="audit-table">
              <thead>
                <tr>
                  <th>名称</th>
                  <th>分类</th>
                  <th>命令内容</th>
                  <th>回车</th>
                  <th style="width: 110px">操作</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="cmd in commands" :key="cmd.id">
                  <td>{{ cmd.name }}</td>
                  <td><span class="mini-tag">{{ cmd.category }}</span></td>
                  <td><code>{{ cmd.command }}</code></td>
                  <td>{{ cmd.append_newline ? '是' : '否' }}</td>
                  <td>
                    <button class="icon-btn" title="编辑" @click="startEdit(cmd)">✎</button>
                    <button class="icon-btn danger" title="删除" @click="removeCommand(cmd.id)">✕</button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <div class="modal-footer">
          <button class="btn" type="button" @click="closeManager">关闭</button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue';
import { api, ApiError } from '../api/client';
import type { QuickCommand } from '../types';
import { terminalPrefs } from '../utils/terminalPrefs';

const props = defineProps<{
  commands: QuickCommand[];
}>();

const emit = defineEmits<{
  (e: 'execute', cmd: QuickCommand): void;
  (e: 'refresh'): void;
}>();

const selectedCategory = ref('');
const showManager = ref(false);
const editingId = ref<number | null>(null);
const errMsg = ref('');

const form = reactive({
  name: '',
  command: '',
  category: '通用',
  append_newline: true,
});

const categories = computed(() => {
  const set = new Set<string>();
  for (const c of props.commands) {
    if (c.category) set.add(c.category);
  }
  return Array.from(set);
});

const filteredCommands = computed(() => {
  if (!selectedCategory.value) return props.commands;
  return props.commands.filter((c) => c.category === selectedCategory.value);
});

function resetForm() {
  editingId.value = null;
  form.name = '';
  form.command = '';
  form.category = '通用';
  form.append_newline = true;
  errMsg.value = '';
}

function closeManager() {
  showManager.value = false;
  resetForm();
}

function startEdit(cmd: QuickCommand) {
  editingId.value = cmd.id;
  form.name = cmd.name;
  form.command = cmd.command;
  form.category = cmd.category;
  form.append_newline = cmd.append_newline;
}

async function saveCommand() {
  if (!form.name.trim() || !form.command.trim()) {
    errMsg.value = '请填写按钮名称和命令正文';
    return;
  }
  errMsg.value = '';
  try {
    if (editingId.value) {
      await api.updateCommand(editingId.value, form);
    } else {
      await api.createCommand(form);
    }
    resetForm();
    emit('refresh');
  } catch (err) {
    errMsg.value = err instanceof ApiError ? err.message : '保存失败';
  }
}

async function removeCommand(id: number) {
  try {
    await api.deleteCommand(id);
    emit('refresh');
  } catch (err) {
    errMsg.value = err instanceof ApiError ? err.message : '删除失败';
  }
}
</script>
