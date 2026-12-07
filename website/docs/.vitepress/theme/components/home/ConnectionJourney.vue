<script setup>
import { computed, ref } from "vue";
import { withBase } from "vitepress";
import StepRail from "../effects/StepRail.vue";
import AppPreview from "./AppPreview.vue";
import { productContent } from "../../product-content.js";
const props = defineProps({ locale: { type: String, default: "zh" } });
const copy = computed(() => productContent[props.locale] || productContent.zh);
const active = ref(0),
  selectedHost = ref("dev-01"),
  confirmed = ref(false),
  selectedCommand = ref(0);
const current = computed(() => copy.value.steps[active.value]);
const commands = [
  {
    label: "Disk usage",
    text: "df -h",
    result:
      "Filesystem    Size   Used   Avail\n/dev/demo      80G    24G     56G",
  },
  {
    label: "System uptime",
    text: "uptime",
    result: "up 12 days, 1 user\nload average: 0.12, 0.08, 0.03",
  },
  {
    label: "Service status",
    text: "systemctl status demo.service",
    result: "demo.service\nActive: active (running) — sample output",
  },
];
const command = computed(() => commands[selectedCommand.value]);
function change(index) {
  active.value = index;
}
function chooseHost(name) {
  selectedHost.value = name;
  confirmed.value = false;
}
function chooseCommand(text) {
  selectedCommand.value = commands.findIndex((c) => c.text === text);
}
</script>
<template>
  <section
    id="connection-journey"
    class="qt-middle qt-journey"
    aria-labelledby="qt-journey-title"
  >
    <header class="qt-middle-heading animate-on-scroll">
      <div>
        <span class="qt-middle-kicker">02 / FROM HOST TO WORK</span>
        <h2 id="qt-journey-title">{{ copy.journeyTitle }}</h2>
      </div>
      <p>{{ copy.journeyIntro }}</p>
    </header>
    <div class="qt-journey-frame animate-on-scroll">
      <StepRail
        id="qt-journey"
        :model-value="active"
        :steps="copy.steps"
        :label="copy.journeyTitle"
        @update:model-value="change"
      />
      <div
        id="qt-journey-panel"
        class="qt-journey-panel"
        role="tabpanel"
        :aria-labelledby="`qt-journey-tab-${active}`"
        tabindex="0"
      >
        <div class="qt-journey-copy">
          <span class="qt-middle-kicker">{{ current.eyebrow }}</span>
          <h3>{{ current.title }}</h3>
          <p>{{ current.description }}</p>
          <p class="qt-journey-detail">{{ current.detail }}</p>
          <a :href="withBase(`/${locale}/guide/${current.guide}.html`)">{{
            copy.guide
          }}</a>
        </div>
        <AppPreview
          class="qt-journey-visual"
          :scene="['hosts', 'identity', 'workspace', 'commands'][active]"
          :locale="locale"
          :host="selectedHost"
          :confirmed="confirmed"
          :command="active === 3 ? command.text : 'uptime'"
          :output="
            active === 3
              ? command.result
              : 'up 12 days, 1 user\nload average: 0.12, 0.08, 0.03'
          "
          @host="chooseHost"
          @confirm="confirmed = !confirmed"
          @command="chooseCommand"
        />
      </div>
    </div>
  </section>
</template>
