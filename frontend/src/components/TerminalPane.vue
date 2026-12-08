<template>
  <div ref="containerRef" class="terminal-instance" @mousedown="$emit('focus-tab', tab.tabId)"></div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { buildTerminalWSUrl } from '../api/client';
import type { OpenTerminalTab } from '../types';

const props = defineProps<{
  tab: OpenTerminalTab;
}>();

const emit = defineEmits<{
  (e: 'state-change', tabId: string, state: OpenTerminalTab['state']): void;
  (e: 'user-input', tabId: string, data: string): void;
  (e: 'focus-tab', tabId: string): void;
}>();

const containerRef = ref<HTMLElement | null>(null);
const encoder = new TextEncoder();

let term: Terminal | null = null;
let fitAddon: FitAddon | null = null;
let ws: WebSocket | null = null;
let resizeObserver: ResizeObserver | null = null;
let heartbeatTimer: number | null = null;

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

onMounted(() => {
  term = new Terminal({
    cursorBlink: true,
    fontSize: 13.5,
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
  term.loadAddon(fitAddon);

  if (containerRef.value) {
    term.open(containerRef.value);
    fitAddon.fit();
  }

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
  resizeObserver?.disconnect();
  ws?.close();
  term?.dispose();
});

defineExpose({
  sendRaw,
  fitAndResize,
  focusTerminal,
});
</script>

