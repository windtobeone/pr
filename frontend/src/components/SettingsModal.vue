<template>
  <div class="modal-backdrop" @click.self="$emit('close')">
    <div class="modal-card">
      <div class="modal-header">
        <h3>🛡️ 账号安全与 2FA 双因素认证</h3>
        <button class="icon-btn" @click="$emit('close')">✕</button>
      </div>

      <div class="modal-body">
        <!-- 2FA Section -->
        <div style="border: 1px solid var(--border-subtle); border-radius: 8px; padding: 12px; display: flex; flex-direction: column; gap: 10px">
          <div style="display: flex; align-items: center; justify-content: space-between">
            <strong>TOTP 双因素认证 (推荐公网访问必开)</strong>
            <span class="badge-2fa" :class="user.totp_enabled ? 'on' : 'off'">
              {{ user.totp_enabled ? '已启用' : '未启用' }}
            </span>
          </div>
          <div v-if="errorMsg" class="alert-error">{{ errorMsg }}</div>
          <div v-if="infoMsg" class="alert-info">{{ infoMsg }}</div>

          <template v-if="!user.totp_enabled">
            <button v-if="!pendingSecret" class="btn btn-primary btn-sm" @click="start2FASetup">
              生成绑定二维码
            </button>
            <div v-else class="qr-box">
              <img v-if="qrDataUrl" :src="qrDataUrl" alt="TOTP QR Code" width="168" height="168" />
              <div style="font-size: 12px; color: var(--text-secondary)">
                密钥: <code>{{ pendingSecret }}</code>
              </div>
              <form novalidate style="display: flex; gap: 8px; width: 100%" @submit.prevent="confirmEnable2FA">
                <input
                  v-model="enableCode"
                  class="input-field"
                  placeholder="输入认证器 6 位验证码"
                  maxlength="6"
                />
                <button class="btn btn-primary btn-sm" type="submit">验证并启用</button>
              </form>
            </div>
          </template>

          <template v-else>
            <form novalidate style="display: flex; flex-direction: column; gap: 8px" @submit.prevent="confirmDisable2FA">
              <div style="font-size: 12px; color: var(--text-secondary)">关闭 2FA 需校验当前密码与动态验证码：</div>
              <div class="form-grid">
                <input
                  v-model="disablePassword"
                  type="password"
                  class="input-field"
                  placeholder="当前密码"
                />
                <input
                  v-model="disableCode"
                  class="input-field"
                  placeholder="6 位验证码"
                  maxlength="6"
                />
              </div>
              <div>
                <button class="btn btn-danger btn-sm" type="submit">关闭 2FA</button>
              </div>
            </form>
          </template>
        </div>

        <!-- Terminal UX & Shortcuts Section -->
        <div style="border: 1px solid var(--border-subtle); border-radius: 8px; padding: 12px; display: flex; flex-direction: column; gap: 8px">
          <div style="display: flex; align-items: center; justify-content: space-between">
            <strong>终端交互与快捷键设置 (本地浏览器生效)</strong>
            <button class="btn btn-sm" type="button" @click="resetFontSize">重置字号 ({{ DEFAULT_FONT_SIZE }}px)</button>
          </div>

          <label class="checkbox-row">
            <input v-model="terminalPrefs.copyOnSelect" type="checkbox" />
            <span>选中即自动复制 (MobaXterm 经典习惯)</span>
          </label>

          <label class="checkbox-row">
            <input v-model="terminalPrefs.ctrlVPaste" type="checkbox" />
            <span>允许 Ctrl+V 直接粘贴（关闭则仅用 Ctrl+Shift+V / Shift+Insert，适合重度 vim 用户）</span>
          </label>

          <div class="form-group">
            <label>终端内鼠标右键行为</label>
            <select v-model="terminalPrefs.rightClickMode" class="input-field">
              <option value="paste">直接粘贴剪贴板（MobaXterm 经典习惯）</option>
              <option value="menu">弹出深色功能菜单（复制 / 粘贴 / 搜索 / 清屏 / 导出日志 / 重连）</option>
            </select>
          </div>

          <div style="font-size: 11.5px; color: var(--text-secondary); line-height: 1.6; border-top: 1px solid var(--border-subtle); padding-top: 8px">
            <div><strong>快捷键速查：</strong></div>
            <div>• 复制：智能 <code>Ctrl+C</code>（有选区时复制，无选区发中断） / <code>Ctrl+Shift+C</code> / <code>Ctrl+Insert</code></div>
            <div>• 粘贴：<code>Ctrl+V</code> / <code>Ctrl+Shift+V</code> / <code>Shift+Insert</code> / 鼠标右键</div>
            <div>• 缩放与搜索：终端内 <code>Ctrl+滚轮</code> / 全局 <code>Ctrl+=/-/0</code> 调字号；<code>Alt+F</code>（或 <code>Ctrl+Shift+F</code>）搜索；<code>Ctrl+Shift+K</code> 清屏</div>
            <div>• 工作台：<code>Alt+1..9</code> 切标签；<code>Alt+W</code> 关标签；<code>Alt+Q</code> 快速连接；<code>Alt+M</code> 切换 MultiExec</div>
          </div>
        </div>

        <!-- Change Password Section -->
        <form
          novalidate
          style="border: 1px solid var(--border-subtle); border-radius: 8px; padding: 12px; display: flex; flex-direction: column; gap: 10px"
          @submit.prevent="submitPasswordChange"
        >
          <strong>修改登录密码</strong>
          <div class="form-group">
            <label>当前密码</label>
            <input v-model="currentPassword" type="password" class="input-field" />
          </div>
          <div class="form-group">
            <label>新密码 (至少 8 位)</label>
            <input v-model="newPassword" type="password" class="input-field" />
          </div>
          <div style="display: flex; align-items: center; gap: 10px; flex-wrap: wrap">
            <button class="btn btn-sm" type="submit">更新密码</button>
            <span v-if="pwInfoMsg" style="font-size: 12.5px; color: #4ade80; font-weight: 500">
              ✓ {{ pwInfoMsg }}
            </span>
            <span v-if="pwErrorMsg" style="font-size: 12.5px; color: #fca5a5; font-weight: 500">
              ✕ {{ pwErrorMsg }}
            </span>
          </div>
        </form>
      </div>

      <div class="modal-footer">
        <button class="btn" @click="$emit('close')">关闭</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import QRCode from 'qrcode';
import { api, ApiError } from '../api/client';
import type { AuthUser } from '../types';
import { DEFAULT_FONT_SIZE, resetFontSize, terminalPrefs } from '../utils/terminalPrefs';

const props = defineProps<{
  user: AuthUser;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'user-updated', user: AuthUser): void;
}>();

const errorMsg = ref('');
const infoMsg = ref('');

const pendingSecret = ref('');
const qrDataUrl = ref('');
const enableCode = ref('');

const disablePassword = ref('');
const disableCode = ref('');

const currentPassword = ref('');
const newPassword = ref('');
const pwErrorMsg = ref('');
const pwInfoMsg = ref('');

async function start2FASetup() {
  errorMsg.value = '';
  infoMsg.value = '';
  try {
    const res = await api.setup2FA();
    pendingSecret.value = res.secret;
    qrDataUrl.value = await QRCode.toDataURL(res.otpauth_url, { width: 180, margin: 1 });
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '生成 2FA 密钥失败';
  }
}

async function confirmEnable2FA() {
  if (!enableCode.value.trim()) {
    errorMsg.value = '请输入 6 位动态验证码';
    return;
  }
  errorMsg.value = '';
  infoMsg.value = '';
  try {
    await api.enable2FA(enableCode.value);
    pendingSecret.value = '';
    qrDataUrl.value = '';
    enableCode.value = '';
    infoMsg.value = '2FA 双因素认证已启用！';
    emit('user-updated', { ...props.user, totp_enabled: true });
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '验证码错误';
  }
}

async function confirmDisable2FA() {
  if (!disablePassword.value || !disableCode.value.trim()) {
    errorMsg.value = '请填写当前密码与 6 位验证码';
    return;
  }
  errorMsg.value = '';
  infoMsg.value = '';
  try {
    await api.disable2FA(disablePassword.value, disableCode.value);
    disablePassword.value = '';
    disableCode.value = '';
    infoMsg.value = '2FA 已关闭';
    emit('user-updated', { ...props.user, totp_enabled: false });
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '关闭 2FA 失败';
  }
}

async function submitPasswordChange() {
  pwErrorMsg.value = '';
  pwInfoMsg.value = '';
  if (!currentPassword.value) {
    pwErrorMsg.value = '请输入当前密码';
    return;
  }
  if (newPassword.value.length < 8) {
    pwErrorMsg.value = '新密码至少需要 8 位';
    return;
  }
  try {
    await api.changePassword(currentPassword.value, newPassword.value);
    currentPassword.value = '';
    newPassword.value = '';
    pwInfoMsg.value = '登录密码已更新';
  } catch (err) {
    pwErrorMsg.value = err instanceof ApiError ? err.message : '修改密码失败';
  }
}
</script>

