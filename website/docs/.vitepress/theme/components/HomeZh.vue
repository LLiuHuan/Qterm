<script setup>
import { useData, withBase } from "vitepress";
import { homeContent } from "../home-content.js";

import FooterWordmark from "./home/FooterWordmark.vue";
import SpotlightCard from "./effects/SpotlightCard.vue";
import PersonalizationShowcase from "./home/PersonalizationShowcase.vue";
import ProductCapabilities from "./home/ProductCapabilities.vue";
import ConnectionJourney from "./home/ConnectionJourney.vue";
import WorkflowShowcase from "./WorkflowShowcase.vue";
import WorkspaceShowcase from "./WorkspaceShowcase.vue";
import LumenNav from "./Navigation.vue";
import DitherBackground from "./Dither.js";
import BorderGlow from "./effects/LoopingGlow.vue";
import GlowCtaButton from "./GlowCta.js";
import CornerCtaButton from "./CornerCta.js";
import useHomeEffects from "./HomeEffects.js";

const faqs = homeContent["zh"].faqs;

const { isDark } = useData();
useHomeEffects({
  pageClass: "lumen-home-effects",
  enableTickers: false,
  themeColor: isDark.value ? "#07070a" : "#f7f8fb",
  statusBarStyle: isDark.value ? "black-translucent" : "default",
});
</script>

<template>
  <div class="home" data-v-d648c70b>
    <section class="section-hero" data-v-d648c70b>
      <div class="hero-frame" data-v-d648c70b>
        <LumenNav locale="zh" data-v-d648c70b> </LumenNav>
        <div class="hero-stage" data-v-d648c70b>
          <div class="dither-field" aria-hidden="true" data-v-d648c70b>
            <DitherBackground
              :wave-speed="0.035"
              :wave-frequency="5.6"
              :wave-amplitude="0.16"
              :wave-color="[0.42, 0.48, 0.96]"
              :color-num="4"
              :pixel-size="3"
              :mouse-radius="0.7"
              data-v-d648c70b
            >
            </DitherBackground>
          </div>
          <div
            class="hero-dither-shade"
            aria-hidden="true"
            data-v-d648c70b
          ></div>
          <p class="hero-kicker animate-title" data-v-d648c70b>
            Qterm / 开源远程连接工具
          </p>
          <h1 class="hero-title animate-title" data-v-d648c70b>
            连接远端，专注眼前
          </h1>
          <p class="hero-subtitle animate-subtitle" data-v-d648c70b>
            Qterm 是面向开发者与运维人员的跨平台远程连接工具。将
            SSH、SFTP、RDP、主机与凭据管理集中在同一个工作空间，让日常开发和服务器管理更加顺手。
          </p>
          <BorderGlow
            class-name="hero-cta-glow animate-image"
            :edge-sensitivity="0"
            glow-color="258 83 75"
            background-color="oklch(0.11 0.012 268)"
            :border-radius="0"
            :glow-radius="58"
            :glow-intensity="1.7"
            :cone-spread="28"
            :animated="true"
            :colors="[
              'oklch(0.88 0.2 268)',
              'oklch(0.78 0.21 305)',
              'oklch(0.88 0.18 214)',
            ]"
            :fill-opacity="0.4"
            :hover-border-opacity="0.78"
            :hover-glow-floor="0.58"
            data-v-d648c70b
            ><a
              class="primary-button border-glow-button"
              :href="withBase('/zh/download.html')"
              data-v-d648c70b
            >
              下载 Qterm
            </a>
          </BorderGlow>
        </div>
        <div class="client-strip" aria-label="技术生态" data-v-d648c70b>
          <span data-v-d648c70b>Windows</span><span data-v-d648c70b>macOS</span
          ><span data-v-d648c70b>Linux</span><span data-v-d648c70b>SSH</span
          ><span data-v-d648c70b>SFTP</span><span data-v-d648c70b>RDP</span>
        </div>
      </div>
    </section>
    <div class="qt-product-spine">
      <SpotlightCard
        class="qt-product-section qt-section-spotlight"
        :theme="isDark ? 'dark' : 'light'"
        spotlight-color="#9586ef"
        :intensity="0.18"
        :spotlight-size="520"
        :border-glow="0"
        :proximity="0"
        :ambient="false"
        :flare="false"
        :grain="0"
      >
        <WorkspaceShowcase locale="zh" />
      </SpotlightCard>
      <div class="qt-product-section">
        <ProductCapabilities locale="zh" />
      </div>
      <SpotlightCard
        class="qt-product-section qt-section-spotlight"
        :theme="isDark ? 'dark' : 'light'"
        spotlight-color="#9586ef"
        :intensity="0.18"
        :spotlight-size="520"
        :border-glow="0"
        :proximity="0"
        :ambient="false"
        :flare="false"
        :grain="0"
      >
        <ConnectionJourney locale="zh" />
      </SpotlightCard>
      <SpotlightCard
        class="qt-product-section qt-section-spotlight"
        :theme="isDark ? 'dark' : 'light'"
        spotlight-color="#9586ef"
        :intensity="0.18"
        :spotlight-size="520"
        :border-glow="0"
        :proximity="0"
        :ambient="false"
        :flare="false"
        :grain="0"
      >
        <WorkflowShowcase locale="zh" />
      </SpotlightCard>
      <SpotlightCard
        class="qt-product-section qt-section-spotlight"
        :theme="isDark ? 'dark' : 'light'"
        spotlight-color="#9586ef"
        :intensity="0.18"
        :spotlight-size="520"
        :border-glow="0"
        :proximity="0"
        :ambient="false"
        :flare="false"
        :grain="0"
      >
        <PersonalizationShowcase locale="zh" />
      </SpotlightCard>
    </div>
    <section class="section-faq-lumen" data-v-d648c70b>
      <div class="faq-copy" data-v-d648c70b>
        <div class="section-kicker animate-on-scroll" data-v-d648c70b>
          <span data-v-d648c70b>04</span
          ><i aria-hidden="true" data-v-d648c70b></i
          ><strong data-v-d648c70b>常见问题</strong>
        </div>
        <h2 class="animate-on-scroll" data-v-d648c70b>
          关于 Qterm，你可能想了解
        </h2>
        <p class="animate-on-scroll" data-v-d648c70b>
          从系统支持、连接配置到文件传输，这里整理了开始使用前常见的问题。
        </p>
        <div class="faq-contact animate-on-scroll" data-v-d648c70b>
          <span data-v-d648c70b>更多使用说明请查看文档</span
          ><a :href="withBase('/zh/feedback.html')" data-v-d648c70b>反馈建议</a>
        </div>
      </div>
      <div class="faq-list" data-v-d648c70b>
        <details
          v-for="a in faqs"
          :key="a.question"
          class="animate-on-scroll"
          data-v-d648c70b
        >
          <summary data-v-d648c70b>
            {{ a.question }} <span aria-hidden="true" data-v-d648c70b>+</span>
          </summary>
          <p data-v-d648c70b>{{ a.answer }}</p>
        </details>
      </div>
    </section>
    <section class="section-final-cta" data-v-d648c70b>
      <h2 class="animate-on-scroll" data-v-d648c70b>开启你的远程工作空间</h2>
      <p class="animate-on-scroll" data-v-d648c70b>
        下载 Qterm，添加第一台主机，开始更简洁的远程连接体验。
      </p>
      <GlowCtaButton
        class="animate-on-scroll"
        :href="withBase('/zh/download.html')"
        text="下载 Qterm"
        data-v-d648c70b
      >
      </GlowCtaButton>
    </section>
    <footer class="lumen-footer" data-v-d648c70b>
      <div class="footer-grid" data-v-d648c70b>
        <div class="footer-brand animate-on-scroll" data-v-d648c70b>
          <strong data-v-d648c70b>Qterm<i data-v-d648c70b></i></strong>
          <p data-v-d648c70b>
            面向开发者与运维人员的现代化跨平台远程连接管理工具。
          </p>
          <CornerCtaButton
            :href="withBase('/zh/guide/quick-start.html')"
            label="开始 //"
            text="快速开始"
            data-v-d648c70b
          >
          </CornerCtaButton>
        </div>
        <nav class="animate-on-scroll" aria-label="开源项目" data-v-d648c70b>
          <h3 data-v-d648c70b>项目</h3>
          <a :href="withBase('/zh/guide/introduce.html')" data-v-d648c70b
            >项目介绍</a
          ><a :href="withBase('/zh/download.html')" data-v-d648c70b
            >下载 Qterm</a
          ><a
            href="https://github.com/LLiuHuan/Qterm"
            target="_blank"
            rel="noopener noreferrer"
            data-v-d648c70b
            >GitHub</a
          ><a :href="withBase('/zh/changelog.html')" data-v-d648c70b
            >更新日志</a
          >
        </nav>
        <nav class="animate-on-scroll" aria-label="开发文档" data-v-d648c70b>
          <h3 data-v-d648c70b>文档</h3>
          <a :href="withBase('/zh/guide/ssh.html')" data-v-d648c70b>SSH 连接</a
          ><a :href="withBase('/zh/guide/sftp.html')" data-v-d648c70b
            >SFTP 文件</a
          ><a :href="withBase('/zh/guide/rdp.html')" data-v-d648c70b>RDP 桌面</a
          ><a
            :href="withBase('/zh/feedback.html')"
            target="_blank"
            rel="noopener noreferrer"
            data-v-d648c70b
            >项目链接</a
          >
        </nav>
        <nav class="animate-on-scroll" aria-label="社区" data-v-d648c70b>
          <h3 data-v-d648c70b>社区</h3>
          <a :href="withBase('/zh/feedback.html')" data-v-d648c70b>反馈建议</a
          ><a :href="withBase('/zh/roadmap.html')" data-v-d648c70b>开发路线</a
          ><a
            :href="withBase('/zh/guide/introduce.html')"
            target="_blank"
            rel="noopener noreferrer"
            data-v-d648c70b
            >功能介绍</a
          ><a
            href="https://github.com/LLiuHuan/Qterm/blob/v0.0.16/LICENSE"
            target="_blank"
            rel="noopener noreferrer"
            data-v-d648c70b
            >软件许可</a
          >
        </nav>
      </div>
      <div class="footer-wordmark" aria-hidden="true" data-v-d648c70b>
        <FooterWordmark />
      </div>
      <div class="footer-bottom" data-v-d648c70b>
        <span data-v-d648c70b><i data-v-d648c70b></i>开源项目</span>
        <p data-v-d648c70b>
          文档 · © Qterm ·
          <a :href="withBase('/licenses/Vue-Bits.txt')">动效致谢：Vue Bits</a>
        </p>
      </div>
    </footer>
  </div>
</template>
