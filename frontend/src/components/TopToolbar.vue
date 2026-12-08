<template>
  <header class="ribbon">
    <div class="ribbon-left">
      <div class="brand-chip">
        <span class="brand-logo">NO</span>
        <span>NetOps Bastion</span>
      </div>

      <button class="tool-btn" title="新建保存的设备会话" @click="$emit('new-session')">
        <span class="tool-icon">🖥️</span>
        <span class="tool-label">Session</span>
      </button>

      <button class="tool-btn" title="快速连接 SSH / Telnet" @click="$emit('quick-connect')">
        <span class="tool-icon">⚡</span>
        <span class="tool-label">QuickConn</span>
      </button>

      <div class="split-group" title="终端分屏布局">
        <button
          v-for="mode in splitModes"
          :key="mode.value"
          class="split-btn"
          :class="{ active: splitMode === mode.value }"
          @click="$emit('change-split', mode.value)"
        >
          {{ mode.label }}
        </button>
      </div>

      <button
        class="tool-btn"
        :class="{ active: multiExecEnabled }"
        title="开启/关闭 MultiExec 批量命令广播"
        @click="$emit('toggle-multiexec')"
      >
        <span class="tool-icon">📡</span>
        <span class="tool-label">MultiExec</span>
      </button>

      <button class="tool-btn" title="查看操作审计日志与会话记录" @click="$emit('open-audit')">
        <span class="tool-icon">📋</span>
        <span class="tool-label">Audit</span>
      </button>

      <button class="tool-btn" title="账号密码、2FA 与终端快捷键设置" @click="$emit('open-settings')">
        <span class="tool-icon">🛡️</span>
        <span class="tool-label">Settings</span>
      </button>

      <button class="tool-btn" title="查看快捷键说明与使用帮助 (F1 / Alt+H)" @click="$emit('open-help')">
        <span class="tool-icon">❓</span>
        <span class="tool-label">Help</span>
      </button>
    </div>

    <div class="ribbon-right">
      <div class="user-pill">
        <span>{{ user.username }}</span>
        <span class="badge-2fa" :class="user.totp_enabled ? 'on' : 'off'">
          {{ user.totp_enabled ? '2FA ON' : '2FA OFF' }}
        </span>
      </div>
      <button class="btn btn-sm" @click="$emit('logout')">退出</button>
    </div>
  </header>
</template>

<script setup lang="ts">
import type { AuthUser, SplitMode } from '../types';

defineProps<{
  user: AuthUser;
  splitMode: SplitMode;
  multiExecEnabled: boolean;
}>();

defineEmits<{
  (e: 'new-session'): void;
  (e: 'quick-connect'): void;
  (e: 'change-split', mode: SplitMode): void;
  (e: 'toggle-multiexec'): void;
  (e: 'open-audit'): void;
  (e: 'open-settings'): void;
  (e: 'open-help'): void;
  (e: 'logout'): void;
}>();

const splitModes: Array<{ value: SplitMode; label: string }> = [
  { value: '1x1', label: '1x1' },
  { value: '1x2', label: '1x2 左右' },
  { value: '2x1', label: '2x1 上下' },
  { value: '2x2', label: '2x2 四屏' },
];
</script>

