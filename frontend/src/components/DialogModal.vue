<template>
  <div class="modal-backdrop" @click.self="$emit('cancel')" @keydown.esc.prevent="$emit('cancel')">
    <div class="modal-card" style="max-width: 420px">
      <div class="modal-header">
        <h3>{{ title }}</h3>
        <button class="icon-btn" type="button" @click="$emit('cancel')">✕</button>
      </div>

      <form class="modal-form" novalidate @submit.prevent="handleConfirm">
        <div class="modal-body">
          <div v-if="localError" class="alert-error">{{ localError }}</div>
          <div v-if="message" style="color: var(--text-primary); line-height: 1.5">{{ message }}</div>

          <div v-if="mode === 'prompt'" class="form-group">
            <label v-if="inputLabel">{{ inputLabel }}</label>
            <input
              ref="inputRef"
              v-model="inputVal"
              class="input-field"
              :placeholder="placeholder"
            />
          </div>
        </div>

        <div class="modal-footer">
          <button class="btn" type="button" @click="$emit('cancel')">{{ cancelText || '取消' }}</button>
          <button
            ref="confirmBtnRef"
            class="btn"
            :class="danger ? 'btn-danger' : 'btn-primary'"
            type="submit"
          >
            {{ confirmText || '确定' }}
          </button>
        </div>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { nextTick, onMounted, ref } from 'vue';

const props = defineProps<{
  mode: 'confirm' | 'prompt';
  title: string;
  message?: string;
  inputLabel?: string;
  initialValue?: string;
  placeholder?: string;
  confirmText?: string;
  cancelText?: string;
  danger?: boolean;
}>();

const emit = defineEmits<{
  (e: 'confirm', value: string): void;
  (e: 'cancel'): void;
}>();

const inputVal = ref(props.initialValue ?? '');
const localError = ref('');
const inputRef = ref<HTMLInputElement | null>(null);
const confirmBtnRef = ref<HTMLButtonElement | null>(null);

function handleConfirm() {
  if (props.mode === 'prompt') {
    const trimmed = inputVal.value.trim();
    if (!trimmed) {
      localError.value = '输入内容不能为空';
      inputRef.value?.focus();
      return;
    }
    emit('confirm', trimmed);
    return;
  }
  emit('confirm', '');
}

onMounted(() => {
  void nextTick(() => {
    if (props.mode === 'prompt') {
      inputRef.value?.focus();
      inputRef.value?.select();
    } else {
      confirmBtnRef.value?.focus();
    }
  });
});
</script>

