<template>
  <div
    ref="containerRef"
    class="terminal-instance"
    @mousedown="$emit('focus-tab', tab.tabId)"
    @contextmenu="handleContextMenu"
  ></div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { SearchAddon } from '@xterm/addon-search';
import { buildTerminalWSUrl } from '../api/client';
import type { OpenTerminalTab } from '../types';
import {
  adjustFontSize,
  copyTextToClipboard,
  readTextFromClipboard,
  resetFontSize,
  terminalPrefs,
} from '../utils/terminalPrefs';

const props = defineProps<{
  tab: OpenTerminalTab;
}>();

const emit = defineEmits<{
  (e: 'state-change', tabId: string, state: OpenTerminalTab['state']): void;
  (e: 'user-input', tabId: string, data: string): void;
  (e: 'focus-tab', tabId: string): void;
  (e: 'toggle-search', tabId: string): void;
  (e: 'notice', message: string): void;
}>();

const containerRef = ref<HTMLElement | null>(null);
const encoder = new TextEncoder();

let term: Terminal | null = null;
let fitAddon: FitAddon | null = null;
let searchAddon: SearchAddon | null = null;
let ws: WebSocket | null = null;
let resizeObserver: ResizeObserver | null = null;
let heartbeatTimer: number | null = null;
let printedNoteBanner = false;

function showNotice(msg: string) {
  emit('notice', msg);
}

function sendRaw(data: string) {
  if (ws && ws.readyState === WebSocket.OPEN) {
    ws.send(encoder.encode(data));
  }
}

function fitAndResize() {
  if (!term || !fitAddon || !containerRef.value) return;
  if (containerRef.value.offsetWidth === 0 || containerRef.value.offsetHeight === 0) return;
  fitAddon.fit();
  if (ws && ws.readyState === WebSocket.OPEN) {
    ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
  }
}

function focusTerminal() {
  term?.focus();
}

function clearTerminal() {
  term?.clear();
  showNotice('已清空当前终端缓冲');
}

function findNext(query: string): boolean {
  if (!searchAddon || !query) return false;
  return searchAddon.findNext(query, { caseSensitive: false });
}

function findPrevious(query: string): boolean {
  if (!searchAddon || !query) return false;
  return searchAddon.findPrevious(query, { caseSensitive: false });
}

async function pasteFromClipboard() {
  if (!term) return;
  const res = await readTextFromClipboard();
  if (res.ok) {
    if (res.text) {
      term.paste(res.text);
    }
    return;
  }
  if (res.blockedByHttp) {
    showNotice('当前 HTTP 环境浏览器禁止 JS 读取剪贴板，请使用 Ctrl+V 粘贴（通过 VPS HTTPS 访问后右键粘贴自动可用）');
  } else {
    showNotice('无法读取剪贴板，请检查浏览器权限或使用 Ctrl+V 粘贴');
  }
}

function handleContextMenu(e: MouseEvent) {
  if (!terminalPrefs.rightClickPaste) return;
  e.preventDefault();
  focusTerminal();
  void pasteFromClipboard();
}

function handleWheel(e: WheelEvent) {
  if (!(e.ctrlKey || e.metaKey)) return;
  e.preventDefault();
  e.stopPropagation();
  const delta = e.deltaY < 0 ? 1 : -1;
  const size = adjustFontSize(delta);
  showNotice(`终端字号: ${size}px (Ctrl+0 重置)`);
}

watch(
  () => terminalPrefs.fontSize,
  (size) => {
    if (!term) return;
    term.options.fontSize = size;
    fitAndResize();
  },
);

onMounted(() => {
  term = new Terminal({
    cursorBlink: true,
    fontSize: terminalPrefs.fontSize,
    fontFamily: "'JetBrains Mono', 'Fira Code', Consolas, monospace",
    scrollback: 5000,
    theme: {
      background: '#0b0e14',
      foreground: '#e5e7eb',
      cursor: '#38bdf8',
      selectionBackground: 'rgba(59, 130, 246, 0.35)',
    },
  });
  fitAddon = new FitAddon();
  searchAddon = new SearchAddon();
  term.loadAddon(fitAddon);
  term.loadAddon(searchAddon);

  term.attachCustomKeyEventHandler((e: KeyboardEvent) => {
    const key = e.key.toLowerCase();
    const ctrlOrMeta = e.ctrlKey || e.metaKey;

    // Allow workspace F1 / Alt shortcuts to bubble to window without sending ESC sequences to device
    if (e.key === 'F1') {
      return false;
    }
    if (e.altKey && !ctrlOrMeta && ['1', '2', '3', '4', '5', '6', '7', '8', '9', 'w', 'q', 'm', 'h'].includes(key)) {
      return false;
    }

    // Smart Ctrl+C: copy selection when present, otherwise pass SIGINT (\x03)
    if (ctrlOrMeta && !e.shiftKey && !e.altKey && key === 'c') {
      if (term?.hasSelection()) {
        if (e.type === 'keydown') {
          const sel = term.getSelection();
          void copyTextToClipboard(sel).then((ok) => {
            if (ok) showNotice('已复制选中内容');
          });
          term.clearSelection();
        }
        return false;
      }
      return true;
    }

    // Ctrl+Shift+C or Ctrl+Insert -> copy selection
    if ((ctrlOrMeta && e.shiftKey && key === 'c') || (e.ctrlKey && !e.shiftKey && e.key === 'Insert')) {
      if (e.type === 'keydown' && term?.hasSelection()) {
        const sel = term.getSelection();
        void copyTextToClipboard(sel).then((ok) => {
          if (ok) showNotice('已复制选中内容');
        });
        term.clearSelection();
      }
      return false;
    }

    // Ctrl+V -> let native browser paste deliver clipboard text when enabled
    if (ctrlOrMeta && !e.shiftKey && !e.altKey && key === 'v') {
      if (terminalPrefs.ctrlVPaste) {
        return false;
      }
      return true;
    }

    // Ctrl+Shift+V or Shift+Insert -> explicit clipboard paste
    if ((ctrlOrMeta && e.shiftKey && key === 'v') || (!e.ctrlKey && e.shiftKey && e.key === 'Insert')) {
      if (e.type === 'keydown') {
        e.preventDefault();
        void pasteFromClipboard();
      }
      return false;
    }

    // Ctrl+Shift+F -> toggle terminal output search
    if (ctrlOrMeta && e.shiftKey && key === 'f') {
      if (e.type === 'keydown') {
        e.preventDefault();
        emit('toggle-search', props.tab.tabId);
      }
      return false;
    }

    // Ctrl+Shift+K -> clear local scrollback buffer
    if (ctrlOrMeta && e.shiftKey && key === 'k') {
      if (e.type === 'keydown') {
        e.preventDefault();
        clearTerminal();
      }
      return false;
    }

    // Ctrl+= / Ctrl+- / Ctrl+0 -> font size adjust / reset
    if (
      ctrlOrMeta &&
      !e.altKey &&
      (e.key === '=' || e.key === '+' || e.key === '-' || e.key === '_' || e.key === '0')
    ) {
      if (e.type === 'keydown') {
        e.preventDefault();
        if (e.key === '0') {
          const size = resetFontSize();
          showNotice(`终端字号已重置: ${size}px`);
        } else if (e.key === '=' || e.key === '+') {
          const size = adjustFontSize(1);
          showNotice(`终端字号: ${size}px`);
        } else {
          const size = adjustFontSize(-1);
          showNotice(`终端字号: ${size}px`);
        }
      }
      return false;
    }

    return true;
  });

  if (containerRef.value) {
    term.open(containerRef.value);
    fitAddon.fit();
    containerRef.value.addEventListener('wheel', handleWheel, { passive: false });
  }

  term.onSelectionChange(() => {
    if (!terminalPrefs.copyOnSelect || !term?.hasSelection()) return;
    const sel = term.getSelection();
    if (sel) {
      void copyTextToClipboard(sel);
    }
  });

  const cols = term.cols || 120;
  const rows = term.rows || 36;
  const wsUrl = buildTerminalWSUrl(props.tab.ticket, cols, rows);

  ws = new WebSocket(wsUrl);
  ws.binaryType = 'arraybuffer';

  ws.onmessage = (ev) => {
    if (!term) return;
    if (ev.data instanceof ArrayBuffer) {
      term.write(new Uint8Array(ev.data));
      return;
    }
    if (typeof ev.data === 'string') {
      try {
        const msg = JSON.parse(ev.data);
        if (msg.type === 'status') {
          if (msg.state === 'connected') {
            emit('state-change', props.tab.tabId, 'connected');
            fitAndResize();
          } else if (msg.state === 'connecting') {
            emit('state-change', props.tab.tabId, 'connecting');
            term.writeln(`\x1b[33m[NetOps] ${msg.message}\x1b[0m`);
            if (props.tab.notes && !printedNoteBanner) {
              printedNoteBanner = true;
              term.writeln(`\x1b[36m[Note] ${props.tab.notes}\x1b[0m`);
            }
          } else if (msg.state === 'closed') {
            emit('state-change', props.tab.tabId, 'closed');
            term.writeln(`\r\n\x1b[31m[NetOps] ${msg.message || 'Session closed'}\x1b[0m`);
          }
        } else if (msg.type === 'error') {
          emit('state-change', props.tab.tabId, 'error');
          term.writeln(`\r\n\x1b[31m[Error] ${msg.message}\x1b[0m`);
        }
      } catch {
        // Ignore malformed control packet
      }
    }
  };

  ws.onerror = () => {
    emit('state-change', props.tab.tabId, 'error');
  };

  ws.onclose = () => {
    if (props.tab.state !== 'error') {
      emit('state-change', props.tab.tabId, 'closed');
    }
  };

  term.onData((data) => {
    sendRaw(data);
    emit('user-input', props.tab.tabId, data);
  });

  if (containerRef.value) {
    resizeObserver = new ResizeObserver(() => {
      fitAndResize();
    });
    resizeObserver.observe(containerRef.value);
  }

  heartbeatTimer = window.setInterval(() => {
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ type: 'ping' }));
    }
  }, 25000);
});

onBeforeUnmount(() => {
  if (heartbeatTimer !== null) {
    clearInterval(heartbeatTimer);
  }
  containerRef.value?.removeEventListener('wheel', handleWheel);
  resizeObserver?.disconnect();
  ws?.close();
  term?.dispose();
});

defineExpose({
  sendRaw,
  fitAndResize,
  focusTerminal,
  clearTerminal,
  findNext,
  findPrevious,
});
</script>
