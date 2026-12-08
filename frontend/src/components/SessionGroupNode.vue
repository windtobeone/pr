<template>
  <div class="tree-group">
    <div class="tree-group-header" @click="$emit('toggle-group', node.group.id)">
      <div class="tree-group-left">
        <span>{{ isExpanded(node.group.id) ? '▾' : '▸' }}</span>
        <span>📁</span>
        <span style="overflow: hidden; text-overflow: ellipsis; white-space: nowrap">{{ node.group.name }}</span>
        <span class="mini-tag">{{ node.totalCount }}</span>
      </div>
      <div class="tree-group-actions" @click.stop>
        <button class="icon-btn" title="在此分组下新建子分组" @click="$emit('new-subgroup', node.group)">📁+</button>
        <button class="icon-btn" title="在此分组下新建设备" @click="$emit('new-session-in-group', node.group)">➕</button>
        <button class="icon-btn" title="重命名分组" @click="$emit('edit-group', node.group)">✎</button>
        <button class="icon-btn danger" title="删除分组" @click="$emit('delete-group', node.group)">✕</button>
      </div>
    </div>

    <div v-if="isExpanded(node.group.id)" class="tree-children">
      <SessionGroupNode
        v-for="child in node.children"
        :key="child.group.id"
        :node="child"
        :is-expanded="isExpanded"
        :session-tooltip="sessionTooltip"
        @toggle-group="(id) => $emit('toggle-group', id)"
        @new-subgroup="(g) => $emit('new-subgroup', g)"
        @new-session-in-group="(g) => $emit('new-session-in-group', g)"
        @edit-group="(g) => $emit('edit-group', g)"
        @delete-group="(g) => $emit('delete-group', g)"
        @connect-session="(s) => $emit('connect-session', s)"
        @clone-session="(s) => $emit('clone-session', s)"
        @edit-session="(s) => $emit('edit-session', s)"
        @delete-session="(s) => $emit('delete-session', s)"
      />

      <div
        v-for="sess in node.sessions"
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
          <button class="icon-btn" title="克隆此设备" @click="$emit('clone-session', sess)">❐</button>
          <button class="icon-btn" title="编辑" @click="$emit('edit-session', sess)">✎</button>
          <button class="icon-btn danger" title="删除" @click="$emit('delete-session', sess)">✕</button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { DeviceSession, SessionGroup } from '../types';

export interface GroupTreeNode {
  group: SessionGroup;
  children: GroupTreeNode[];
  sessions: DeviceSession[];
  totalCount: number;
}

defineProps<{
  node: GroupTreeNode;
  isExpanded: (groupId: number) => boolean;
  sessionTooltip: (sess: DeviceSession) => string;
}>();

defineEmits<{
  (e: 'toggle-group', groupId: number): void;
  (e: 'new-subgroup', group: SessionGroup): void;
  (e: 'new-session-in-group', group: SessionGroup): void;
  (e: 'edit-group', group: SessionGroup): void;
  (e: 'delete-group', group: SessionGroup): void;
  (e: 'connect-session', session: DeviceSession): void;
  (e: 'clone-session', session: DeviceSession): void;
  (e: 'edit-session', session: DeviceSession): void;
  (e: 'delete-session', session: DeviceSession): void;
}>();
</script>
