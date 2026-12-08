<template>
  <div class="modal-backdrop" @click.self="$emit('close')" @keydown.esc.prevent="$emit('close')">
    <div class="modal-card">
      <div class="modal-header">
        <h3>🛡️ 账号安全与 2FA 双因素认证 ({{ user.username }})</h3>
        <button class="icon-btn" type="button" @click="$emit('close')">✕</button>
      </div>

      <div class="modal-body">
        <!-- 2FA Section -->
        <div
          style="border: 1px solid var(--border-subtle); border-radius: 8px; padding: 14px; display: flex; flex-direction: column; gap: 10px"
        >
          <div style="display: flex; align-items: center; justify-content: space-between">
            <strong>TOTP 双因素认证 (推荐公网访问必开)</strong>
            <span class="badge-2fa" :class="user.totp_enabled ? 'on' : 'off'">
              {{ user.totp_enabled ? '已启用' : '未启用' }}
            </span>
          </div>
          <div v-if="errorMsg" class="alert-error">{{ errorMsg }}</div>
          <div v-if="infoMsg" class="alert-info">{{ infoMsg }}</div>

          <template v-if="!user.totp_enabled">
            <div>
              <button v-if="!pendingSecret" class="btn btn-primary btn-sm" type="button" @click="start2FASetup">
                生成绑定二维码
              </button>
            </div>
            <div v-if="pendingSecret" class="qr-box">
              <img v-if="qrDataUrl" :src="qrDataUrl" alt="TOTP QR Code" width="168" height="168" />
              <div style="font-size: 12px; color: var(--text-secondary)">
                密钥: <code>{{ pendingSecret }}</code>
              </div>
              <form novalidate style="display: flex; gap: 8px; width: 100%; align-items: center" @submit.prevent="confirmEnable2FA">
                <input
                  v-model="enableCode"
                  class="input-field"
                  placeholder="输入认证器 6 位验证码"
                  maxlength="6"
                />
                <button class="btn btn-primary btn-sm" type="submit" style="flex-shrink: 0; height: 36px">
                  验证并启用
                </button>
              </form>
            </div>
          </template>

          <template v-else>
            <form novalidate style="display: flex; flex-direction: column; gap: 10px" @submit.prevent="confirmDisable2FA">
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

        <!-- Change Password Section -->
        <form
          novalidate
          style="border: 1px solid var(--border-subtle); border-radius: 8px; padding: 14px; display: flex; flex-direction: column; gap: 10px"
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
            <span v-if="pwInfoMsg" style="font-size: 12.5px; color: var(--success-text); font-weight: 500">
              ✓ {{ pwInfoMsg }}
            </span>
            <span v-if="pwErrorMsg" style="font-size: 12.5px; color: var(--danger-text); font-weight: 500">
              ✕ {{ pwErrorMsg }}
            </span>
          </div>
        </form>
      </div>

      <div class="modal-footer">
        <button class="btn" type="button" @click="$emit('close')">关闭</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import QRCode from 'qrcode';
import { api, ApiError } from '../api/client';
import type { AuthUser } from '../types';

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

