<template>
  <section class="stage-wrapper" style="position: relative">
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

      <form class="multiexec-input-row" novalidate @submit.prevent="sendBroadcastCommand">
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
            :class="{ active: activeTabForPane(paneIdx)?.tabId === tab.tabId }"
            :title="tabTooltip(tab)"
            @click="selectTab(paneIdx, tab.tabId)"
          >
            <span class="status-dot" :class="tab.state"></span>
            <span class="tab-title">{{ tab.title }}</span>
            <button
              v-if="visiblePaneCount > 1"
              class="tab-close"
              title="移至下一分屏"
              @click.stop="moveToNextPane(tab)"
            >
              ⇄
            </button>
            <button class="tab-close" title="关闭标签页 (Alt+W)" @click.stop="$emit('close-tab', tab.tabId)">✕</button>
          </div>
        </div>

        <!-- Active Tab Info Bar (with Notes + Quick Tools) -->
        <div v-if="activeTabForPane(paneIdx)" class="pane-infobar">
          <div class="pane-infobar-left">
            <span class="proto-pill" :class="activeTabForPane(paneIdx)!.protocol">
              {{ activeTabForPane(paneIdx)!.protocol }}
            </span>
            <span>{{ activeTabForPane(paneIdx)!.host }}:{{ activeTabForPane(paneIdx)!.port }}</span>
            <span class="mini-tag">{{ activeTabForPane(paneIdx)!.encoding.toUpperCase() }}</span>
            <span v-if="activeTabForPane(paneIdx)!.legacySsh" class="mini-tag">Legacy</span>
            <span
              v-if="activeTabForPane(paneIdx)!.notes"
              class="pane-infobar-notes"
              :title="activeTabForPane(paneIdx)!.notes"
            >
              📝 {{ activeTabForPane(paneIdx)!.notes }}
            </span>
          </div>
          <div class="pane-infobar-actions">
            <button class="icon-btn" title="终端内搜索 (Alt+F)" @click="togglePaneSearch(paneIdx)">🔍</button>
            <button
              class="icon-btn"
              title="清空本地终端缓冲 (Ctrl+Shift+K)"
              @click="clearActivePane(paneIdx)"
            >
              🧹
            </button>
            <button class="icon-btn" title="缩小字号 (Ctrl+-)" @click="changeFont(-1)">A-</button>
            <span style="font-size: 10.5px; color: var(--text-muted); min-width: 34px; text-align: center">
              {{ terminalPrefs.fontSize }}px
            </span>
            <button class="icon-btn" title="放大字号 (Ctrl+=)" @click="changeFont(1)">A+</button>
          </div>
        </div>

        <!-- Inline Terminal Search Bar -->
        <div v-if="searchOpenByPane[paneIdx] && activeTabForPane(paneIdx)" class="term-search-bar">
          <input
            :ref="(el) => setSearchInputRef(paneIdx, el)"
            v-model="searchQueryByPane[paneIdx]"
            class="input-field"
            style="max-width: 240px; padding: 3px 8px; font-size: 12px"
            placeholder="搜索终端输出 (Enter 下一个 / Esc 关闭)..."
            @keydown.enter.exact.prevent="runSearch(paneIdx, 'next')"
            @keydown.shift.enter.prevent="runSearch(paneIdx, 'prev')"
            @keydown.esc.prevent="closeSearch(paneIdx)"
          />
          <button class="btn btn-sm" @click="runSearch(paneIdx, 'prev')">上一个</button>
          <button class="btn btn-sm" @click="runSearch(paneIdx, 'next')">下一个</button>
          <button class="icon-btn" @click="closeSearch(paneIdx)">✕</button>
        </div>

        <div :id="`pane-slot-${paneIdx}`" class="pane-viewport">
          <div v-if="tabsInPane(paneIdx).length === 0" class="pane-empty">
            <div style="font-size: 24px">🖥️</div>
            <div>双击左侧设备或点击顶部 QuickConn 在此分屏打开终端</div>
            <div style="font-size: 11px">
              快捷键: 选中即复制 / 智能 Ctrl+C / Ctrl+V 粘贴 / Ctrl+滚轮 或 Ctrl+=/- 调字号 / Alt+F 搜索
            </div>
          </div>
        </div>
      </div>
    </div>

    <div v-if="hudNotice" class="hud-toast">{{ hudNotice }}</div>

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
          @toggle-search="handleToggleSearchFromTab"
          @notice="showHudNotice"
        />
      </Teleport>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue';
import TerminalPane from './TerminalPane.vue';
import type { OpenTerminalTab, SplitMode } from '../types';
import { adjustFontSize, terminalPrefs } from '../utils/terminalPrefs';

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
const hudNotice = ref('');
const searchOpenByPane = reactive<Record<number, boolean>>({});
const searchQueryByPane = reactive<Record<number, string>>({});
const paneRefs = new Map<string, InstanceType<typeof TerminalPane>>();
const searchInputRefs = new Map<number, HTMLInputElement>();
let noticeTimer: number | null = null;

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

function showHudNotice(msg: string) {
  hudNotice.value = msg;
  if (noticeTimer !== null) {
    clearTimeout(noticeTimer);
  }
  noticeTimer = window.setTimeout(() => {
    hudNotice.value = '';
  }, 2600);
}

function setPaneRef(tabId: string, el: unknown) {
  if (el) {
    paneRefs.set(tabId, el as InstanceType<typeof TerminalPane>);
  } else {
    paneRefs.delete(tabId);
  }
}

function setSearchInputRef(paneIdx: number, el: unknown) {
  if (el) {
    searchInputRefs.set(paneIdx, el as HTMLInputElement);
  } else {
    searchInputRefs.delete(paneIdx);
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

function activeTabForPane(paneIdx: number): OpenTerminalTab | null {
  const paneTabs = tabsInPane(paneIdx);
  if (paneTabs.length === 0) return null;
  const activeId = props.activeTabByPane[paneIdx];
  return paneTabs.find((t) => t.tabId === activeId) ?? paneTabs[0];
}

function isTabVisible(tab: OpenTerminalTab): boolean {
  const p = effectivePane(tab);
  const active = activeTabForPane(p);
  return active?.tabId === tab.tabId;
}

function tabTooltip(tab: OpenTerminalTab): string {
  const base = `${tab.protocol.toUpperCase()} ${tab.host}:${tab.port}`;
  return tab.notes ? `${base}\n备注: ${tab.notes}` : base;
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

function clearActivePane(paneIdx: number) {
  const active = activeTabForPane(paneIdx);
  if (active) {
    paneRefs.get(active.tabId)?.clearTerminal();
    paneRefs.get(active.tabId)?.focusTerminal();
  }
}

function togglePaneSearch(paneIdx: number) {
  const next = !searchOpenByPane[paneIdx];
  searchOpenByPane[paneIdx] = next;
  if (next) {
    void nextTick(() => {
      const input = searchInputRefs.get(paneIdx);
      input?.focus();
      input?.select();
    });
  } else {
    const active = activeTabForPane(paneIdx);
    if (active) paneRefs.get(active.tabId)?.focusTerminal();
  }
}

function toggleFocusedSearch() {
  const paneIdx = props.focusedPane < visiblePaneCount.value ? props.focusedPane : 0;
  if (!activeTabForPane(paneIdx)) {
    showHudNotice('请先在当前分屏打开一个终端再搜索');
    return;
  }
  togglePaneSearch(paneIdx);
}

function focusTabTerminal(tabId: string) {
  void nextTick(() => {
    const inst = paneRefs.get(tabId);
    inst?.fitAndResize();
    inst?.focusTerminal();
  });
}

function closeSearch(paneIdx: number) {
  searchOpenByPane[paneIdx] = false;
  const active = activeTabForPane(paneIdx);
  if (active) paneRefs.get(active.tabId)?.focusTerminal();
}

function handleToggleSearchFromTab(tabId: string) {
  const tab = props.tabs.find((t) => t.tabId === tabId);
  if (!tab) return;
  const p = effectivePane(tab);
  togglePaneSearch(p);
}

function runSearch(paneIdx: number, dir: 'next' | 'prev') {
  const active = activeTabForPane(paneIdx);
  const query = searchQueryByPane[paneIdx] || '';
  if (!active || !query) return;
  const inst = paneRefs.get(active.tabId);
  const found = dir === 'next' ? inst?.findNext(query) : inst?.findPrevious(query);
  if (!found) {
    showHudNotice(`未找到匹配 "${query}"`);
  }
}

function changeFont(delta: number) {
  const size = adjustFontSize(delta);
  showHudNotice(`终端字号: ${size}px`);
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

defineExpose({
  toggleFocusedSearch,
  showHudNotice,
  focusTabTerminal,
});
</script>
