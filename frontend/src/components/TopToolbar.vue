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

      <button class="tool-btn" title="终端控制与交互设置" @click="$emit('open-settings')">
        <span class="tool-icon">⚙️</span>
        <span class="tool-label">Settings</span>
      </button>

      <button
        class="tool-btn"
        :title="terminalPrefs.theme === 'warm' ? '当前：明暖护眼，点击切换为深邃暗夜' : '当前：深邃暗夜，点击切换为明暖护眼'"
        @click="toggleAppTheme"
      >
        <span class="tool-icon">{{ terminalPrefs.theme === 'warm' ? '☀️' : '🌙' }}</span>
        <span class="tool-label">{{ terminalPrefs.theme === 'warm' ? '明暖护眼' : '深邃暗夜' }}</span>
      </button>

      <button class="tool-btn" title="查看快捷键说明与使用帮助 (F1 / Alt+H)" @click="$emit('open-help')">
        <span class="tool-icon">❓</span>
        <span class="tool-label">Help</span>
      </button>
    </div>

    <div class="ribbon-right">
      <button
        class="user-pill user-pill-btn"
        type="button"
        title="点击管理账号密码与 2FA 双因素认证"
        @click="$emit('open-account')"
      >
        <span>🛡️</span>
        <span>{{ user.username }}</span>
        <span class="badge-2fa" :class="user.totp_enabled ? 'on' : 'off'">
          {{ user.totp_enabled ? '2FA ON' : '2FA OFF' }}
        </span>
        <span style="font-size: 10px; color: var(--text-muted)">▾</span>
      </button>
      <button class="btn btn-sm" @click="$emit('logout')">退出</button>
    </div>
  </header>
</template>

<script setup lang="ts">
import type { AuthUser, SplitMode } from '../types';
import { terminalPrefs, toggleAppTheme } from '../utils/terminalPrefs';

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
  (e: 'open-account'): void;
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

