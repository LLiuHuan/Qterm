<script setup>
import ProductIcon from "./ProductIcon.vue";
const props = defineProps({
  scene: { type: String, default: "workspace" },
  locale: { type: String, default: "zh" },
  host: { type: String, default: "dev-01" },
  confirmed: Boolean,
  command: { type: String, default: "uptime" },
  output: {
    type: String,
    default: "up 12 days, 1 user\nload average: 0.12, 0.08, 0.03",
  },
  progress: { type: Number, default: 68 },
  layout: { type: String, default: "sidebar" },
  wallpaper: { type: String, default: "" },
  opacity: { type: Number, default: 35 },
  fit: { type: String, default: "cover" },
});
const emit = defineEmits(["host", "confirm", "command"]);
const tr = (zh, en) => (props.locale === "zh" ? zh : en);
</script>
<template>
  <div
    class="qt-app-preview"
    :class="[
      `qt-app-${scene}`,
      `qt-layout-${layout}`,
      { 'has-wallpaper': !!wallpaper },
    ]"
    :style="{
      '--preview-wallpaper': wallpaper ? `url(${wallpaper})` : 'none',
      '--preview-opacity': opacity / 100,
      '--preview-fit':
        fit === 'stretch' ? '100% 100%' : fit === 'tile' ? '180px auto' : fit,
      '--preview-repeat': fit === 'tile' ? 'repeat' : 'no-repeat',
    }"
  >
    <div class="qt-app-toolbar" aria-hidden="true">
      <ProductIcon name="hosts" /><ProductIcon name="terminal" /><span>›_</span
      ><ProductIcon name="files" /><span class="qt-app-toolbar-end"
        ><ProductIcon name="key" /><ProductIcon name="command"
      /></span>
    </div>
    <div class="qt-app-shell">
      <aside class="qt-app-assets">
        <div class="qt-app-assets-title">
          <ProductIcon name="hosts" /><strong>{{
            tr("本地资产", "Local assets")
          }}</strong
          ><span>＋</span>
        </div>
        <div class="qt-app-search">
          ⌕ <span>{{ tr("搜索主机", "Search hosts") }}</span> ↻
        </div>
        <small>⌄ {{ tr("开发环境", "Development") }}</small
        ><button
          v-for="name in ['dev-01', 'staging']"
          :key="name"
          :aria-label="name"
          :aria-pressed="host === name"
          @click="emit('host', name)"
        >
          <ProductIcon name="hosts" /><span
            ><strong>{{ name }}</strong
            ><small
              >{{ name === "dev-01" ? "192.0.2.10" : "192.0.2.20" }}:22</small
            ></span
          >
        </button>
      </aside>
      <div class="qt-app-main">
        <div class="qt-app-session-tabs">
          <span><ProductIcon name="hosts" />{{ host }} <i>×</i></span
          ><small>＋</small>
        </div>
        <div v-if="layout === 'library'" class="qt-app-library">
          <div class="qt-app-breadcrumb">
            {{ tr("本地资产", "Local assets") }} <span>/</span>
          </div>
          <div class="qt-app-library-tools">
            ⌕ {{ tr("搜索资产", "Search assets") }}<span>＋</span>
          </div>
          <small>{{ tr("分组", "Groups") }}</small>
          <div class="qt-app-group">
            <ProductIcon name="files" />{{ tr("开发环境", "Development")
            }}<span>2</span>
          </div>
          <small>{{ tr("主机", "Hosts") }}</small>
          <div class="qt-app-host-grid">
            <div v-for="name in ['dev-01', 'staging']" :key="name">
              <ProductIcon name="hosts" /><span
                ><strong>{{ name }}</strong
                ><small
                  >{{
                    name === "dev-01" ? "192.0.2.10" : "192.0.2.20"
                  }}:22</small
                ></span
              ><i>SSH</i>
            </div>
          </div>
        </div>
        <div
          v-else-if="scene === 'hosts' || scene === 'desktop'"
          class="qt-app-editor"
        >
          <header>
            <ProductIcon
              :name="scene === 'desktop' ? 'desktop' : 'hosts'"
            /><strong>{{
              scene === "desktop"
                ? tr("编辑远程桌面", "Edit remote desktop")
                : tr("编辑主机", "Edit host")
            }}</strong
            ><span>×</span>
          </header>
          <div class="qt-app-fields">
            <label
              >{{ tr("名称", "Name")
              }}<span>{{
                scene === "desktop" ? "desktop-demo" : host
              }}</span></label
            ><label
              >{{ tr("协议", "Protocol")
              }}<span
                >{{ scene === "desktop" ? "RDP" : "SSH" }} <i>⌄</i></span
              ></label
            ><label
              >{{ tr("地址", "Address")
              }}<span>{{
                host === "dev-01" ? "192.0.2.10" : "192.0.2.20"
              }}</span></label
            ><label
              >{{ tr("端口", "Port")
              }}<span>{{ scene === "desktop" ? "3389" : "22" }}</span></label
            ><label class="qt-app-field-wide"
              >{{ tr("用户名", "Username") }}<span>demo</span></label
            ><label v-if="scene !== 'desktop'" class="qt-app-field-wide"
              >{{ tr("认证方式", "Authentication")
              }}<span>SSH Agent <i>⌄</i></span></label
            >
          </div>
          <footer>
            <span>{{ tr("取消", "Cancel") }}</span
            ><span>{{ tr("保存", "Save") }}</span>
          </footer>
        </div>
        <div v-else-if="scene === 'identity'" class="qt-app-identity">
          <header>
            <ProductIcon name="key" />
            <div>
              <strong>{{ tr("验证主机密钥", "Verify host key") }}</strong
              ><small>{{
                tr(
                  "首次连接，请核对主机指纹",
                  "First connection. Verify the fingerprint.",
                )
              }}</small>
            </div>
          </header>
          <div class="qt-app-key-notice">
            {{
              tr(
                "这是你首次连接到此主机",
                "This is your first connection to this host",
              )
            }}
          </div>
          <dl class="qt-auth-target">
            <div>
              <dt>{{ tr("主机", "Host") }}</dt>
              <dd>{{ host === "dev-01" ? "192.0.2.10" : "192.0.2.20" }}:22</dd>
            </div>
            <div>
              <dt>{{ tr("算法", "Algorithm") }}</dt>
              <dd>ssh-ed25519</dd>
            </div>
            <div>
              <dt>SHA256</dt>
              <dd>••••••••••••••••••••••••</dd>
            </div>
          </dl>
          <p>
            {{
              tr(
                "示例指纹 · 不保存信任记录",
                "Example fingerprint · no trust record saved",
              )
            }}
          </p>
          <footer>
            <span>{{ tr("拒绝", "Reject") }}</span
            ><button :aria-pressed="confirmed" @click="emit('confirm')">
              {{
                confirmed
                  ? tr("✓ 示意已确认", "✓ Illustration confirmed")
                  : tr("模拟确认指纹", "Simulate fingerprint confirmation")
              }}
            </button>
          </footer>
        </div>
        <div v-else class="qt-app-workspace">
          <div class="qt-app-terminal-panes">
            <div class="qt-preview-terminal">
              <small>{{ tr("示例终端输出", "Sample terminal output") }}</small
              ><code
                ><b>demo@{{ host }}</b
                >:~$ {{ command }}</code
              >
              <pre>{{ output }}</pre>
              <code
                ><b>demo@{{ host }}</b
                >:~$ <span class="qt-static-caret"></span
              ></code>
            </div>
            <div
              v-if="layout === 'split' || layout === 'stack'"
              class="qt-preview-terminal qt-app-second-pane"
            >
              <div class="qt-app-pane-title">staging <span>SSH · ×</span></div>
              <code><b>demo@staging</b>:~$ git status</code>
              <pre>
On branch main
nothing to commit, working tree clean</pre>
              <span class="qt-static-caret"></span>
            </div>
          </div>
          <div
            v-if="scene === 'files' || scene === 'workspace'"
            class="qt-app-tool-panel"
          >
            <header>SFTP <span>×</span></header>
            <div class="qt-app-path">/srv/app <span>⌕</span></div>
            <div class="qt-app-file-actions">
              ↶ &nbsp; ↻ &nbsp; ⊙ &nbsp; ↥ &nbsp; ▣
            </div>
            <div class="qt-app-file-heading">
              <span>{{ tr("名称", "Name") }} ↑</span
              ><span>{{ tr("大小", "Size") }}</span>
            </div>
            <div
              v-for="[file, size] in [
                ['config.yaml', '2.4 KB'],
                ['app.log', '16 KB'],
                ['public/', '—'],
              ]"
              :key="file"
              class="qt-app-file-row"
            >
              <span>▤ {{ file }}</span
              ><span>{{ size }}</span>
            </div>
            <div class="qt-app-queue">
              <span
                >archive.tar.gz <b>{{ progress }}%</b></span
              ><i :style="{ '--transfer': progress + '%' }"></i>
            </div>
          </div>
          <div
            v-else-if="scene === 'commands'"
            class="qt-app-tool-panel qt-app-snippets"
          >
            <header>
              {{ tr("快捷命令", "Quick commands") }}<span>＋</span>
            </header>
            <div class="qt-app-path">⌕ {{ tr("搜索", "Search") }}</div>
            <button
              v-for="[text, label] in [
                ['df -h', tr('磁盘空间', 'Disk usage')],
                ['uptime', tr('运行时间', 'System uptime')],
                [
                  'systemctl status demo.service',
                  tr('服务状态', 'Service status'),
                ],
              ]"
              :key="text"
              :aria-pressed="command === text"
              @click="emit('command', text)"
            >
              <strong>{{ label }}</strong
              ><code>{{ text }}</code
              ><small>↗</small>
            </button>
          </div>
          <aside class="qt-app-tool-rail" aria-hidden="true">
            <span>ϟ</span><span>{}</span
            ><ProductIcon name="files" /><ProductIcon
              name="command"
            /><ProductIcon name="key" /><span>◷</span>
          </aside>
        </div>
      </div>
    </div>
    <div class="qt-app-status">
      <span>{{
        tr("界面结构示意 · 示例数据", "UI structure illustration · sample data")
      }}</span
      ><span>QTERM</span>
    </div>
  </div>
</template>
