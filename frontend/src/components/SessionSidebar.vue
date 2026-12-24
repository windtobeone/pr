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
          title="批量编辑 / 导入与导出（在线实时联动）"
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

      <div
        ref="sidebarTreeRef"
        class="sidebar-tree"
        :class="{ 'is-dragging': Boolean(dragState) }"
        @dragstart.prevent
        @click.capture="onTreeClickCapture"
      >
        <div
          v-if="!batchMode && showRootDropZone"
          data-drop-zone="root"
          class="drop-root-zone"
          :class="{ active: dragOverRoot }"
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
          @pointer-down-group="onPointerDownGroup"
          @pointer-down-session="onPointerDownSession"
        />

        <div
          v-if="ungroupedSessions.length > 0 || (!batchMode && dragState?.kind === 'session')"
          class="tree-group"
          data-drop-zone="ungrouped"
        >
          <div
            class="tree-group-header"
            :class="{ 'drop-target-active': !batchMode && dragOverUngrouped }"
            @click="ungroupedExpanded = !ungroupedExpanded"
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
                {{ ungroupedSessions.length > 0 ? (isUngroupedExpanded ? '▾' : '▸') : '•' }}
              </span>
              <span>🗂️</span>
              <span>未分组会话</span>
              <span class="mini-tag">{{ ungroupedSessions.length }}</span>
            </div>
          </div>
          <div v-if="ungroupedSessions.length > 0 && isUngroupedExpanded" class="tree-children">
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
              @pointer-down-session="onPointerDownSession"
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

    <Teleport to="body">
      <div v-if="dragState" class="tree-drag-ghost" :style="dragGhostStyle">
        <div class="tree-drag-ghost-title">
          <span v-if="dragState.kind === 'session' && dragState.protocol" class="proto-pill" :class="dragState.protocol">
            {{ dragState.protocol }}
          </span>
          <span v-else>📁</span>
          <span class="tree-drag-ghost-name">{{ dragState.label }}</span>
        </div>
        <div v-if="dragTargetHint" class="tree-drag-ghost-target">{{ dragTargetHint }}</div>
        <div v-else-if="dragState.sublabel" class="tree-drag-ghost-sub">{{ dragState.sublabel }}</div>
      </div>
    </Teleport>
  </aside>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue';
import SessionGroupNode, { type GroupTreeNode, type SidebarDragState } from './SessionGroupNode.vue';
import SessionItemRow from './SessionItemRow.vue';
import type { DeviceSession, ProtocolType, SessionGroup } from '../types';
import { buildGroupPathMap } from '../utils/csv';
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

const DRAG_THRESHOLD_PX = 6;
const AUTO_SCROLL_EDGE_PX = 38;
const AUTO_SCROLL_STEP_PX = 7;

const sidebarTreeRef = ref<HTMLElement | null>(null);
const collapsed = ref(false);
const filterText = ref('');
const ungroupedExpanded = ref(false);
const expandedGroupIds = reactive(new Set<number>());
const isUngroupedExpanded = computed(() => Boolean(filterText.value.trim()) || ungroupedExpanded.value);

const batchMode = ref(false);
const selectedIds = reactive(new Set<number>());
const batchTargetGroup = ref('__UNGROUPED__');

const dragState = ref<SidebarDragState | null>(null);
const dragPos = reactive({ x: 0, y: 0 });
const dragOverGroupId = ref<number | null>(null);
const dragOverUngrouped = ref(false);
const dragOverRoot = ref(false);

interface PendingPointerDrag {
  kind: 'group' | 'session';
  id: number;
  label: string;
  sublabel: string;
  protocol?: ProtocolType;
  startX: number;
  startY: number;
}

let pendingDrag: PendingPointerDrag | null = null;
let suppressNextClick = false;
let suppressClickTimer: number | null = null;
let hoverExpandTimer: number | null = null;
let hoverExpandGroupId: number | null = null;
let autoScrollDir = 0;
let autoScrollRaf: number | null = null;

const groupMoveOptions = computed(() => {
  const pathMap = buildGroupPathMap(props.groups);
  return props.groups
    .map((g) => ({ id: g.id, path: pathMap.get(g.id) || g.name }))
    .sort((a, b) => a.path.localeCompare(b.path));
});

const dragGhostStyle = computed(() => {
  const vw = typeof window !== 'undefined' ? window.innerWidth : 1200;
  const vh = typeof window !== 'undefined' ? window.innerHeight : 800;
  const left = Math.max(8, Math.min(vw - 240, dragPos.x + 14));
  const top = Math.max(8, Math.min(vh - 68, dragPos.y + 12));
  return { left: `${left}px`, top: `${top}px` };
});

const dragTargetHint = computed(() => {
  if (!dragState.value) return '';
  if (dragOverRoot.value) {
    return dragState.value.kind === 'group' ? '→ 设为顶级分组' : '→ 移至「未分组会话」';
  }
  if (dragOverUngrouped.value) {
    return '→ 移至「未分组会话」';
  }
  if (dragOverGroupId.value !== null) {
    const g = props.groups.find((x) => x.id === dragOverGroupId.value);
    if (g) return `→ 移入「${g.name}」`;
  }
  return '';
});

watch(
  () => props.groups,
  (list) => {
    const valid = new Set(list.map((g) => g.id));
    for (const id of Array.from(expandedGroupIds)) {
      if (!valid.has(id)) expandedGroupIds.delete(id);
    }
  },
);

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
    cancelPointerDrag();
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

function clearHoverExpandTimer() {
  if (hoverExpandTimer !== null) {
    window.clearTimeout(hoverExpandTimer);
    hoverExpandTimer = null;
  }
  hoverExpandGroupId = null;
}

function stopAutoScroll() {
  autoScrollDir = 0;
  if (autoScrollRaf !== null) {
    window.cancelAnimationFrame(autoScrollRaf);
    autoScrollRaf = null;
  }
}

function stepAutoScroll() {
  if (!dragState.value || autoScrollDir === 0 || !sidebarTreeRef.value) {
    autoScrollRaf = null;
    return;
  }
  sidebarTreeRef.value.scrollTop += autoScrollDir * AUTO_SCROLL_STEP_PX;
  updateDropTargetAt(dragPos.x, dragPos.y);
  autoScrollRaf = window.requestAnimationFrame(stepAutoScroll);
}

function updateAutoScroll(clientY: number) {
  const el = sidebarTreeRef.value;
  if (!el) {
    stopAutoScroll();
    return;
  }
  const rect = el.getBoundingClientRect();
  if (clientY < rect.top + AUTO_SCROLL_EDGE_PX && clientY >= rect.top - 24) {
    autoScrollDir = -1;
  } else if (clientY > rect.bottom - AUTO_SCROLL_EDGE_PX && clientY <= rect.bottom + 24) {
    autoScrollDir = 1;
  } else {
    stopAutoScroll();
    return;
  }
  if (autoScrollRaf === null) {
    autoScrollRaf = window.requestAnimationFrame(stepAutoScroll);
  }
}

function updateDropTargetAt(clientX: number, clientY: number) {
  dragOverRoot.value = false;
  dragOverUngrouped.value = false;
  dragOverGroupId.value = null;

  const ds = dragState.value;
  if (!ds) return;

  const hit = document.elementFromPoint(clientX, clientY) as HTMLElement | null;
  if (!hit) {
    clearHoverExpandTimer();
    return;
  }

  const rootZone = hit.closest('[data-drop-zone="root"]');
  if (rootZone && showRootDropZone.value) {
    dragOverRoot.value = true;
    clearHoverExpandTimer();
    return;
  }

  const ungroupedZone = hit.closest('[data-drop-zone="ungrouped"]');
  if (ungroupedZone && ds.kind === 'session') {
    const s = props.sessions.find((x) => x.id === ds.id);
    if (s && s.group_id !== null) {
      dragOverUngrouped.value = true;
    }
    clearHoverExpandTimer();
    return;
  }

  const groupEl = hit.closest('[data-drop-group-id]') as HTMLElement | null;
  if (groupEl) {
    const gid = Number(groupEl.dataset.dropGroupId);
    if (Number.isFinite(gid) && canDropOnGroup(gid)) {
      dragOverGroupId.value = gid;
      if (!expandedGroupIds.has(gid)) {
        if (hoverExpandGroupId !== gid) {
          clearHoverExpandTimer();
          hoverExpandGroupId = gid;
          hoverExpandTimer = window.setTimeout(() => {
            expandedGroupIds.add(gid);
            hoverExpandTimer = null;
          }, 550);
        }
      } else {
        clearHoverExpandTimer();
      }
      return;
    }
  }

  clearHoverExpandTimer();
}

function detachDragListeners() {
  window.removeEventListener('pointermove', onWindowPointerMove);
  window.removeEventListener('pointerup', onWindowPointerUp);
  window.removeEventListener('pointercancel', cancelPointerDrag);
  window.removeEventListener('keydown', onDragKeydown);
  window.removeEventListener('blur', cancelPointerDrag);
}

function resetDragVisuals() {
  pendingDrag = null;
  dragState.value = null;
  dragOverGroupId.value = null;
  dragOverUngrouped.value = false;
  dragOverRoot.value = false;
  clearHoverExpandTimer();
  stopAutoScroll();
  if (!resizingSidebar) {
    document.body.style.cursor = '';
    document.body.style.userSelect = '';
  }
}

function cancelPointerDrag() {
  detachDragListeners();
  resetDragVisuals();
}

function onDragKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    cancelPointerDrag();
  }
}

function onWindowPointerMove(e: PointerEvent) {
  if (!pendingDrag) return;
  if (!dragState.value) {
    const dist = Math.hypot(e.clientX - pendingDrag.startX, e.clientY - pendingDrag.startY);
    if (dist < DRAG_THRESHOLD_PX) return;
    dragState.value = {
      kind: pendingDrag.kind,
      id: pendingDrag.id,
      label: pendingDrag.label,
      sublabel: pendingDrag.sublabel,
      protocol: pendingDrag.protocol,
    };
    document.body.style.userSelect = 'none';
    document.body.style.cursor = 'grabbing';
    window.getSelection()?.removeAllRanges();
  }

  dragPos.x = e.clientX;
  dragPos.y = e.clientY;
  updateDropTargetAt(e.clientX, e.clientY);
  updateAutoScroll(e.clientY);
}

function onWindowPointerUp() {
  const active = dragState.value;
  const overRoot = dragOverRoot.value;
  const overUngrouped = dragOverUngrouped.value;
  const overGroupId = dragOverGroupId.value;

  detachDragListeners();
  resetDragVisuals();

  if (!active) return;

  suppressNextClick = true;
  if (suppressClickTimer !== null) {
    window.clearTimeout(suppressClickTimer);
  }
  suppressClickTimer = window.setTimeout(() => {
    suppressNextClick = false;
    suppressClickTimer = null;
  }, 150);

  if (overRoot) {
    if (active.kind === 'group') {
      emit('move-group', active.id, null);
    } else {
      emit('move-session', active.id, null);
    }
    return;
  }

  if (overUngrouped && active.kind === 'session') {
    ungroupedExpanded.value = true;
    emit('move-session', active.id, null);
    return;
  }

  if (overGroupId !== null) {
    expandedGroupIds.add(overGroupId);
    if (active.kind === 'session') {
      emit('move-session', active.id, overGroupId);
    } else {
      emit('move-group', active.id, overGroupId);
    }
  }
}

function beginPendingDrag(info: PendingPointerDrag) {
  if (batchMode.value) return;
  cancelPointerDrag();
  pendingDrag = info;
  window.addEventListener('pointermove', onWindowPointerMove);
  window.addEventListener('pointerup', onWindowPointerUp);
  window.addEventListener('pointercancel', cancelPointerDrag);
  window.addEventListener('keydown', onDragKeydown);
  window.addEventListener('blur', cancelPointerDrag);
}

function onPointerDownSession(sess: DeviceSession, e: PointerEvent) {
  beginPendingDrag({
    kind: 'session',
    id: sess.id,
    label: sess.name,
    sublabel: `${sess.host}:${sess.port}`,
    protocol: sess.protocol,
    startX: e.clientX,
    startY: e.clientY,
  });
}

function onPointerDownGroup(group: SessionGroup, e: PointerEvent) {
  beginPendingDrag({
    kind: 'group',
    id: group.id,
    label: group.name,
    sublabel: '拖拽调整分组层级',
    startX: e.clientX,
    startY: e.clientY,
  });
}

function onTreeClickCapture(e: MouseEvent) {
  if (!suppressNextClick) return;
  suppressNextClick = false;
  if (suppressClickTimer !== null) {
    window.clearTimeout(suppressClickTimer);
    suppressClickTimer = null;
  }
  e.preventDefault();
  e.stopPropagation();
}

function isExpanded(groupId: number): boolean {
  if (filterText.value.trim()) return true;
  return expandedGroupIds.has(groupId);
}

function toggleGroup(groupId: number) {
  if (expandedGroupIds.has(groupId)) {
    expandedGroupIds.delete(groupId);
  } else {
    expandedGroupIds.add(groupId);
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

let resizingSidebar = false;
let startX = 0;
let startWidth = 280;

function onMouseMove(e: MouseEvent) {
  if (!resizingSidebar) return;
  const next = Math.min(MAX_SIDEBAR_WIDTH, Math.max(MIN_SIDEBAR_WIDTH, startWidth + (e.clientX - startX)));
  terminalPrefs.sidebarWidth = next;
}

function onMouseUp() {
  if (!resizingSidebar) return;
  resizingSidebar = false;
  document.body.style.cursor = '';
  document.body.style.userSelect = '';
  window.removeEventListener('mousemove', onMouseMove);
  window.removeEventListener('mouseup', onMouseUp);
}

function startResize(e: MouseEvent) {
  resizingSidebar = true;
  startX = e.clientX;
  startWidth = terminalPrefs.sidebarWidth;
  document.body.style.cursor = 'col-resize';
  document.body.style.userSelect = 'none';
  window.addEventListener('mousemove', onMouseMove);
  window.addEventListener('mouseup', onMouseUp);
}

onBeforeUnmount(() => {
  onMouseUp();
  cancelPointerDrag();
  if (suppressClickTimer !== null) {
    window.clearTimeout(suppressClickTimer);
    suppressClickTimer = null;
  }
});
</script>
