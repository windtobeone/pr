<template>
  <div class="modal-backdrop" @click.self="$emit('close')" @keydown.esc.prevent="$emit('close')">
    <div class="modal-card">
      <div class="modal-header">
        <h3>⚙️ 终端控制与交互设置</h3>
        <button class="icon-btn" type="button" @click="$emit('close')">✕</button>
      </div>

      <div class="modal-body">
        <div
          style="border: 1px solid var(--border-subtle); border-radius: 8px; padding: 14px; display: flex; flex-direction: column; gap: 12px"
        >
          <div style="display: flex; flex-direction: column; gap: 8px">
            <div>
              <strong>界面与终端主题</strong>
              <div style="font-size: 11.5px; color: var(--text-muted)">亦可随时点击顶部工具栏「深邃暗夜 / 明暖护眼」按钮一键切换</div>
            </div>
            <div class="theme-choice-grid">
              <button
                type="button"
                class="theme-choice-card"
                :class="{ active: terminalPrefs.theme === 'dark' }"
                @click="setAppTheme('dark')"
              >
                <span class="theme-swatch dark"></span>
                <span>
                  <strong style="display: block; font-size: 12.5px">🌙 深邃暗夜</strong>
                  <span style="font-size: 11px; color: var(--text-muted)">低亮度暗色，适合机房或夜间值守</span>
                </span>
              </button>
              <button
                type="button"
                class="theme-choice-card"
                :class="{ active: terminalPrefs.theme === 'warm' }"
                @click="setAppTheme('warm')"
              >
                <span class="theme-swatch warm"></span>
                <span>
                  <strong style="display: block; font-size: 12.5px">☀️ 明暖护眼</strong>
                  <span style="font-size: 11px; color: var(--text-muted)">柔和纸张米白 + 暖棕，降低眩光刺眼</span>
                </span>
              </button>
            </div>
          </div>

          <div style="height: 1px; background: var(--border-subtle)"></div>

          <div style="display: flex; align-items: center; justify-content: space-between; gap: 10px">
            <div>
              <strong>终端显示字号</strong>
              <div style="font-size: 11.5px; color: var(--text-muted)">亦可在终端区域内使用 Ctrl + 滚轮 或 Ctrl+=/- 实时调节</div>
            </div>
            <div style="display: flex; align-items: center; gap: 6px; flex-shrink: 0">
              <button class="btn btn-sm" type="button" @click="adjustFontSize(-1)">A-</button>
              <span style="min-width: 44px; text-align: center; font-weight: 600">{{ terminalPrefs.fontSize }}px</span>
              <button class="btn btn-sm" type="button" @click="adjustFontSize(1)">A+</button>
              <button class="btn btn-sm" type="button" @click="resetFontSize">重置 ({{ DEFAULT_FONT_SIZE }})</button>
            </div>
          </div>

          <div style="height: 1px; background: var(--border-subtle)"></div>

          <label class="checkbox-row">
            <input v-model="terminalPrefs.copyOnSelect" type="checkbox" />
            <span>选中即自动复制（左键拖选文本后自动写入剪贴板）</span>
          </label>

          <label class="checkbox-row">
            <input v-model="terminalPrefs.ctrlVPaste" type="checkbox" />
            <span>允许 Ctrl+V 直接粘贴（关闭则仅用 Ctrl+Shift+V / Shift+Insert，适合重度 vim 用户）</span>
          </label>

          <label class="checkbox-row">
            <input v-model="terminalPrefs.quickBarOpen" type="checkbox" />
            <span>在终端上方展开常用命令快捷栏</span>
          </label>

          <div class="form-group">
            <label>终端内鼠标右键行为</label>
            <select v-model="terminalPrefs.rightClickMode" class="input-field">
              <option value="paste">直接粘贴剪贴板（MobaXterm 经典习惯）</option>
              <option value="menu">弹出功能菜单（复制 / 粘贴 / 搜索 / 清屏 / 导出日志 / 重连）</option>
            </select>
          </div>
        </div>

        <div class="alert-info" style="display: flex; align-items: center; justify-content: space-between; gap: 10px">
          <span>上述偏好实时保存于当前浏览器本地存储；账号密码与 2FA 请点击右上角用户胶囊管理。</span>
          <button class="btn btn-sm" type="button" style="flex-shrink: 0" @click="$emit('open-help')">
            ❓ 查看快捷键
          </button>
        </div>
      </div>

      <div class="modal-footer">
        <button class="btn btn-primary" type="button" @click="$emit('close')">完成</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { adjustFontSize, DEFAULT_FONT_SIZE, resetFontSize, setAppTheme, terminalPrefs } from '../utils/terminalPrefs';

defineEmits<{
  (e: 'close'): void;
  (e: 'open-help'): void;
}>();
</script>
