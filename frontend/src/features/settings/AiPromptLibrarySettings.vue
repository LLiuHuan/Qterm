<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { Copy, FileText, FolderOpen, Lightbulb, RefreshCw } from '@lucide/vue'
import { IconButton, QtermButton, QtermSettingsSectionHeader } from '../../components/common'
import { useI18n } from '../../locales'
import { loadAIPromptLibrary, type AIPromptLibrary } from '../../services/aiPromptLibrary'
import { writeClipboardText } from '../../services/clipboard'
import { toast } from '../../services/toast'

const { t } = useI18n()
const library = ref<AIPromptLibrary>({ rulesDir: '', skillsDir: '', rules: [], skills: [], rulesPrompt: '' })
const loading = ref(false)
const copiedKey = ref('')

async function refresh(): Promise<void> {
  if (loading.value) return
  loading.value = true
  try {
    library.value = await loadAIPromptLibrary()
  } finally {
    loading.value = false
  }
}

async function copyPath(kind: 'rules' | 'skills'): Promise<void> {
  const path = kind === 'rules' ? library.value.rulesDir : library.value.skillsDir
  if (!path) return
  try {
    await writeClipboardText(path)
    copiedKey.value = kind
    toast.success(t('settings.ai.promptLibrary.copied'))
    window.setTimeout(() => {
      if (copiedKey.value === kind) copiedKey.value = ''
    }, 1500)
  } catch {
    toast.error(t('settings.ai.promptLibrary.copyFailed'))
  }
}

onMounted(() => {
  void refresh()
})
</script>

<template>
  <div class="flex flex-col gap-4" data-ai-prompt-library>
    <QtermSettingsSectionHeader
      class="settings-subsection-header flex-cb mt-2 gap-3"
      :label="t('settings.ai.promptLibrary.title')"
      :description="t('settings.ai.promptLibrary.description')"
    >
      <template #actions>
        <IconButton
          :label="t('settings.ai.promptLibrary.refresh')"
          size="icon-sm"
          :disabled="loading"
          data-ai-prompt-refresh
          @click="refresh"
        >
          <RefreshCw :size="14" />
        </IconButton>
      </template>
    </QtermSettingsSectionHeader>

    <div
      class="settings-card flex flex-col gap-3 rounded-xl border border-solid border-qt-border px-3 py-3 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
      data-ai-prompt-library-card
    >
      <p class="m-0 text-xs text-qt-muted" data-ai-prompt-hint>{{ t('settings.ai.promptLibrary.hint') }}</p>
      <p v-if="loading" class="m-0 text-xs text-qt-muted">{{ t('settings.ai.promptLibrary.loading') }}</p>

      <section class="flex flex-col gap-1.5" data-ai-prompt-rules>
        <div class="flex min-w-0 items-center gap-2">
          <FolderOpen class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
          <span class="text-xs font-medium text-qt-text">{{ t('settings.ai.promptLibrary.rules') }}</span>
          <span class="text-[11px] text-qt-muted" data-ai-prompt-rules-count>
            {{ t('settings.ai.promptLibrary.rulesCount', { count: library.rules.length }) }}
          </span>
          <QtermButton
            v-if="library.rulesDir"
            type="button"
            variant="ghost"
            size="xs"
            class="ms-auto h-6! min-h-6! gap-1 px-1.5 text-[11px] text-qt-muted"
            data-ai-prompt-copy="rules"
            :aria-label="`${t('settings.ai.promptLibrary.copyPath')}: ${library.rulesDir}`"
            @click="copyPath('rules')"
          >
            <Copy class="size-3 shrink-0" aria-hidden="true" />
            {{
              copiedKey === 'rules' ? t('settings.ai.promptLibrary.copied') : t('settings.ai.promptLibrary.copyPath')
            }}
          </QtermButton>
        </div>
        <p class="m-0 text-[11px] leading-4 text-qt-muted">{{ t('settings.ai.promptLibrary.rulesDescription') }}</p>
        <code
          v-if="library.rulesDir"
          class="block truncate rounded-md border border-qt-border bg-qt-panel/40 px-2 py-1 text-[11px] text-qt-muted"
          :title="library.rulesDir"
          data-ai-prompt-rules-dir
          >{{ library.rulesDir }}</code
        >
        <p
          v-if="!library.rules.length"
          class="m-0 rounded-md border border-dashed border-qt-border px-2 py-1.5 text-[11px] text-qt-muted"
          data-ai-prompt-rules-empty
        >
          {{ t('settings.ai.promptLibrary.rulesEmpty') }}
        </p>
        <ul v-else class="m-0 flex list-none flex-col gap-1 p-0">
          <li
            v-for="(rule, index) in library.rules"
            :key="`${rule.name}-${index}`"
            class="flex min-w-0 items-center gap-1.5 rounded-md border border-qt-border px-2 py-1 text-[11px] text-qt-text"
            data-ai-prompt-rule-row
          >
            <FileText class="size-3 shrink-0 text-qt-muted" aria-hidden="true" />
            <span class="truncate" :title="rule.name">{{ rule.name }}</span>
          </li>
        </ul>
      </section>

      <div class="h-px bg-qt-border/60" aria-hidden="true" />

      <section class="flex flex-col gap-1.5" data-ai-prompt-skills>
        <div class="flex min-w-0 items-center gap-2">
          <Lightbulb class="size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
          <span class="text-xs font-medium text-qt-text">{{ t('settings.ai.promptLibrary.skills') }}</span>
          <span class="text-[11px] text-qt-muted" data-ai-prompt-skills-count>
            {{ t('settings.ai.promptLibrary.skillsCount', { count: library.skills.length }) }}
          </span>
          <QtermButton
            v-if="library.skillsDir"
            type="button"
            variant="ghost"
            size="xs"
            class="ms-auto h-6! min-h-6! gap-1 px-1.5 text-[11px] text-qt-muted"
            data-ai-prompt-copy="skills"
            :aria-label="`${t('settings.ai.promptLibrary.copyPath')}: ${library.skillsDir}`"
            @click="copyPath('skills')"
          >
            <Copy class="size-3 shrink-0" aria-hidden="true" />
            {{
              copiedKey === 'skills' ? t('settings.ai.promptLibrary.copied') : t('settings.ai.promptLibrary.copyPath')
            }}
          </QtermButton>
        </div>
        <p class="m-0 text-[11px] leading-4 text-qt-muted">{{ t('settings.ai.promptLibrary.skillsDescription') }}</p>
        <code
          v-if="library.skillsDir"
          class="block truncate rounded-md border border-qt-border bg-qt-panel/40 px-2 py-1 text-[11px] text-qt-muted"
          :title="library.skillsDir"
          data-ai-prompt-skills-dir
          >{{ library.skillsDir }}</code
        >
        <p
          v-if="!library.skills.length"
          class="m-0 rounded-md border border-dashed border-qt-border px-2 py-1.5 text-[11px] text-qt-muted"
          data-ai-prompt-skills-empty
        >
          {{ t('settings.ai.promptLibrary.skillsEmpty') }}
        </p>
        <ul v-else class="m-0 flex list-none flex-col gap-1 p-0">
          <li
            v-for="(skill, index) in library.skills"
            :key="`${skill.name}-${index}`"
            class="flex min-w-0 flex-col gap-0.5 rounded-md border border-qt-border px-2 py-1 text-[11px]"
            data-ai-prompt-skill-row
          >
            <span class="flex min-w-0 items-center gap-1.5 text-qt-text">
              <Lightbulb class="size-3 shrink-0 text-qt-muted" aria-hidden="true" />
              <span class="truncate" :title="skill.name">{{ skill.name }}</span>
            </span>
            <span
              v-if="skill.description"
              class="truncate ps-[18px] text-[11px] text-qt-muted"
              :title="skill.description"
            >
              {{ skill.description }}
            </span>
          </li>
        </ul>
      </section>
    </div>
  </div>
</template>
