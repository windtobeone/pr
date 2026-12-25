<template>
  <div class="modal-backdrop" @click.self="$emit('close')">
    <div class="modal-card wide">
      <div class="modal-header">
        <h3>❓ 快捷键与运维使用帮助</h3>
        <button class="icon-btn" @click="$emit('close')">✕</button>
      </div>

      <div class="modal-body">
        <div>
          <strong style="display: block; margin-bottom: 6px">1. 终端复制与粘贴（对齐 MobaXterm 手感）</strong>
          <table class="audit-table">
            <thead>
              <tr>
                <th style="width: 240px">操作 / 快捷键</th>
                <th>说明</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>鼠标左键拖选文本</td>
                <td>默认开启「选中即自动复制」，可在 <strong>Settings</strong> 中开关</td>
              </tr>
              <tr>
                <td><code>Ctrl+C</code> (macOS: <code>Cmd+C</code>)</td>
                <td><strong>智能切换</strong>：终端内有选中文本时执行复制并清选区；无选区时向设备发送中断信号 (<code>\x03</code>)</td>
              </tr>
              <tr>
                <td><code>Ctrl+Shift+C</code> / <code>Ctrl+Insert</code></td>
                <td>强制复制当前选中文本</td>
              </tr>
              <tr>
                <td><code>Ctrl+V</code> / <code>Ctrl+Shift+V</code> / <code>Shift+Insert</code></td>
                <td>粘贴剪贴板内容到当前终端（如重度使用 <code>vim</code> 需要原始 <code>Ctrl+V</code>，可在 Settings 关闭直接粘贴）</td>
              </tr>
              <tr>
                <td>鼠标右键单击</td>
                <td>默认直接粘贴剪贴板，亦可在 <strong>Settings</strong> 切换为「功能菜单」（支持复制/粘贴/搜索/导出日志/重连；右键标签页可重连/复制/批量关闭）</td>
              </tr>
            </tbody>
          </table>
        </div>

        <div>
          <strong style="display: block; margin-bottom: 6px">2. 终端视图、缩放与输出搜索</strong>
          <table class="audit-table">
            <thead>
              <tr>
                <th style="width: 240px">操作 / 快捷键</th>
                <th>说明</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>Ctrl + 鼠标滚轮</code> (终端区域内)</td>
                <td>拦截浏览器页面缩放，仅平滑调节终端字号（10px ~ 28px）并自动同步远程窗口行列数</td>
              </tr>
              <tr>
                <td><code>Ctrl+=</code> / <code>Ctrl+-</code> / <code>Ctrl+0</code></td>
                <td>全局拦截浏览器缩放，改为放大 / 缩小 / 重置终端字号（默认 <code>13.5px</code>）</td>
              </tr>
              <tr>
                <td><code>Alt+F</code> (兼容 <code>Ctrl+Shift+F</code>)</td>
                <td>打开当前焦点分屏的终端输出搜索条（避开中文输入法简繁切换冲突；<code>Enter</code> 下一个，<code>Shift+Enter</code> 上一个，<code>Esc</code> 关闭）</td>
              </tr>
              <tr>
                <td><code>Ctrl+Shift+K</code></td>
                <td>仅清空前端本地终端回滚缓冲（区别于发给设备的 <code>Ctrl+L</code>）</td>
              </tr>
            </tbody>
          </table>
        </div>

        <div>
          <strong style="display: block; margin-bottom: 6px">3. 工作台与多标签操作</strong>
          <table class="audit-table">
            <thead>
              <tr>
                <th style="width: 240px">快捷键</th>
                <th>说明</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td><code>Alt+1</code> ~ <code>Alt+9</code></td>
                <td>快速切换当前焦点分屏中的第 1 ~ 9 个标签页</td>
              </tr>
              <tr>
                <td><code>Alt+R</code></td>
                <td>重新连接当前焦点分屏中的激活终端标签页（无论当前是否已断开）</td>
              </tr>
              <tr>
                <td><code>Enter</code> / <code>R</code> / <code>Ctrl+R</code>（断开态）</td>
                <td>当前终端已断开或报错时一键原位重连；在线状态下按 <code>Ctrl+R</code> 防误刷新页面且保留 Linux 历史命令搜索（刷新网页请按 <code>F5</code>）</td>
              </tr>
              <tr>
                <td><code>Alt+W</code></td>
                <td>关闭当前焦点分屏中正在查看的标签页</td>
              </tr>
              <tr>
                <td><code>Alt+Q</code></td>
                <td>打开 <strong>QuickConn</strong> 快速连接弹窗</td>
              </tr>
              <tr>
                <td><code>Alt+M</code></td>
                <td>开启 / 关闭 <strong>MultiExec</strong> 批量广播执行模式</td>
              </tr>
              <tr>
                <td><code>Alt+H</code> / <code>F1</code></td>
                <td>打开本帮助窗口</td>
              </tr>
            </tbody>
          </table>
        </div>

        <div class="alert-info">
          <strong>网络设备与内网 HTTPS 提示：</strong><br />
          • 若老旧思科/华为/H3C 交换机 SSH 握手失败，请在会话设置中勾选「启用老旧网络设备 SSH 兼容算法」。<br />
          • 若中文设备 Telnet 提示乱码，请将字符编码切换为 <code>GBK</code>。<br />
          • 启用双监听 HTTPS 端口（如 <code>https://&lt;内网IP&gt;:9443</code>）后，公司内网直连也可使用全加密通道与浏览器右键粘贴。
        </div>
      </div>

      <div class="modal-footer">
        <button class="btn btn-primary" @click="$emit('close')">知道了</button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
defineEmits<{
  (e: 'close'): void;
}>();
</script>

