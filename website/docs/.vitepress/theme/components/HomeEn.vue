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

const faqs = homeContent["en"].faqs;

const { isDark } = useData();
useHomeEffects({
  pageClass: "lumen-home-effects",
  enableTickers: false,
  themeColor: isDark.value ? "#07070a" : "#f7f8fb",
  statusBarStyle: isDark.value ? "black-translucent" : "default",
});
</script>

<template>
  <div class="home" data-v-d28dd830>
    <section class="section-hero" data-v-d28dd830>
      <div class="hero-frame" data-v-d28dd830>
        <LumenNav locale="en" data-v-d28dd830> </LumenNav>
        <div class="hero-stage" data-v-d28dd830>
          <div class="dither-field" aria-hidden="true" data-v-d28dd830>
            <DitherBackground
              :wave-speed="0.035"
              :wave-frequency="5.6"
              :wave-amplitude="0.16"
              :wave-color="[0.42, 0.48, 0.96]"
              :color-num="4"
              :pixel-size="3"
              :mouse-radius="0.7"
              data-v-d28dd830
            >
            </DitherBackground>
          </div>
          <div
            class="hero-dither-shade"
            aria-hidden="true"
            data-v-d28dd830
          ></div>
          <p class="hero-kicker animate-title" data-v-d28dd830>
            Qterm / Open-source remote access
          </p>
          <h1 class="hero-title animate-title" data-v-d28dd830>
            Remote access, without the friction<br
              class="mobile-break"
              data-v-d28dd830
            />
            One workspace for every connection
          </h1>
          <p class="hero-subtitle animate-subtitle" data-v-d28dd830>
            Qterm brings SSH, SFTP, RDP, hosts and credentials into one
            cross-platform workspace for developers and operations teams.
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
            data-v-d28dd830
            ><a
              class="primary-button border-glow-button"
              :href="withBase('/en/download.html')"
              data-v-d28dd830
            >
              Download Qterm
            </a>
          </BorderGlow>
        </div>
        <div
          class="client-strip"
          aria-label="Technology ecosystem"
          data-v-d28dd830
        >
          <span data-v-d28dd830>Windows</span><span data-v-d28dd830>macOS</span
          ><span data-v-d28dd830>Linux</span><span data-v-d28dd830>SSH</span
          ><span data-v-d28dd830>SFTP</span><span data-v-d28dd830>RDP</span>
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
        <WorkspaceShowcase locale="en" />
      </SpotlightCard>
      <div class="qt-product-section">
        <ProductCapabilities locale="en" />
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
        <ConnectionJourney locale="en" />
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
        <WorkflowShowcase locale="en" />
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
        <PersonalizationShowcase locale="en" />
      </SpotlightCard>
    </div>
    <section class="section-faq-lumen" data-v-d28dd830>
      <div class="faq-copy" data-v-d28dd830>
        <div class="section-kicker animate-on-scroll" data-v-d28dd830>
          <span data-v-d28dd830>05</span
          ><i aria-hidden="true" data-v-d28dd830></i
          ><strong data-v-d28dd830>FAQ</strong>
        </div>
        <h2 class="animate-on-scroll" data-v-d28dd830>Getting to know Qterm</h2>
        <p class="animate-on-scroll" data-v-d28dd830>
          Common questions about platforms, connections and file transfers.
        </p>
        <div class="faq-contact animate-on-scroll" data-v-d28dd830>
          <span data-v-d28dd830>Find more details in the documentation.</span
          ><a :href="withBase('/en/feedback.html')" data-v-d28dd830
            >Documentation</a
          >
        </div>
      </div>
      <div class="faq-list" data-v-d28dd830>
        <details
          v-for="a in faqs"
          :key="a.question"
          class="animate-on-scroll"
          data-v-d28dd830
        >
          <summary data-v-d28dd830>
            {{ a.question }} <span aria-hidden="true" data-v-d28dd830>+</span>
          </summary>
          <p data-v-d28dd830>{{ a.answer }}</p>
        </details>
      </div>
    </section>
    <section class="section-final-cta" data-v-d28dd830>
      <h2 class="animate-on-scroll" data-v-d28dd830>
        Your remote workspace starts here
      </h2>
      <p class="animate-on-scroll" data-v-d28dd830>
        Get Qterm, add your first host and start a simpler remote workflow.
      </p>
      <GlowCtaButton
        class="animate-on-scroll"
        :href="withBase('/en/download.html')"
        text="Download Qterm"
        data-v-d28dd830
      >
      </GlowCtaButton>
    </section>
    <footer class="lumen-footer" data-v-d28dd830>
      <div class="footer-grid" data-v-d28dd830>
        <div class="footer-brand animate-on-scroll" data-v-d28dd830>
          <strong data-v-d28dd830>Qterm<i data-v-d28dd830></i></strong>
          <p data-v-d28dd830>
            A modern cross-platform remote access manager for developers and
            operations teams.
          </p>
          <CornerCtaButton
            :href="withBase('/en/guide/quick-start.html')"
            label="START //"
            text="Quick Start"
            data-v-d28dd830
          >
          </CornerCtaButton>
        </div>
        <nav
          class="animate-on-scroll"
          aria-label="Open-source project"
          data-v-d28dd830
        >
          <h3 data-v-d28dd830>Project</h3>
          <a :href="withBase('/en/guide/introduce.html')" data-v-d28dd830
            >Project Intro</a
          ><a :href="withBase('/en/download.html')" data-v-d28dd830
            >Download Qterm</a
          ><a
            href="https://github.com/LLiuHuan/Qterm"
            target="_blank"
            rel="noopener noreferrer"
            data-v-d28dd830
            >GitHub</a
          ><a :href="withBase('/en/changelog.html')" data-v-d28dd830
            >Changelog</a
          >
        </nav>
        <nav
          class="animate-on-scroll"
          aria-label="Developer docs"
          data-v-d28dd830
        >
          <h3 data-v-d28dd830>Docs</h3>
          <a :href="withBase('/en/guide/ssh.html')" data-v-d28dd830
            >SSH connections</a
          ><a :href="withBase('/en/guide/sftp.html')" data-v-d28dd830
            >SFTP files</a
          ><a :href="withBase('/en/guide/rdp.html')" data-v-d28dd830
            >RDP desktop</a
          ><a
            :href="withBase('/en/feedback.html')"
            target="_blank"
            rel="noopener noreferrer"
            data-v-d28dd830
            >Project links</a
          >
        </nav>
        <nav class="animate-on-scroll" aria-label="Community" data-v-d28dd830>
          <h3 data-v-d28dd830>Documentation</h3>
          <a :href="withBase('/en/feedback.html')" data-v-d28dd830>Feedback</a
          ><a :href="withBase('/en/roadmap.html')" data-v-d28dd830>Roadmap</a
          ><a
            :href="withBase('/en/guide/introduce.html')"
            target="_blank"
            rel="noopener noreferrer"
            data-v-d28dd830
            >Features</a
          ><a
            href="https://github.com/LLiuHuan/Qterm/blob/v0.0.16/LICENSE"
            target="_blank"
            rel="noopener noreferrer"
            data-v-d28dd830
            >App license</a
          >
        </nav>
      </div>
      <div class="footer-wordmark" aria-hidden="true" data-v-d28dd830>
        <FooterWordmark />
      </div>
      <div class="footer-bottom" data-v-d28dd830>
        <span data-v-d28dd830><i data-v-d28dd830></i>Open Source Project</span>
        <p data-v-d28dd830>
          Docs · © Qterm ·
          <a :href="withBase('/licenses/Vue-Bits.txt')"
            >Motion credits: Vue Bits</a
          >
        </p>
      </div>
    </footer>
  </div>
</template>
