<template>
  <aside
    class="sidebar"
    :class="{ collapsed }"
    :style="collapsed ? undefined : { width: terminalPrefs.sidebarWidth + 'px' }"
  >
    <div class="sidebar-header">
      <span v-if="!collapsed" class="sidebar-title">User Sessions</span>
      <div style="display: flex; align-items: center; gap: 2px">
        <button
          v-if="!collapsed"
          class="icon-btn"
          :class="{ 'active-toggle': batchMode }"
          :title="batchMode ? '退出批量多选模式' : '开启批量多选（批量删除 / 批量移动分组）'"
          @click="toggleBatchMode"
        >
          ☑
        </button>
        <button
          v-if="!collapsed"
          class="icon-btn"
          :class="{ 'active-toggle': Boolean(localSyncState.boundFileName) }"
          :title="importExportButtonTitle"
          @click="$emit('open-import-export')"
        >
          ⇄
        </button>
        <button v-if="!collapsed" class="icon-btn" title="新建顶级分组" @click="$emit('new-group', null)">📁+</button>
        <button v-if="!collapsed" class="icon-btn" title="新建设备会话" @click="$emit('new-session', null)">➕</button>
        <button class="icon-btn" :title="collapsed ? '展开会话树' : '折叠会话树'" @click="collapsed = !collapsed">
          {{ collapsed ? '»' : '«' }}
        </button>
      </div>
    </div>

    <template v-if="!collapsed">
      <div class="sidebar-search">
        <input v-model="filterText" class="input-field" placeholder="Quick filter (名称 / IP / 协议 / 备注)..." />
      </div>

      <!-- Batch Operations Bar -->
      <div v-if="batchMode" class="sidebar-batch-bar">
        <div style="display: flex; align-items: center; justify-content: space-between; gap: 6px">
          <span style="font-size: 11.5px; color: var(--text-secondary)">
            已选 <strong style="color: var(--text-strong)">{{ selectedIds.size }}</strong> / {{ filteredSessions.length }} 台
          </span>
          <div style="display: flex; gap: 4px">
            <button class="btn btn-sm" style="height: 24px; padding: 0 7px; font-size: 11px" @click="selectAllFiltered">
              全选当前
            </button>
            <button class="btn btn-sm" style="height: 24px; padding: 0 7px; font-size: 11px" @click="clearSelection">
              清空
            </button>
          </div>
        </div>
        <div style="display: flex; align-items: center; gap: 5px">
          <select
            v-model="batchTargetGroup"
            class="input-field"
            style="height: 26px; line-height: 24px; font-size: 11.5px; flex: 1; padding: 0 24px 0 7px"
          >
            <option value="__UNGROUPED__">移至：未分组会话</option>
            <option v-for="g in groupMoveOptions" :key="g.id" :value="String(g.id)">移至：{{ g.path }}</option>
          </select>
          <button
            class="btn btn-sm"
            style="height: 26px; padding: 0 8px; font-size: 11.5px; flex-shrink: 0"
            :disabled="selectedIds.size === 0"
            @click="triggerBatchMove"
          >
            移动
          </button>
          <button
            class="btn btn-danger btn-sm"
            style="height: 26px; padding: 0 8px; font-size: 11.5px; flex-shrink: 0"
            :disabled="selectedIds.size === 0"
            @click="triggerBatchDelete"
          >
            删除
          </button>
        </div>
      </div>

      <div class="sidebar-tree">
        <div
          v-if="!batchMode && showRootDropZone"
          class="drop-root-zone"
          :class="{ active: dragOverRoot }"
          @dragover.prevent="dragOverRoot = true"
          @dragleave="dragOverRoot = false"
          @drop.prevent="onDropRoot"
        >
          {{ dragState?.kind === 'group' ? '📥 释放到此处设为「顶级分组」' : '📥 释放到此处移至「未分组会话」' }}
        </div>

        <SessionGroupNode
          v-for="node in rootGroupNodes"
          :key="node.group.id"
          :node="node"
          :is-expanded="isExpanded"
          :session-tooltip="sessionTooltip"
          :drag-state="dragState"
          :drag-over-group-id="dragOverGroupId"
          :can-drop-on-group="canDropOnGroup"
          :batch-mode="batchMode"
          :selected-ids="selectedIds"
          @toggle-group="toggleGroup"
          @new-subgroup="(g) => $emit('new-group', g.id)"
          @new-session-in-group="(g) => $emit('new-session', g.id)"
          @edit-group="(g) => $emit('edit-group', g)"
          @delete-group="(g) => $emit('delete-group', g)"
          @connect-session="(s) => $emit('connect-session', s)"
          @clone-session="(s) => $emit('clone-session', s)"
          @edit-session="(s) => $emit('edit-session', s)"
          @delete-session="(s) => $emit('delete-session', s)"
          @toggle-select-session="toggleSelectSession"
          @toggle-select-group="toggleSelectGroup"
          @drag-start-group="(id) => startDrag('group', id)"
          @drag-start-session="(id) => startDrag('session', id)"
          @drag-over-group="(id) => (dragOverGroupId = id)"
          @drag-leave-group="onDragLeaveGroup"
          @drop-on-group="onDropOnGroup"
          @drag-end="clearDrag"
        />

        <div v-if="ungroupedSessions.length > 0 || (!batchMode && dragState?.kind === 'session')" class="tree-group">
          <div
            class="tree-group-header"
            :class="{ 'drop-target-active': !batchMode && dragOverUngrouped }"
            @click="ungroupedExpanded = !ungroupedExpanded"
            @dragover="onDragOverUngrouped"
            @dragleave="dragOverUngrouped = false"
            @drop.prevent="onDropUngrouped"
          >
            <div class="tree-group-left is-root">
              <input
                v-if="batchMode && ungroupedSessions.length > 0"
                type="checkbox"
                class="batch-checkbox"
                :checked="allUngroupedSelected"
                :indeterminate.prop="someUngroupedSelected && !allUngroupedSelected"
                title="全选 / 取消未分组设备"
                @click.stop
                @change="toggleSelectGroup(ungroupedSessionIds, !allUngroupedSelected)"
              />
              <span class="tree-chevron" :class="{ empty: ungroupedSessions.length === 0 }">
                {{ ungroupedSessions.length > 0 ? (ungroupedExpanded ? '▾' : '▸') : '•' }}
              </span>
              <span>🗂️</span>
              <span>未分组会话</span>
              <span class="mini-tag">{{ ungroupedSessions.length }}</span>
            </div>
          </div>
          <div v-if="ungroupedSessions.length > 0 && ungroupedExpanded" class="tree-children">
            <SessionItemRow
              v-for="sess in ungroupedSessions"
              :key="sess.id"
              :session="sess"
              :tooltip="sessionTooltip(sess)"
              :dragging="!batchMode && dragState?.kind === 'session' && dragState.id === sess.id"
              :batch-mode="batchMode"
              :selected="selectedIds.has(sess.id)"
              @connect="(s) => $emit('connect-session', s)"
              @clone="(s) => $emit('clone-session', s)"
              @edit="(s) => $emit('edit-session', s)"
              @delete="(s) => $emit('delete-session', s)"
              @toggle-select="toggleSelectSession"
              @drag-start="(id) => startDrag('session', id)"
              @drag-end="clearDrag"
            />
          </div>
        </div>

        <div
          v-if="rootGroupNodes.length === 0 && ungroupedSessions.length === 0"
          style="padding: 20px 10px; color: var(--text-muted); text-align: center; font-size: 12px"
        >
          暂无匹配设备会话，点击上方 ➕ 或 ⇄ 批量导入
        </div>
      </div>

      <div class="sidebar-resizer" title="拖拽调整侧边栏宽度" @mousedown.prevent="startResize"></div>
    </template>
  </aside>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue';
import SessionGroupNode, { type GroupTreeNode, type SidebarDragState } from './SessionGroupNode.vue';
import SessionItemRow from './SessionItemRow.vue';
import type { DeviceSession, SessionGroup } from '../types';
import { buildGroupPathMap } from '../utils/csv';
import { localSyncState } from '../utils/localFileSync';
import { MAX_SIDEBAR_WIDTH, MIN_SIDEBAR_WIDTH, terminalPrefs } from '../utils/terminalPrefs';

const props = defineProps<{
  groups: SessionGroup[];
  sessions: DeviceSession[];
}>();

const emit = defineEmits<{
  (e: 'new-group', parentId: number | null): void;
  (e: 'edit-group', group: SessionGroup): void;
  (e: 'delete-group', group: SessionGroup): void;
  (e: 'move-group', groupId: number, parentId: number | null): void;
  (e: 'new-session', groupId: number | null): void;
  (e: 'clone-session', session: DeviceSession): void;
  (e: 'edit-session', session: DeviceSession): void;
  (e: 'delete-session', session: DeviceSession): void;
  (e: 'move-session', sessionId: number, groupId: number | null): void;
  (e: 'batch-delete-sessions', sessionIds: number[]): void;
  (e: 'batch-move-sessions', sessionIds: number[], groupId: number | null): void;
  (e: 'connect-session', session: DeviceSession): void;
  (e: 'open-import-export'): void;
}>();

const collapsed = ref(false);
const filterText = ref('');
const ungroupedExpanded = ref(true);
const collapsedGroupIds = reactive(new Set<number>());

const batchMode = ref(false);
const selectedIds = reactive(new Set<number>());
const batchTargetGroup = ref('__UNGROUPED__');

const dragState = ref<SidebarDragState | null>(null);
const dragOverGroupId = ref<number | null>(null);
const dragOverUngrouped = ref(false);
const dragOverRoot = ref(false);

const importExportButtonTitle = computed(() => {
  if (!localSyncState.boundFileName) {
    return '批量导入 / 导出与文件反向同步';
  }
  const perm = localSyncState.permissionState === 'granted' ? '自动回写中' : '需点击恢复写入授权';
  return `批量导入 / 导出（已绑定 ${localSyncState.boundFileName}，${perm}）`;
});

const groupMoveOptions = computed(() => {
  const pathMap = buildGroupPathMap(props.groups);
  return props.groups
    .map((g) => ({ id: g.id, path: pathMap.get(g.id) || g.name }))
    .sort((a, b) => a.path.localeCompare(b.path));
});

watch(
  () => props.sessions,
  (list) => {
    const valid = new Set(list.map((s) => s.id));
    for (const id of Array.from(selectedIds)) {
      if (!valid.has(id)) selectedIds.delete(id);
    }
  },
);

function toggleBatchMode() {
  batchMode.value = !batchMode.value;
  if (!batchMode.value) {
    selectedIds.clear();
  } else {
    clearDrag();
  }
}

function toggleSelectSession(id: number) {
  if (selectedIds.has(id)) {
    selectedIds.delete(id);
  } else {
    selectedIds.add(id);
  }
}

function toggleSelectGroup(ids: number[], select: boolean) {
  for (const id of ids) {
    if (select) selectedIds.add(id);
    else selectedIds.delete(id);
  }
}

function selectAllFiltered() {
  for (const s of filteredSessions.value) {
    selectedIds.add(s.id);
  }
}

function clearSelection() {
  selectedIds.clear();
}

function triggerBatchDelete() {
  if (selectedIds.size === 0) return;
  emit('batch-delete-sessions', Array.from(selectedIds));
}

function triggerBatchMove() {
  if (selectedIds.size === 0) return;
  const target = batchTargetGroup.value === '__UNGROUPED__' ? null : Number(batchTargetGroup.value);
  emit('batch-move-sessions', Array.from(selectedIds), target);
}

const showRootDropZone = computed(() => {
  if (!dragState.value) return false;
  if (dragState.value.kind === 'group') {
    const g = props.groups.find((x) => x.id === dragState.value?.id);
    return Boolean(g && g.parent_id !== null);
  }
  const s = props.sessions.find((x) => x.id === dragState.value?.id);
  return Boolean(s && s.group_id !== null);
});

function startDrag(kind: 'group' | 'session', id: number) {
  if (batchMode.value) return;
  dragState.value = { kind, id };
}

function clearDrag() {
  dragState.value = null;
  dragOverGroupId.value = null;
  dragOverUngrouped.value = false;
  dragOverRoot.value = false;
}

function canDropOnGroup(targetGroupId: number): boolean {
  const ds = dragState.value;
  if (!ds) return false;
  if (ds.kind === 'session') {
    const s = props.sessions.find((x) => x.id === ds.id);
    return Boolean(s && s.group_id !== targetGroupId);
  }
  if (ds.id === targetGroupId) return false;

  const draggedGroup = props.groups.find((g) => g.id === ds.id);
  if (!draggedGroup || draggedGroup.parent_id === targetGroupId) return false;

  // Prevent moving a group into any of its descendants
  const parentMap = new Map<number, number | null>();
  for (const g of props.groups) parentMap.set(g.id, g.parent_id);
  let cur: number | null = targetGroupId;
  const seen = new Set<number>();
  while (cur !== null) {
    if (cur === ds.id) return false;
    if (seen.has(cur)) return false;
    seen.add(cur);
    cur = parentMap.get(cur) ?? null;
  }
  return true;
}

function onDragLeaveGroup(groupId: number) {
  if (dragOverGroupId.value === groupId) {
    dragOverGroupId.value = null;
  }
}

function onDropOnGroup(targetGroupId: number) {
  const ds = dragState.value;
  clearDrag();
  if (!ds) return;
  collapsedGroupIds.delete(targetGroupId);
  if (ds.kind === 'session') {
    emit('move-session', ds.id, targetGroupId);
  } else {
    emit('move-group', ds.id, targetGroupId);
  }
}

function onDragOverUngrouped(e: DragEvent) {
  if (batchMode.value) return;
  const ds = dragState.value;
  if (!ds || ds.kind !== 'session') return;
  const s = props.sessions.find((x) => x.id === ds.id);
  if (!s || s.group_id === null) return;
  e.preventDefault();
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
  dragOverUngrouped.value = true;
}

function onDropUngrouped() {
  const ds = dragState.value;
  clearDrag();
  if (ds && ds.kind === 'session') {
    emit('move-session', ds.id, null);
  }
}

function onDropRoot() {
  const ds = dragState.value;
  clearDrag();
  if (!ds) return;
  if (ds.kind === 'group') {
    emit('move-group', ds.id, null);
  } else {
    emit('move-session', ds.id, null);
  }
}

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

const rootGroupNodes = computed<GroupTreeNode[]>(() => {
  const q = filterText.value.trim().toLowerCase();
  const groupIds = new Set(props.groups.map((g) => g.id));

  const buildNode = (g: SessionGroup, seen: Set<number>): GroupTreeNode | null => {
    if (seen.has(g.id)) return null;
    seen.add(g.id);

    const childGroups = props.groups.filter((c) => c.parent_id === g.id);
    const childNodes: GroupTreeNode[] = [];
    for (const cg of childGroups) {
      const built = buildNode(cg, new Set(seen));
      if (built) childNodes.push(built);
    }

    const directSessions = filteredSessions.value.filter((s) => s.group_id === g.id);
    const childTotal = childNodes.reduce((acc, n) => acc + n.totalCount, 0);
    const totalCount = directSessions.length + childTotal;

    if (q && totalCount === 0 && !g.name.toLowerCase().includes(q)) {
      return null;
    }

    return {
      group: g,
      children: childNodes,
      sessions: directSessions,
      totalCount,
    };
  };

  const roots = props.groups.filter((g) => g.parent_id === null || !groupIds.has(g.parent_id));
  const result: GroupTreeNode[] = [];
  for (const r of roots) {
    const built = buildNode(r, new Set<number>());
    if (built) result.push(built);
  }
  return result;
});

const ungroupedSessions = computed(() => {
  const validGroupIds = new Set(props.groups.map((g) => g.id));
  return filteredSessions.value.filter((s) => s.group_id === null || !validGroupIds.has(s.group_id));
});

const ungroupedSessionIds = computed(() => ungroupedSessions.value.map((s) => s.id));
const allUngroupedSelected = computed(
  () => ungroupedSessionIds.value.length > 0 && ungroupedSessionIds.value.every((id) => selectedIds.has(id)),
);
const someUngroupedSelected = computed(() => ungroupedSessionIds.value.some((id) => selectedIds.has(id)));

let dragging = false;
let startX = 0;
let startWidth = 280;

function onMouseMove(e: MouseEvent) {
  if (!dragging) return;
  const next = Math.min(MAX_SIDEBAR_WIDTH, Math.max(MIN_SIDEBAR_WIDTH, startWidth + (e.clientX - startX)));
  terminalPrefs.sidebarWidth = next;
}

function onMouseUp() {
  if (!dragging) return;
  dragging = false;
  document.body.style.cursor = '';
  document.body.style.userSelect = '';
  window.removeEventListener('mousemove', onMouseMove);
  window.removeEventListener('mouseup', onMouseUp);
}

function startResize(e: MouseEvent) {
  dragging = true;
  startX = e.clientX;
  startWidth = terminalPrefs.sidebarWidth;
  document.body.style.cursor = 'col-resize';
  document.body.style.userSelect = 'none';
  window.addEventListener('mousemove', onMouseMove);
  window.addEventListener('mouseup', onMouseUp);
}

onBeforeUnmount(() => {
  onMouseUp();
});
</script>
