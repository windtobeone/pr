<template>
  <div
    class="tree-item"
    :class="{ 'dragging-item': dragging, 'batch-selected': batchMode && selected }"
    :draggable="!batchMode"
    :title="tooltip"
    @click="onRowClick"
    @dblclick="!batchMode && $emit('connect', session)"
    @dragstart.stop="onDragStart"
    @dragend="$emit('drag-end')"
  >
    <div class="tree-item-main">
      <input
        v-if="batchMode"
        type="checkbox"
        class="batch-checkbox"
        :checked="selected"
        @click.stop
        @change="$emit('toggle-select', session.id)"
      />
      <span class="proto-pill" :class="session.protocol" style="margin-top: 2px">{{ session.protocol }}</span>
      <div class="tree-item-text">
        <div class="tree-item-name">
          {{ session.name }}
          <span v-if="session.legacy_ssh && session.protocol === 'ssh'" class="mini-tag">Legacy</span>
          <span v-if="session.encoding === 'gbk'" class="mini-tag">GBK</span>
        </div>
        <div class="tree-item-host">{{ session.username ? session.username + '@' : '' }}{{ session.host }}:{{ session.port }}</div>
        <div v-if="session.notes" class="tree-item-notes">📝 {{ session.notes }}</div>
      </div>
    </div>
    <div v-if="!batchMode" class="tree-item-actions" @click.stop>
      <button class="icon-btn" title="连接" @click="$emit('connect', session)">▶</button>
      <button class="icon-btn" title="克隆此设备" @click="$emit('clone', session)">❐</button>
      <button class="icon-btn" title="编辑" @click="$emit('edit', session)">✎</button>
      <button class="icon-btn danger" title="删除" @click="$emit('delete', session)">✕</button>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { DeviceSession } from '../types';

const props = defineProps<{
  session: DeviceSession;
  tooltip: string;
  dragging: boolean;
  batchMode?: boolean;
  selected?: boolean;
}>();

const emit = defineEmits<{
  (e: 'connect', session: DeviceSession): void;
  (e: 'clone', session: DeviceSession): void;
  (e: 'edit', session: DeviceSession): void;
  (e: 'delete', session: DeviceSession): void;
  (e: 'toggle-select', sessionId: number): void;
  (e: 'drag-start', sessionId: number): void;
  (e: 'drag-end'): void;
}>();

function onRowClick() {
  if (props.batchMode) {
    emit('toggle-select', props.session.id);
  }
}

function onDragStart(e: DragEvent) {
  if (props.batchMode) {
    e.preventDefault();
    return;
  }
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move';
    e.dataTransfer.setData('text/plain', `session:${props.session.id}`);
  }
  emit('drag-start', props.session.id);
}
</script>
