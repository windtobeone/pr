<template>
  <aside class="sidebar" :class="{ collapsed }">
    <div class="sidebar-header">
      <span v-if="!collapsed" class="sidebar-title">User Sessions</span>
      <div style="display: flex; align-items: center; gap: 3px">
        <button v-if="!collapsed" class="icon-btn" title="新建分组" @click="$emit('new-group')">📁+</button>
        <button v-if="!collapsed" class="icon-btn" title="新建会话" @click="$emit('new-session')">➕</button>
        <button class="icon-btn" :title="collapsed ? '展开会话树' : '折叠会话树'" @click="collapsed = !collapsed">
          {{ collapsed ? '»' : '«' }}
        </button>
      </div>
    </div>

    <template v-if="!collapsed">
      <div class="sidebar-search">
        <input v-model="filterText" class="input-field" placeholder="Quick filter (名称 / IP / 协议 / 备注)..." />
      </div>

      <div class="sidebar-tree">
        <div v-for="group in groupedTree" :key="group.id" class="tree-group">
          <div class="tree-group-header" @click="toggleGroup(group.id)">
            <div class="tree-group-left">
              <span>{{ isExpanded(group.id) ? '▾' : '▸' }}</span>
              <span>📁</span>
              <span style="overflow: hidden; text-overflow: ellipsis; white-space: nowrap">{{ group.name }}</span>
              <span class="mini-tag">{{ group.sessions.length }}</span>
            </div>
            <div class="tree-group-actions" @click.stop>
              <button class="icon-btn" title="重命名分组" @click="$emit('edit-group', group.raw)">✎</button>
              <button class="icon-btn danger" title="删除分组" @click="$emit('delete-group', group.raw)">✕</button>
            </div>
          </div>

          <div v-if="isExpanded(group.id)" class="tree-children">
            <div
              v-for="sess in group.sessions"
              :key="sess.id"
              class="tree-item"
              :title="sessionTooltip(sess)"
              @dblclick="$emit('connect-session', sess)"
            >
              <div class="tree-item-main">
                <span class="proto-pill" :class="sess.protocol" style="margin-top: 2px">{{ sess.protocol }}</span>
                <div class="tree-item-text">
                  <div class="tree-item-name">
                    {{ sess.name }}
                    <span v-if="sess.legacy_ssh && sess.protocol === 'ssh'" class="mini-tag">Legacy</span>
                    <span v-if="sess.encoding === 'gbk'" class="mini-tag">GBK</span>
                  </div>
                  <div class="tree-item-host">{{ sess.username ? sess.username + '@' : '' }}{{ sess.host }}:{{ sess.port }}</div>
                  <div v-if="sess.notes" class="tree-item-notes">📝 {{ sess.notes }}</div>
                </div>
              </div>
              <div class="tree-item-actions" @click.stop>
                <button class="icon-btn" title="连接" @click="$emit('connect-session', sess)">▶</button>
                <button class="icon-btn" title="编辑" @click="$emit('edit-session', sess)">✎</button>
                <button class="icon-btn danger" title="删除" @click="$emit('delete-session', sess)">✕</button>
              </div>
            </div>
          </div>
        </div>

        <div v-if="ungroupedSessions.length > 0" class="tree-group">
          <div class="tree-group-header" @click="ungroupedExpanded = !ungroupedExpanded">
            <div class="tree-group-left">
              <span>{{ ungroupedExpanded ? '▾' : '▸' }}</span>
              <span>🗂️</span>
              <span>未分组会话</span>
              <span class="mini-tag">{{ ungroupedSessions.length }}</span>
            </div>
          </div>
          <div v-if="ungroupedExpanded" class="tree-children">
            <div
              v-for="sess in ungroupedSessions"
              :key="sess.id"
              class="tree-item"
              :title="sessionTooltip(sess)"
              @dblclick="$emit('connect-session', sess)"
            >
              <div class="tree-item-main">
                <span class="proto-pill" :class="sess.protocol" style="margin-top: 2px">{{ sess.protocol }}</span>
                <div class="tree-item-text">
                  <div class="tree-item-name">
                    {{ sess.name }}
                    <span v-if="sess.legacy_ssh && sess.protocol === 'ssh'" class="mini-tag">Legacy</span>
                    <span v-if="sess.encoding === 'gbk'" class="mini-tag">GBK</span>
                  </div>
                  <div class="tree-item-host">{{ sess.username ? sess.username + '@' : '' }}{{ sess.host }}:{{ sess.port }}</div>
                  <div v-if="sess.notes" class="tree-item-notes">📝 {{ sess.notes }}</div>
                </div>
              </div>
              <div class="tree-item-actions" @click.stop>
                <button class="icon-btn" title="连接" @click="$emit('connect-session', sess)">▶</button>
                <button class="icon-btn" title="编辑" @click="$emit('edit-session', sess)">✎</button>
                <button class="icon-btn danger" title="删除" @click="$emit('delete-session', sess)">✕</button>
              </div>
            </div>
          </div>
        </div>

        <div
          v-if="groupedTree.length === 0 && ungroupedSessions.length === 0"
          style="padding: 20px 10px; color: var(--text-muted); text-align: center; font-size: 12px"
        >
          暂无匹配设备会话，点击上方 ➕ 或 Session 新建
        </div>
      </div>
    </template>
  </aside>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue';
import type { DeviceSession, SessionGroup } from '../types';

const props = defineProps<{
  groups: SessionGroup[];
  sessions: DeviceSession[];
}>();

defineEmits<{
  (e: 'new-group'): void;
  (e: 'edit-group', group: SessionGroup): void;
  (e: 'delete-group', group: SessionGroup): void;
  (e: 'new-session'): void;
  (e: 'edit-session', session: DeviceSession): void;
  (e: 'delete-session', session: DeviceSession): void;
  (e: 'connect-session', session: DeviceSession): void;
}>();

const collapsed = ref(false);
const filterText = ref('');
const ungroupedExpanded = ref(true);
const collapsedGroupIds = reactive(new Set<number>());

function isExpanded(groupId: number): boolean {
  if (filterText.value.trim()) return true;
  return !collapsedGroupIds.has(groupId);
}

function toggleGroup(groupId: number) {
  if (collapsedGroupIds.has(groupId)) {
    collapsedGroupIds.delete(groupId);
  } else {
    collapsedGroupIds.add(groupId);
  }
}

function sessionTooltip(s: DeviceSession): string {
  const parts = [`${s.name} (${s.protocol.toUpperCase()} ${s.username ? s.username + '@' : ''}${s.host}:${s.port})`];
  if (s.notes) parts.push(`备注: ${s.notes}`);
  return parts.join('\n');
}

const filteredSessions = computed(() => {
  const q = filterText.value.trim().toLowerCase();
  if (!q) return props.sessions;
  return props.sessions.filter(
    (s) =>
      s.name.toLowerCase().includes(q) ||
      s.host.toLowerCase().includes(q) ||
      s.protocol.toLowerCase().includes(q) ||
      s.username.toLowerCase().includes(q) ||
      (s.notes && s.notes.toLowerCase().includes(q)),
  );
});

const groupedTree = computed(() => {
  const q = filterText.value.trim().toLowerCase();
  return props.groups
    .map((g) => {
      const list = filteredSessions.value.filter((s) => s.group_id === g.id);
      return { id: g.id, name: g.name, raw: g, sessions: list };
    })
    .filter((g) => !q || g.sessions.length > 0 || g.name.toLowerCase().includes(q));
});

const ungroupedSessions = computed(() => {
  const validGroupIds = new Set(props.groups.map((g) => g.id));
  return filteredSessions.value.filter((s) => s.group_id === null || !validGroupIds.has(s.group_id));
});
</script>

