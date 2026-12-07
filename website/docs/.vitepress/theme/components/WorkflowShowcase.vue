<script setup>
import { computed, ref } from "vue";
import AppPreview from "./home/AppPreview.vue";
import { useShowcasePlayback } from "../composables/useShowcasePlayback.js";
const props = defineProps({ locale: { type: String, default: "zh" } });
const zh = computed(() => props.locale === "zh");
const root = ref(null),
  active = ref("jump"),
  step = ref(0),
  progress = ref(0);
const modes = computed(() => [
  {
    id: "jump",
    label: zh.value ? "跳板链路" : "Jump hosts",
    desc: zh.value
      ? "穿过跳板，抵达目标。"
      : "Through the bastion. To your destination.",
  },
  {
    id: "sync",
    label: zh.value ? "同步输入" : "Synchronized input",
    desc: zh.value
      ? "选定会话，保持同步。"
      : "Choose your sessions. Stay in sync.",
  },
  {
    id: "transfer",
    label: zh.value ? "文件传输" : "File transfers",
    desc: zh.value ? "从本地，到远端。" : "From local files to remote work.",
  },
]);
const current = computed(() => modes.value.find((m) => m.id === active.value));
const hosts = [
  { name: "Qterm", role: "LOCAL", address: "localhost" },
  { name: "Bastion", role: "JUMP / 01", address: "192.0.2.10" },
  { name: "Gateway", role: "JUMP / 02", address: "192.0.2.20" },
  { name: "Production", role: "TARGET", address: "192.0.2.30" },
];
const targets = ref(["dev-01", "dev-02"]),
  command = ref("uptime"),
  sent = ref(""),
  sentTargets = ref([]);
const {
  reduced,
  playing: running,
  reset,
  resume,
} = useShowcasePlayback(root, (time) => {
  if (active.value === "jump")
    step.value = Math.min(3, Math.floor((time % 5600) / 700));
  else if (active.value === "transfer")
    progress.value = Math.min(100, Math.floor((time % 4800) / 180) * 10);
  else {
    if (time % 6400 >= 1200) send();
    else {
      sent.value = "";
      sentTargets.value = [];
    }
  }
});
function select(id) {
  active.value = id;
  step.value = 0;
  progress.value = 0;
  sent.value = "";
  sentTargets.value = [];
  reset();
  resume();
  if (reduced.value) {
    step.value = 3;
    progress.value = 100;
  }
}
function send() {
  if (targets.value.length && command.value.trim()) {
    sent.value = command.value.trim();
    sentTargets.value = [...targets.value];
  }
}
</script>
<template>
  <section
    ref="root"
    id="workflows"
    class="qt-showcase qt-middle qt-workflows"
    aria-labelledby="qt-workflow-title"
  >
    <div class="qt-showcase-head animate-on-scroll">
      <div>
        <div class="qt-eyebrow">03 / DEEPER WORKFLOWS</div>
        <h2 id="qt-workflow-title">
          {{ zh ? "工作流，从此连贯。" : "Find your flow." }}
        </h2>
      </div>
      <p>
        {{
          zh
            ? "从复杂链路到日常操作，演示进入视野后自动循环，所有操作均为本地模拟。"
            : "From complex networks to everyday tasks. Demos loop automatically while visible. Every operation here is a local simulation."
        }}
      </p>
    </div>
    <div class="qt-flow-panel animate-on-scroll">
      <div
        class="qt-flow-tabs"
        role="group"
        :aria-label="zh ? '工作流演示' : 'Workflow demos'"
      >
        <button
          v-for="m in modes"
          :key="m.id"
          :aria-pressed="active === m.id"
          @click="select(m.id)"
        >
          {{ m.label }}</button
        ><span class="qt-simulation-label">{{
          reduced
            ? zh
              ? "静态预览"
              : "STATIC PREVIEW"
            : zh
              ? "自动循环 · 本地示意"
              : "AUTOPLAY · LOCAL DEMO"
        }}</span>
      </div>
      <div class="qt-flow-heading">
        <h3>{{ current.desc }}</h3>
        <span>{{
          zh
            ? "无真实连接 · 不执行命令"
            : "No live connections or command execution"
        }}</span>
      </div>
      <div
        v-if="active === 'jump'"
        class="qt-flow-body qt-topology"
        :class="{ 'is-running': running }"
      >
        <div class="qt-route">
          <template v-for="(host, i) in hosts" :key="host.name"
            ><span
              v-if="i"
              class="qt-route-line"
              :class="{
                lit: step >= i,
                transmitting: running && step === i - 1,
              }"
              aria-hidden="true"
              ><i></i
            ></span>
            <div class="qt-route-node" :class="{ lit: step >= i }">
              <small>{{ host.role }}</small
              ><strong>{{ host.name }}</strong
              ><code>{{ host.address }}</code
              ><span class="qt-node-state">{{
                step >= i
                  ? zh
                    ? "已连接"
                    : "Connected"
                  : zh
                    ? "等待连接"
                    : "Waiting"
              }}</span>
            </div></template
          >
        </div>
      </div>
      <div v-else-if="active === 'sync'" class="qt-flow-body">
        <fieldset class="qt-sync-targets">
          <legend>{{ zh ? "选择目标会话" : "Choose target sessions" }}</legend>
          <label v-for="h in ['dev-01', 'dev-02', 'staging']" :key="h"
            ><input v-model="targets" type="checkbox" :value="h" />
            {{ h }}</label
          >
        </fieldset>
        <form class="qt-sync-form" @submit.prevent="send">
          <label class="qt-sr-only" for="qt-demo-command">{{
            zh ? "模拟命令" : "Demo command"
          }}</label
          ><input
            id="qt-demo-command"
            v-model="command"
            maxlength="100"
            autocomplete="off"
            spellcheck="false"
          /><button
            class="qt-flow-action"
            :disabled="!targets.length || !command.trim()"
          >
            {{ zh ? "模拟发送" : "Simulate send" }}
          </button>
        </form>
        <div class="qt-sync-results">
          <div
            v-for="h in ['dev-01', 'dev-02', 'staging']"
            :key="h"
            :class="{ delivered: sentTargets.includes(h) }"
          >
            <small>{{ h }}</small
            ><code>$ {{ sentTargets.includes(h) ? sent : "" }}</code
            ><small>{{
              sentTargets.includes(h)
                ? zh
                  ? "模拟已发送"
                  : "Simulated delivery"
                : zh
                  ? "未发送"
                  : "Not sent"
            }}</small>
          </div>
        </div>
        <p role="status" aria-live="off" class="qt-demo-note">
          {{
            sent
              ? zh
                ? `已在 ${sentTargets.length} 个示例会话中显示命令`
                : `Displayed command in ${sentTargets.length} sample sessions`
              : zh
                ? "输入仅显示在此演示中。"
                : "Input is displayed only in this demo."
          }}
        </p>
      </div>
      <div v-else-if="active === 'transfer'" class="qt-flow-body">
        <AppPreview
          class="qt-transfer-app"
          scene="files"
          :locale="locale"
          :progress="progress"
        />
      </div>
    </div>
    <p class="qt-demo-note">
      {{
        zh
          ? "模拟内容使用示例地址，不连接服务器、不执行命令、不上传文件。"
          : "Simulations use example addresses. No servers are contacted, commands executed or files uploaded."
      }}
    </p>
  </section>
</template>
