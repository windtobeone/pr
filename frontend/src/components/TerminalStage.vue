<template>
  <section class="stage-wrapper">
    <!-- MultiExec Command Broadcast Bar -->
    <div v-if="multiExecEnabled" class="multiexec-bar">
      <span class="multiexec-title">📡 MultiExec 广播</span>
      <div class="multiexec-targets">
        <button class="btn btn-sm" @click="$emit('select-all-multiexec', true)">全选</button>
        <button class="btn btn-sm" @click="$emit('select-all-multiexec', false)">清空</button>
        <label
          v-for="tab in tabs"
          :key="tab.tabId"
          class="multiexec-chip"
          :class="{ checked: tab.multiExecSelected }"
        >
          <input
            type="checkbox"
            :checked="tab.multiExecSelected"
            @change="$emit('toggle-tab-multiexec', tab.tabId)"
          />
          <span class="status-dot" :class="tab.state"></span>
          <span>{{ tab.title }}</span>
        </label>
      </div>

      <label class="checkbox-row" style="font-size: 12px; cursor: pointer">
        <input v-model="liveKeystrokeSync" type="checkbox" />
        <span>实时同步按键</span>
      </label>

      <form class="multiexec-input-row" @submit.prevent="sendBroadcastCommand">
        <input
          v-model="broadcastCmd"
          class="input-field"
          placeholder="输入批量命令并广播到所有已勾选终端 (如: display version)..."
        />
        <button class="btn btn-primary btn-sm" type="submit">发送 (+Enter)</button>
      </form>
    </div>

    <!-- Split Grid Panes -->
    <div class="pane-grid" :class="`mode-${splitMode}`">
      <div
        v-for="paneIdx in [0, 1, 2, 3]"
        v-show="paneIdx < visiblePaneCount"
        :key="paneIdx"
        class="pane-box"
        :class="{ focused: focusedPane === paneIdx }"
        @mousedown="$emit('focus-pane', paneIdx)"
      >
        <div class="pane-tabbar">
          <span class="pane-label">P{{ paneIdx + 1 }}</span>
          <div
            v-for="tab in tabsInPane(paneIdx)"
            :key="tab.tabId"
            class="term-tab"
            :class="{ active: activeTabByPane[paneIdx] === tab.tabId }"
            @click="selectTab(paneIdx, tab.tabId)"
          >
            <span class="status-dot" :class="tab.state"></span>
            <span class="tab-title" :title="`${tab.protocol.toUpperCase()} ${tab.host}:${tab.port}`">
              {{ tab.title }}
            </span>
            <button
              v-if="visiblePaneCount > 1"
              class="tab-close"
              title="移至下一分屏"
              @click.stop="moveToNextPane(tab)"
            >
              ⇄
            </button>
            <button class="tab-close" title="关闭标签页" @click.stop="$emit('close-tab', tab.tabId)">✕</button>
          </div>
        </div>

        <div :id="`pane-slot-${paneIdx}`" class="pane-viewport">
          <div v-if="tabsInPane(paneIdx).length === 0" class="pane-empty">
            <div style="font-size: 24px">🖥️</div>
            <div>双击左侧设备或点击顶部 QuickConn 在此分屏打开终端</div>
          </div>
        </div>
      </div>
    </div>

    <!-- Persistent Terminal Instances Teleported to Active Pane Slots -->
    <template v-for="tab in tabs" :key="tab.tabId">
      <Teleport :to="`#pane-slot-${effectivePane(tab)}`">
        <TerminalPane
          v-show="isTabVisible(tab)"
          :ref="(el) => setPaneRef(tab.tabId, el)"
          :tab="tab"
          @state-change="(id, state) => $emit('tab-state-change', id, state)"
          @user-input="handlePaneUserInput"
          @focus-tab="() => $emit('focus-pane', effectivePane(tab))"
        />
      </Teleport>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue';
import TerminalPane from './TerminalPane.vue';
import type { OpenTerminalTab, SplitMode } from '../types';

const props = defineProps<{
  tabs: OpenTerminalTab[];
  splitMode: SplitMode;
  focusedPane: number;
  activeTabByPane: Record<number, string>;
  multiExecEnabled: boolean;
}>();

const emit = defineEmits<{
  (e: 'focus-pane', paneIndex: number): void;
  (e: 'select-tab', paneIndex: number, tabId: string): void;
  (e: 'close-tab', tabId: string): void;
  (e: 'move-tab-pane', tabId: string, paneIndex: number): void;
  (e: 'tab-state-change', tabId: string, state: OpenTerminalTab['state']): void;
  (e: 'toggle-tab-multiexec', tabId: string): void;
  (e: 'select-all-multiexec', checked: boolean): void;
}>();

const broadcastCmd = ref('');
const liveKeystrokeSync = ref(false);
const paneRefs = new Map<string, InstanceType<typeof TerminalPane>>();

const visiblePaneCount = computed(() => {
  switch (props.splitMode) {
    case '1x2':
    case '2x1':
      return 2;
    case '2x2':
      return 4;
    default:
      return 1;
  }
});

function setPaneRef(tabId: string, el: unknown) {
  if (el) {
    paneRefs.set(tabId, el as InstanceType<typeof TerminalPane>);
  } else {
    paneRefs.delete(tabId);
  }
}

function effectivePane(tab: OpenTerminalTab): number {
  if (tab.paneIndex < visiblePaneCount.value) {
    return tab.paneIndex;
  }
  return 0;
}

function tabsInPane(paneIdx: number): OpenTerminalTab[] {
  return props.tabs.filter((t) => effectivePane(t) === paneIdx);
}

function isTabVisible(tab: OpenTerminalTab): boolean {
  const p = effectivePane(tab);
  const paneTabs = tabsInPane(p);
  if (paneTabs.length === 0) return false;
  const activeId = props.activeTabByPane[p];
  if (activeId && paneTabs.some((t) => t.tabId === activeId)) {
    return tab.tabId === activeId;
  }
  return paneTabs[0].tabId === tab.tabId;
}

function selectTab(paneIdx: number, tabId: string) {
  emit('focus-pane', paneIdx);
  emit('select-tab', paneIdx, tabId);
  nextTick(() => {
    const inst = paneRefs.get(tabId);
    inst?.fitAndResize();
    inst?.focusTerminal();
  });
}

function moveToNextPane(tab: OpenTerminalTab) {
  const nextPane = (effectivePane(tab) + 1) % visiblePaneCount.value;
  emit('move-tab-pane', tab.tabId, nextPane);
  nextTick(() => {
    paneRefs.get(tab.tabId)?.fitAndResize();
  });
}

function handlePaneUserInput(sourceTabId: string, data: string) {
  if (!props.multiExecEnabled || !liveKeystrokeSync.value) return;
  const sourceTab = props.tabs.find((t) => t.tabId === sourceTabId);
  if (!sourceTab?.multiExecSelected) return;

  for (const tab of props.tabs) {
    if (tab.tabId !== sourceTabId && tab.multiExecSelected && tab.state === 'connected') {
      paneRefs.get(tab.tabId)?.sendRaw(data);
    }
  }
}

function sendBroadcastCommand() {
  if (!broadcastCmd.value) return;
  const payload = broadcastCmd.value + '\r';
  for (const tab of props.tabs) {
    if (tab.multiExecSelected && tab.state === 'connected') {
      paneRefs.get(tab.tabId)?.sendRaw(payload);
    }
  }
  broadcastCmd.value = '';
}

watch(
  () => [props.splitMode, props.tabs.length, props.activeTabByPane],
  () => {
    nextTick(() => {
      for (const tab of props.tabs) {
        if (isTabVisible(tab)) {
          paneRefs.get(tab.tabId)?.fitAndResize();
        }
      }
    });
  },
  { deep: true },
);
</script>

