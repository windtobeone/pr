<template>
  <div class="tree-group">
    <div
      class="tree-group-header"
      :class="{
        'drop-target-active': dragOverGroupId === node.group.id,
        'dragging-item': dragState?.kind === 'group' && dragState.id === node.group.id,
      }"
      draggable="true"
      @click="$emit('toggle-group', node.group.id)"
      @dragstart.stop="onDragStartGroup"
      @dragend="$emit('drag-end')"
      @dragover="onDragOverGroup"
      @dragleave="onDragLeaveGroup"
      @drop.stop="onDropGroup"
    >
      <div class="tree-group-left" :class="(depth ?? 0) === 0 ? 'is-root' : ''">
        <span class="tree-chevron" :class="{ empty: !hasChildren }">
          {{ hasChildren ? (isExpanded(node.group.id) ? '▾' : '▸') : '•' }}
        </span>
        <span>{{ hasChildren && isExpanded(node.group.id) ? '📂' : '📁' }}</span>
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

    <div v-if="hasChildren && isExpanded(node.group.id)" class="tree-children">
      <SessionGroupNode
        v-for="child in node.children"
        :key="child.group.id"
        :node="child"
        :depth="(depth ?? 0) + 1"
        :is-expanded="isExpanded"
        :session-tooltip="sessionTooltip"
        :drag-state="dragState"
        :drag-over-group-id="dragOverGroupId"
        :can-drop-on-group="canDropOnGroup"
        @toggle-group="(id) => $emit('toggle-group', id)"
        @new-subgroup="(g) => $emit('new-subgroup', g)"
        @new-session-in-group="(g) => $emit('new-session-in-group', g)"
        @edit-group="(g) => $emit('edit-group', g)"
        @delete-group="(g) => $emit('delete-group', g)"
        @connect-session="(s) => $emit('connect-session', s)"
        @clone-session="(s) => $emit('clone-session', s)"
        @edit-session="(s) => $emit('edit-session', s)"
        @delete-session="(s) => $emit('delete-session', s)"
        @drag-start-group="(id) => $emit('drag-start-group', id)"
        @drag-start-session="(id) => $emit('drag-start-session', id)"
        @drag-over-group="(id) => $emit('drag-over-group', id)"
        @drag-leave-group="(id) => $emit('drag-leave-group', id)"
        @drop-on-group="(id) => $emit('drop-on-group', id)"
        @drag-end="$emit('drag-end')"
      />

      <div
        v-for="sess in node.sessions"
        :key="sess.id"
        class="tree-item"
        :class="{ 'dragging-item': dragState?.kind === 'session' && dragState.id === sess.id }"
        draggable="true"
        :title="sessionTooltip(sess)"
        @dblclick="$emit('connect-session', sess)"
        @dragstart.stop="onDragStartSession($event, sess.id)"
        @dragend="$emit('drag-end')"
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
import { computed } from 'vue';
import type { DeviceSession, SessionGroup } from '../types';

export interface GroupTreeNode {
  group: SessionGroup;
  children: GroupTreeNode[];
  sessions: DeviceSession[];
  totalCount: number;
}

export interface SidebarDragState {
  kind: 'group' | 'session';
  id: number;
}

const props = defineProps<{
  node: GroupTreeNode;
  depth?: number;
  isExpanded: (groupId: number) => boolean;
  sessionTooltip: (sess: DeviceSession) => string;
  dragState: SidebarDragState | null;
  dragOverGroupId: number | null;
  canDropOnGroup: (targetGroupId: number) => boolean;
}>();

const hasChildren = computed(() => props.node.children.length > 0 || props.node.sessions.length > 0);

const emit = defineEmits<{
  (e: 'toggle-group', groupId: number): void;
  (e: 'new-subgroup', group: SessionGroup): void;
  (e: 'new-session-in-group', group: SessionGroup): void;
  (e: 'edit-group', group: SessionGroup): void;
  (e: 'delete-group', group: SessionGroup): void;
  (e: 'connect-session', session: DeviceSession): void;
  (e: 'clone-session', session: DeviceSession): void;
  (e: 'edit-session', session: DeviceSession): void;
  (e: 'delete-session', session: DeviceSession): void;
  (e: 'drag-start-group', groupId: number): void;
  (e: 'drag-start-session', sessionId: number): void;
  (e: 'drag-over-group', groupId: number): void;
  (e: 'drag-leave-group', groupId: number): void;
  (e: 'drop-on-group', groupId: number): void;
  (e: 'drag-end'): void;
}>();

function onDragStartGroup(e: DragEvent) {
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move';
    e.dataTransfer.setData('text/plain', `group:${props.node.group.id}`);
  }
  emit('drag-start-group', props.node.group.id);
}

function onDragStartSession(e: DragEvent, sessionId: number) {
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move';
    e.dataTransfer.setData('text/plain', `session:${sessionId}`);
  }
  emit('drag-start-session', sessionId);
}

function onDragOverGroup(e: DragEvent) {
  if (!props.canDropOnGroup(props.node.group.id)) return;
  e.preventDefault();
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
  emit('drag-over-group', props.node.group.id);
}

function onDragLeaveGroup(e: DragEvent) {
  const cur = e.currentTarget as HTMLElement | null;
  const rel = e.relatedTarget as Node | null;
  if (cur && rel && cur.contains(rel)) return;
  emit('drag-leave-group', props.node.group.id);
}

function onDropGroup(e: DragEvent) {
  if (!props.canDropOnGroup(props.node.group.id)) return;
  e.preventDefault();
  emit('drop-on-group', props.node.group.id);
}
</script>
