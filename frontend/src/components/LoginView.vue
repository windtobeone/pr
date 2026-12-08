<template>
  <div class="auth-screen">
    <div class="auth-card">
      <div style="display: flex; align-items: flex-start; justify-content: space-between; gap: 10px; margin-bottom: 10px">
        <div style="display: flex; align-items: center; gap: 10px">
          <span class="brand-logo">NO</span>
          <div>
            <h1>NetOps Bastion</h1>
            <p class="auth-subtitle" style="margin: 0">
              {{
                !initialized
                  ? '首次运行初始化：创建管理员账号'
                  : challengeToken
                    ? '双因素认证 (2FA TOTP)'
                    : 'WebSSH / WebTelnet 网络设备运维平台'
              }}
            </p>
          </div>
        </div>
        <button
          class="btn btn-sm"
          type="button"
          style="flex-shrink: 0"
          :title="terminalPrefs.theme === 'warm' ? '切换为深邃暗夜主题' : '切换为明暖护眼主题'"
          @click="toggleAppTheme"
        >
          {{ terminalPrefs.theme === 'warm' ? '☀️ 护眼' : '🌙 暗夜' }}
        </button>
      </div>

      <div v-if="errorMsg || bootstrapError" class="alert-error" style="margin-bottom: 12px; display: flex; align-items: center; justify-content: space-between; gap: 8px">
        <span>{{ errorMsg || bootstrapError }}</span>
        <button
          v-if="bootstrapError && !errorMsg"
          class="btn btn-sm"
          type="button"
          @click="$emit('retry-bootstrap')"
        >
          重试
        </button>
      </div>

      <form
        v-if="!initialized"
        novalidate
        @submit.prevent="handleSetup"
        style="display: flex; flex-direction: column; gap: 12px"
      >
        <div class="form-group">
          <label>管理员用户名</label>
          <input v-model="username" class="input-field" placeholder="admin" autocomplete="username" />
        </div>
        <div class="form-group">
          <label>管理员密码 (至少 8 位)</label>
          <input
            v-model="password"
            type="password"
            class="input-field"
            placeholder="••••••••"
            autocomplete="new-password"
          />
        </div>
        <button class="btn btn-primary" type="submit" :disabled="loading">
          {{ loading ? '初始化中...' : '创建管理员并进入系统' }}
        </button>
      </form>

      <form
        v-else-if="!challengeToken"
        novalidate
        @submit.prevent="handleLogin"
        style="display: flex; flex-direction: column; gap: 12px"
      >
        <div class="form-group">
          <label>用户名</label>
          <input v-model="username" class="input-field" placeholder="admin" autocomplete="username" />
        </div>
        <div class="form-group">
          <label>密码</label>
          <input
            v-model="password"
            type="password"
            class="input-field"
            placeholder="••••••••"
            autocomplete="current-password"
          />
        </div>
        <button class="btn btn-primary" type="submit" :disabled="loading">
          {{ loading ? '登录中...' : '登录' }}
        </button>
      </form>

      <form
        v-else
        novalidate
        @submit.prevent="handleTOTP"
        style="display: flex; flex-direction: column; gap: 12px"
      >
        <div class="alert-info">请输入认证器 App 中的 6 位动态验证码</div>
        <div class="form-group">
          <label>TOTP 验证码</label>
          <input
            v-model="totpCode"
            class="input-field"
            placeholder="000000"
            maxlength="6"
            inputmode="numeric"
            autofocus
          />
        </div>
        <div style="display: flex; gap: 8px">
          <button class="btn" type="button" @click="resetChallenge">返回</button>
          <button class="btn btn-primary" style="flex: 1" type="submit" :disabled="loading">
            {{ loading ? '验证中...' : '验证并登录' }}
          </button>
        </div>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import { api, ApiError } from '../api/client';
import type { AuthUser } from '../types';
import { terminalPrefs, toggleAppTheme } from '../utils/terminalPrefs';

const props = defineProps<{
  initialized: boolean;
  bootstrapError?: string;
}>();

const emit = defineEmits<{
  (e: 'authenticated', user: AuthUser): void;
  (e: 'retry-bootstrap'): void;
}>();

const username = ref('admin');
const password = ref('');
const totpCode = ref('');
const challengeToken = ref('');
const loading = ref(false);
const errorMsg = ref('');

function resetChallenge() {
  challengeToken.value = '';
  totpCode.value = '';
  errorMsg.value = '';
}

async function handleSetup() {
  if (username.value.trim().length < 2) {
    errorMsg.value = '管理员用户名至少需要 2 个字符';
    return;
  }
  if (password.value.length < 8) {
    errorMsg.value = '管理员密码至少需要 8 位';
    return;
  }
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await api.authSetup(username.value, password.value);
    emit('authenticated', res.user);
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '初始化失败';
  } finally {
    loading.value = false;
  }
}

async function handleLogin() {
  if (!username.value.trim() || !password.value) {
    errorMsg.value = '请输入用户名和密码';
    return;
  }
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await api.login(username.value, password.value);
    if (res.status === 'totp_required' && res.challenge_token) {
      challengeToken.value = res.challenge_token;
      return;
    }
    if (res.user) {
      emit('authenticated', res.user);
    }
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '登录失败';
  } finally {
    loading.value = false;
  }
}

async function handleTOTP() {
  if (!totpCode.value.trim()) {
    errorMsg.value = '请输入 6 位动态验证码';
    return;
  }
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await api.loginTOTP(challengeToken.value, totpCode.value);
    emit('authenticated', res.user);
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '验证码无效';
  } finally {
    loading.value = false;
  }
}
</script>

