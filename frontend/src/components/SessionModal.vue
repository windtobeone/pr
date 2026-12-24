<template>
  <div class="modal-backdrop" @click.self="$emit('close')">
    <div class="modal-card">
      <div class="modal-header">
        <h3>{{ editingSession ? '编辑设备会话' : cloningSession ? '克隆设备会话' : '新建设备会话' }}</h3>
        <button class="icon-btn" @click="$emit('close')">✕</button>
      </div>

      <form class="modal-form" novalidate @submit.prevent="submit">
        <div class="modal-body">
          <div v-if="errorMsg" class="alert-error">{{ errorMsg }}</div>

        <div class="form-grid">
          <div class="form-group">
            <label>显示名称</label>
            <input v-model="form.name" class="input-field" placeholder="Core-SW-01" />
          </div>

          <div class="form-group">
            <label>所属分组</label>
            <select v-model="form.group_id" class="input-field">
              <option :value="null">（未分组）</option>
              <option v-for="g in groupOptions" :key="g.id" :value="g.id">{{ g.path }}</option>
            </select>
          </div>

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
              <option value="gbk">GBK (中文老设备)</option>
            </select>
          </div>

          <div class="form-group">
            <label>主机地址 (IP / 域名)</label>
            <input v-model="form.host" class="input-field" placeholder="192.168.10.1" />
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
            <label>
              密码
              <span v-if="editingSession?.has_password" style="color: var(--pane-focused-label)">
                (已保存密码，留空则保持不变)
              </span>
            </label>
            <input v-model="form.password" type="password" class="input-field" placeholder="留空则在连接终端时现场输入密码..." />
            <label v-if="editingSession?.has_password" class="checkbox-row" style="margin-top: 4px">
              <input v-model="form.clear_password" type="checkbox" />
              <span>清除已保存的密码</span>
            </label>
          </div>

          <template v-if="form.protocol === 'ssh' && form.auth_type === 'private_key'">
            <div class="form-group full">
              <label>
                SSH 私钥 (PEM)
                <span v-if="editingSession?.has_private_key" style="color: var(--pane-focused-label)">(已保存私钥，留空不变)</span>
              </label>
              <textarea
                v-model="form.private_key"
                rows="4"
                class="input-field"
                placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
              ></textarea>
              <label v-if="editingSession?.has_private_key" class="checkbox-row" style="margin-top: 4px">
                <input v-model="form.clear_private_key" type="checkbox" />
                <span>清除已保存的 SSH 私钥</span>
              </label>
            </div>
            <div class="form-group full">
              <label>
                私钥口令 (可选)
                <span v-if="editingSession?.has_passphrase" style="color: var(--pane-focused-label)">(已保存口令，留空不变)</span>
              </label>
              <input v-model="form.passphrase" type="password" class="input-field" placeholder="Passphrase" />
              <label v-if="editingSession?.has_passphrase" class="checkbox-row" style="margin-top: 4px">
                <input v-model="form.clear_passphrase" type="checkbox" />
                <span>清除已保存的私钥口令</span>
              </label>
            </div>
          </template>

          <div class="form-group full protocol-options-slot" :class="{ 'is-editing': Boolean(editingSession) }">
            <template v-if="form.protocol === 'ssh'">
              <label class="checkbox-row">
                <input v-model="form.legacy_ssh" type="checkbox" />
                <span>启用老旧网络设备 SSH 兼容算法 (SHA1 / CBC / ssh-rsa，适配老思科/华为/H3C)</span>
              </label>
              <div
                v-if="editingSession && form.host.trim()"
                style="display: flex; align-items: center; gap: 8px; margin-top: 4px; flex-wrap: wrap"
              >
                <button class="btn btn-sm" type="button" :disabled="resettingHostKey" @click="resetKnownHost">
                  {{ resettingHostKey ? '清理中...' : '🔑 重置已信任 SSH 主机指纹' }}
                </button>
                <span v-if="hostKeyMsg" style="font-size: 11.5px; color: var(--text-secondary)">{{ hostKeyMsg }}</span>
              </div>
            </template>

            <label v-else-if="form.auth_type !== 'interactive'" class="checkbox-row">
              <input v-model="form.telnet_auto_login" type="checkbox" />
              <span>检测到 Username:/Password: 提示时自动填充凭据</span>
            </label>
          </div>

          <div class="form-group full">
            <label>备注</label>
            <input v-model="form.notes" class="input-field" placeholder="机房位置、设备型号等..." />
          </div>
          </div>
        </div>

        <div class="modal-footer">
          <button class="btn" type="button" @click="$emit('close')">取消</button>
          <button class="btn btn-primary" type="submit" :disabled="saving">
            {{ saving ? '保存中...' : '保存会话' }}
          </button>
        </div>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue';
import { api, ApiError } from '../api/client';
import type { DeviceSession, SessionFormPayload, SessionGroup } from '../types';
import { buildGroupPathMap } from '../utils/csv';

const props = defineProps<{
  groups: SessionGroup[];
  editingSession: DeviceSession | null;
  cloningSession?: DeviceSession | null;
  defaultGroupId?: number | null;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'saved', session: DeviceSession): void;
}>();

const source = props.editingSession ?? props.cloningSession ?? null;

const groupOptions = computed(() => {
  const pathMap = buildGroupPathMap(props.groups);
  return props.groups
    .map((g) => ({ id: g.id, path: pathMap.get(g.id) || g.name }))
    .sort((a, b) => a.path.localeCompare(b.path));
});

const form = reactive<SessionFormPayload>({
  group_id: source ? source.group_id : (props.defaultGroupId ?? null),
  name: props.editingSession ? props.editingSession.name : props.cloningSession ? `${props.cloningSession.name} (Copy)` : '',
  protocol: source?.protocol ?? 'ssh',
  host: source?.host ?? '',
  port: source?.port ?? 22,
  username: source?.username ?? '',
  auth_type: source?.auth_type ?? 'password',
  password: '',
  private_key: '',
  passphrase: '',
  clear_password: false,
  clear_private_key: false,
  clear_passphrase: false,
  legacy_ssh: source?.legacy_ssh ?? false,
  encoding: source?.encoding ?? 'utf-8',
  telnet_auto_login: source?.telnet_auto_login ?? false,
  notes: source?.notes ?? '',
});

const saving = ref(false);
const errorMsg = ref('');
const resettingHostKey = ref(false);
const hostKeyMsg = ref('');

async function resetKnownHost() {
  const host = form.host.trim();
  const port = form.port || 22;
  if (!host) return;
  const hostPort = host.includes(':') && !host.startsWith('[') ? `[${host}]:${port}` : `${host}:${port}`;
  resettingHostKey.value = true;
  hostKeyMsg.value = '';
  try {
    await api.deleteKnownHost(hostPort);
    hostKeyMsg.value = `已清除 ${hostPort} 指纹，下次连接将重新信任`;
  } catch (err) {
    hostKeyMsg.value = err instanceof ApiError && err.status === 404 ? `当前未保存 ${hostPort} 的指纹记录` : '重置失败';
  } finally {
    resettingHostKey.value = false;
  }
}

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

async function submit() {
  if (!form.name.trim()) {
    errorMsg.value = '请填写显示名称';
    return;
  }
  if (!form.host.trim()) {
    errorMsg.value = '请填写主机地址 (IP / 域名)';
    return;
  }
  if (!Number.isInteger(form.port) || form.port < 1 || form.port > 65535) {
    errorMsg.value = '端口必须为 1 ~ 65535 之间的整数';
    return;
  }
  saving.value = true;
  errorMsg.value = '';
  try {
    const saved = props.editingSession
      ? await api.updateSession(props.editingSession.id, form)
      : await api.createSession(form);
    emit('saved', saved);
  } catch (err) {
    errorMsg.value = err instanceof ApiError ? err.message : '保存失败';
  } finally {
    saving.value = false;
  }
}
</script>

