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
import { Terminal, type ITheme } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { SearchAddon } from '@xterm/addon-search';
import { buildTerminalWSUrl } from '../api/client';
import type { OpenTerminalTab } from '../types';
import {
  copyTextToClipboard,
  readTextFromClipboard,
  terminalPrefs,
  type AppTheme,
} from '../utils/terminalPrefs';

const props = defineProps<{
  tab: OpenTerminalTab;
}>();

const emit = defineEmits<{
  (e: 'state-change', tabId: string, state: OpenTerminalTab['state']): void;
  (e: 'user-input', tabId: string, data: string): void;
  (e: 'focus-tab', tabId: string): void;
  (e: 'toggle-search', tabId: string): void;
  (e: 'search-results', tabId: string, resultIndex: number, resultCount: number): void;
  (e: 'open-context-menu', tabId: string, x: number, y: number, hasSelection: boolean): void;
  (e: 'session-updated'): void;
  (e: 'legacy-enabled', tabId: string): void;
  (e: 'request-reconnect', tabId: string): void;
  (e: 'notice', message: string): void;
}>();

const containerRef = ref<HTMLElement | null>(null);
const encoder = new TextEncoder();

const DARK_XTERM_THEME: ITheme = {
  background: '#0b0e14',
  foreground: '#e5e7eb',
  cursor: '#38bdf8',
  cursorAccent: '#0b0e14',
  selectionBackground: 'rgba(59, 130, 246, 0.35)',
};

const WARM_XTERM_THEME: ITheme = {
  background: '#faf6eb',
  foreground: '#3b3126',
  cursor: '#b45309',
  cursorAccent: '#faf6eb',
  selectionBackground: 'rgba(180, 83, 9, 0.22)',
  black: '#4a3f33',
  red: '#b91c1c',
  green: '#15803d',
  yellow: '#a16207',
  blue: '#1d4ed8',
  magenta: '#9333ea',
  cyan: '#0e7490',
  white: '#786b59',
  brightBlack: '#6e604f',
  brightRed: '#dc2626',
  brightGreen: '#16a34a',
  brightYellow: '#b45309',
  brightBlue: '#2563eb',
  brightMagenta: '#a855f7',
  brightCyan: '#0891b2',
  brightWhite: '#261e16',
};

function getXtermTheme(theme: AppTheme): ITheme {
  return theme === 'warm' ? WARM_XTERM_THEME : DARK_XTERM_THEME;
}

function getSearchDecorations(theme: AppTheme) {
  if (theme === 'warm') {
    return {
      matchBackground: '#fde68a',
      matchBorder: '#d97706',
      matchOverviewRuler: '#d97706',
      activeMatchBackground: '#c2410c',
      activeMatchBorder: '#9a3412',
      activeMatchColorOverviewRuler: '#c2410c',
    };
  }
  return {
    matchBackground: '#334155',
    matchBorder: '#64748b',
    matchOverviewRuler: '#64748b',
    activeMatchBackground: '#d97706',
    activeMatchBorder: '#fbbf24',
    activeMatchColorOverviewRuler: '#f59e0b',
  };
}

let term: Terminal | null = null;
let fitAddon: FitAddon | null = null;
let searchAddon: SearchAddon | null = null;
let ws: WebSocket | null = null;
let resizeObserver: ResizeObserver | null = null;
let heartbeatTimer: number | null = null;
let printedNoteBanner = false;
let printedReconnectHint = false;

function writeReconnectHint() {
  if (!term || printedReconnectHint) return;
  printedReconnectHint = true;
  term.writeln('\x1b[90m[NetOps] 按 Enter / R / Alt+R / Ctrl+R 可立即重连\x1b[0m');
}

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

function copySelection() {
  if (!term || !term.hasSelection()) return;
  const sel = term.getSelection();
  void copyTextToClipboard(sel).then((ok) => {
    if (ok) showNotice('已复制选中内容');
  });
  term.clearSelection();
}

function findNext(query: string, incremental = false): boolean {
  if (!searchAddon || !query) {
    searchAddon?.clearDecorations();
    emit('search-results', props.tab.tabId, -1, 0);
    return false;
  }
  return searchAddon.findNext(query, {
    caseSensitive: false,
    incremental,
    decorations: getSearchDecorations(terminalPrefs.theme),
  });
}

function findPrevious(query: string): boolean {
  if (!searchAddon || !query) {
    searchAddon?.clearDecorations();
    emit('search-results', props.tab.tabId, -1, 0);
    return false;
  }
  return searchAddon.findPrevious(query, {
    caseSensitive: false,
    decorations: getSearchDecorations(terminalPrefs.theme),
  });
}

function clearSearchHighlights() {
  searchAddon?.clearDecorations();
  emit('search-results', props.tab.tabId, -1, 0);
}

function exportBufferText(): string {
  if (!term) return '';
  const buf = term.buffer.active;
  const lines: string[] = [];
  for (let i = 0; i < buf.length; i++) {
    const line = buf.getLine(i);
    if (line) {
      lines.push(line.translateToString(true));
    }
  }
  while (lines.length > 0 && lines[lines.length - 1] === '') {
    lines.pop();
  }
  return lines.join('\n') + (lines.length > 0 ? '\n' : '');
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
    showNotice('当前 HTTP 环境浏览器禁止 JS 读取剪贴板，请使用 Ctrl+V 粘贴（使用 HTTPS 访问后可用）');
  } else {
    showNotice('无法读取剪贴板，请检查浏览器权限或使用 Ctrl+V 粘贴');
  }
}

function handleContextMenu(e: MouseEvent) {
  e.preventDefault();
  if (terminalPrefs.rightClickMode === 'menu') {
    emit('open-context-menu', props.tab.tabId, e.clientX, e.clientY, term?.hasSelection() ?? false);
    return;
  }
  focusTerminal();
  void pasteFromClipboard();
}

function handleWheel(e: WheelEvent) {
  if (!(e.ctrlKey || e.metaKey)) return;
  e.preventDefault();
  e.stopPropagation();
  const delta = e.deltaY < 0 ? 1 : -1;
  const current = terminalPrefs.fontSize;
  const next = Math.min(28, Math.max(10, Math.round((current + delta) * 2) / 2));
  terminalPrefs.fontSize = next;
  showNotice(`终端字号: ${next}px (Ctrl+0 重置)`);
}

function connectWS(ticket: string) {
  if (!term) return;
  if (ws) {
    ws.onclose = null;
    ws.onerror = null;
    ws.close();
    ws = null;
  }

  printedReconnectHint = false;
  emit('state-change', props.tab.tabId, 'connecting');
  const cols = term.cols || 120;
  const rows = term.rows || 36;
  const wsUrl = buildTerminalWSUrl(ticket, cols, rows);

  const sock = new WebSocket(wsUrl);
  sock.binaryType = 'arraybuffer';
  ws = sock;

  sock.onmessage = (ev) => {
    if (!term || ws !== sock) return;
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
            if (msg.legacy_ssh === true) {
              emit('legacy-enabled', props.tab.tabId);
            }
            fitAndResize();
          } else if (msg.state === 'connecting') {
            printedReconnectHint = false;
  emit('state-change', props.tab.tabId, 'connecting');
            term.writeln(`\x1b[33m[NetOps] ${msg.message}\x1b[0m`);
            if (props.tab.notes && !printedNoteBanner) {
              printedNoteBanner = true;
              term.writeln(`\x1b[36m[Note] ${props.tab.notes}\x1b[0m`);
            }
          } else if (msg.state === 'closed') {
            emit('state-change', props.tab.tabId, 'closed');
            term.writeln(`\r\n\x1b[31m[NetOps] ${msg.message || 'Session closed'}\x1b[0m`);
            writeReconnectHint();
          }
        } else if (msg.type === 'error') {
          emit('state-change', props.tab.tabId, 'error');
          term.writeln(`\r\n\x1b[31m[Error] ${msg.message}\x1b[0m`);
        } else if (msg.type === 'session_updated') {
          if (msg.legacy_ssh === true) {
            emit('legacy-enabled', props.tab.tabId);
          }
          emit('session-updated');
          showNotice(typeof msg.notice === 'string' && msg.notice ? msg.notice : '已自动保存更新后的设备配置');
        }
      } catch {
        // Ignore malformed control packet
      }
    }
  };

  sock.onerror = () => {
    if (ws === sock) {
      emit('state-change', props.tab.tabId, 'error');
    }
  };

  sock.onclose = () => {
    if (ws === sock) {
      if (props.tab.state !== 'error') {
        emit('state-change', props.tab.tabId, 'closed');
      }
      if (!printedReconnectHint && term) {
        term.writeln('\r\n\x1b[31m[NetOps] 连接已断开\x1b[0m');
        writeReconnectHint();
      }
    }
  };
}

function reconnect(newTicket: string) {
  term?.writeln('\r\n\x1b[33m[NetOps] Reconnecting...\x1b[0m');
  connectWS(newTicket);
  focusTerminal();
}

watch(
  () => terminalPrefs.fontSize,
  (size) => {
    if (!term) return;
    term.options.fontSize = size;
    fitAndResize();
  },
);

watch(
  () => terminalPrefs.theme,
  (theme) => {
    if (!term) return;
    term.options.theme = getXtermTheme(theme);
  },
);

onMounted(() => {
  term = new Terminal({
    allowProposedApi: true,
    cursorBlink: true,
    fontSize: terminalPrefs.fontSize,
    fontFamily: "'JetBrains Mono', 'Fira Code', Consolas, monospace",
    scrollback: 5000,
    theme: getXtermTheme(terminalPrefs.theme),
  });
  fitAddon = new FitAddon();
  searchAddon = new SearchAddon();
  term.loadAddon(fitAddon);
  term.loadAddon(searchAddon);

  searchAddon.onDidChangeResults((ev) => {
    emit('search-results', props.tab.tabId, ev.resultIndex, ev.resultCount);
  });

  term.attachCustomKeyEventHandler((e: KeyboardEvent) => {
    const key = e.key.toLowerCase();
    const ctrlOrMeta = e.ctrlKey || e.metaKey;

    if (e.key === 'F1') {
      return false;
    }
    if (e.altKey && !ctrlOrMeta && ['1', '2', '3', '4', '5', '6', '7', '8', '9', 'w', 'q', 'm', 'h', 'f', 'r'].includes(key)) {
      return false;
    }

    // Disconnected quick-reconnect (MobaXterm-style): Enter or R reconnects immediately
    if (
      (props.tab.state === 'closed' || props.tab.state === 'error') &&
      !ctrlOrMeta &&
      !e.altKey &&
      (e.key === 'Enter' || (!e.shiftKey && key === 'r'))
    ) {
      if (e.type === 'keydown' && !e.repeat) {
        e.preventDefault();
        emit('request-reconnect', props.tab.tabId);
      }
      return false;
    }

    // Smart Ctrl+R: when disconnected let global handler reconnect; when connected pass \x12 (bash reverse-i-search)
    if (ctrlOrMeta && !e.altKey && !e.shiftKey && key === 'r') {
      if (props.tab.state === 'closed' || props.tab.state === 'error') {
        return false;
      }
      return true;
    }

    // Smart Ctrl+C: copy selection when present, otherwise pass SIGINT (\x03)
    if (ctrlOrMeta && !e.shiftKey && !e.altKey && key === 'c') {
      if (term?.hasSelection()) {
        if (e.type === 'keydown') {
          copySelection();
        }
        return false;
      }
      return true;
    }

    // Ctrl+Shift+C or Ctrl+Insert -> copy selection
    if ((ctrlOrMeta && e.shiftKey && key === 'c') || (e.ctrlKey && !e.shiftKey && e.key === 'Insert')) {
      if (e.type === 'keydown' && term?.hasSelection()) {
        copySelection();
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

    if (ctrlOrMeta && e.shiftKey && key === 'f') {
      return false;
    }

    if (ctrlOrMeta && e.shiftKey && key === 'k') {
      if (e.type === 'keydown') {
        e.preventDefault();
        clearTerminal();
      }
      return false;
    }

    if (
      ctrlOrMeta &&
      !e.altKey &&
      (e.key === '=' ||
        e.key === '+' ||
        e.key === '-' ||
        e.key === '_' ||
        e.key === '0' ||
        e.code === 'Equal' ||
        e.code === 'Minus' ||
        e.code === 'Digit0')
    ) {
      return false;
    }

    return true;
  });

  if (containerRef.value) {
    term.open(containerRef.value);
    fitAddon.fit();
    term.focus();
    containerRef.value.addEventListener('wheel', handleWheel, { passive: false });
  }

  term.onSelectionChange(() => {
    if (!terminalPrefs.copyOnSelect || !term?.hasSelection()) return;
    const sel = term.getSelection();
    if (sel) {
      void copyTextToClipboard(sel);
    }
  });

  connectWS(props.tab.ticket);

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
  copySelection,
  pasteFromClipboard,
  findNext,
  findPrevious,
  clearSearchHighlights,
  exportBufferText,
  reconnect,
});
</script>
