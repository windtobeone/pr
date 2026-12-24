<template>
  <div class="modal-backdrop" @click.self="$emit('close')">
    <div class="modal-card">
      <div class="modal-header">
        <h3>⚡ Quick Connect (快速连接)</h3>
        <button class="icon-btn" @click="$emit('close')">✕</button>
      </div>

      <form class="modal-form" novalidate @submit.prevent="connectNow">
        <div class="modal-body">
          <div v-if="errorMsg" class="alert-error">{{ errorMsg }}</div>

        <div class="form-grid">
          <div class="form-group">
            <label>协议</label>
            <select v-model="form.protocol" class="input-field" @change="onProtocolChange">
              <option value="ssh">SSH</option>
              <option value="telnet">Telnet</option>
            </select>
          </div>

          <div class="form-group">
            <label>字符编码</label>
            <select v-model="form.encoding" class="input-field">
              <option value="utf-8">UTF-8</option>
              <option value="gbk">GBK</option>
            </select>
          </div>

          <div class="form-group">
            <label>目标地址 (IP / 域名)</label>
            <input v-model="form.host" class="input-field" placeholder="192.168.10.1" autofocus />
          </div>

          <div class="form-group">
            <label>端口</label>
            <input v-model.number="form.port" type="number" class="input-field" />
          </div>

          <div class="form-group">
            <label>用户名 (留空则连接时手输)</label>
            <input v-model="form.username" class="input-field" placeholder="留空则在终端提示 login as:" />
          </div>

          <div class="form-group">
            <label>认证方式</label>
            <select v-model="form.auth_type" class="input-field" @change="onAuthTypeChange">
              <option value="password">密码 (留空则连接时提示)</option>
              <option v-if="form.protocol === 'ssh'" value="private_key">SSH 私钥</option>
              <option value="interactive">交互式手输 (每次提示账号密码)</option>
            </select>
          </div>

          <div v-if="form.auth_type !== 'private_key'" class="form-group full">
            <label>密码</label>
            <input v-model="form.password" type="password" class="input-field" placeholder="留空则在连接终端时现场输入密码..." />
          </div>

          <template v-if="form.protocol === 'ssh' && form.auth_type === 'private_key'">
            <div class="form-group full">
              <label>SSH 私钥</label>
              <textarea v-model="form.private_key" rows="4" class="input-field"></textarea>
            </div>
            <div class="form-group full">
              <label>私钥口令 (可选)</label>
              <input v-model="form.passphrase" type="password" class="input-field" />
            </div>
          </template>

          <div v-if="form.protocol === 'ssh'" class="form-group full">
            <label class="checkbox-row">
              <input v-model="form.legacy_ssh" type="checkbox" />
              <span>启用老旧网络设备 SSH 算法兼容 (SHA1 / CBC / ssh-rsa)</span>
            </label>
          </div>

          <div v-if="form.protocol === 'telnet' && form.auth_type !== 'interactive'" class="form-group full">
            <label class="checkbox-row">
              <input v-model="form.telnet_auto_login" type="checkbox" />
              <span>自动填充 Username/Password 登录提示</span>
            </label>
          </div>

          <div class="form-group">
            <label>显示别名 (可选)</label>
            <input v-model="form.name" class="input-field" placeholder="留空则显示 Host" />
          </div>

          <div class="form-group">
            <label>临时备注 (可选)</label>
            <input v-model="form.notes" class="input-field" placeholder="如：临时排障 / 核心口" />
          </div>
          </div>
        </div>

        <div class="modal-footer">
          <button class="btn" type="button" @click="$emit('close')">取消</button>
          <button class="btn btn-primary" type="submit" :disabled="connecting">
            {{ connecting ? '申请连接中...' : '立即连接' }}
          </button>
        </div>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue';
import { api, ApiError } from '../api/client';
import type { QuickConnectPayload } from '../types';

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'connected', payload: { ticket: string; spec: QuickConnectPayload }): void;
}>();

const form = reactive<QuickConnectPayload>({
  name: '',
  protocol: 'ssh',
  host: '',
  port: 22,
  username: '',
  auth_type: 'password',
  password: '',
  private_key: '',
  passphrase: '',
  legacy_ssh: false,
  encoding: 'utf-8',
  telnet_auto_login: false,
  notes: '',
});

const connecting = ref(false);
const errorMsg = ref('');

function onProtocolChange() {
  if (form.protocol === 'ssh') {
    if (form.port === 23) form.port = 22;
    form.telnet_auto_login = false;
  } else if (form.protocol === 'telnet') {
    if (form.port === 22) form.port = 23;
    if (form.auth_type === 'private_key') form.auth_type = 'password';
    form.telnet_auto_login = form.auth_type !== 'interactive';
  }
}

function onAuthTypeChange() {
  if (form.protocol === 'telnet') {
    form.telnet_auto_login = form.auth_type !== 'interactive';
  }
}

async function connectNow() {
  if (!form.host.trim()) {
    errorMsg.value = '请填写目标地址 (IP / 域名)';
    return;
  }
  if (!Number.isInteger(form.port) || form.port < 1 || form.port > 65535) {
    errorMsg.value = '端口必须为 1 ~ 65535 之间的整数';
    return;
  }
  connecting.value = true;
  errorMsg.value = '';
  try {
    const payload: QuickConnectPayload = {
      ...form,
      name: form.name.trim() || form.host,
    };
    const res = await api.createTicketQuick(payload);
    emit('connected', { ticket: res.ticket, spec: payload });
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '发起连接失败';
  } finally {
    connecting.value = false;
  }
}
</script>

