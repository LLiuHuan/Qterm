<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { FileText, FolderOpen, Lightbulb, Pencil, Plus, Trash2 } from '@lucide/vue'
import {
  IconButton,
  QtermButton,
  QtermFormMessage,
  QtermInput,
  RefreshIconButton,
  QtermSettingsSectionHeader,
  QtermTextarea,
} from '../../components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import { useI18n } from '../../locales'
import { aiErrorMessage } from '../../services/ai'
import {
  deleteAIPromptDocument,
  loadAIPromptLibrary,
  saveAIPromptDocument,
  type AIPromptDocumentKind,
  type AIPromptLibrary,
} from '../../services/aiPromptLibrary'
import { toast } from '../../services/toast'

const { t } = useI18n()
const library = ref<AIPromptLibrary>({ rulesDir: '', skillsDir: '', rules: [], skills: [], rulesPrompt: '' })
const loading = ref(false)

const editorOpen = ref(false)
const editorKind = ref<AIPromptDocumentKind>('rule')
const editingName = ref('')
const editor = reactive({ name: '', content: '' })
const editorError = ref('')
const saving = ref(false)

const deleteOpen = ref(false)
const deleteTarget = ref<{ kind: AIPromptDocumentKind; name: string; label: string } | null>(null)
const deleteError = ref('')
const deleting = ref(false)

const editorTitle = computed(() => {
  if (editingName.value) {
    return t(editorKind.value === 'rule' ? 'settings.ai.promptLibrary.editRule' : 'settings.ai.promptLibrary.editSkill')
  }
  return t(editorKind.value === 'rule' ? 'settings.ai.promptLibrary.addRule' : 'settings.ai.promptLibrary.addSkill')
})

async function refresh(): Promise<void> {
  if (loading.value) return
  loading.value = true
  try {
    library.value = await loadAIPromptLibrary()
  } finally {
    loading.value = false
  }
}

function openCreate(kind: AIPromptDocumentKind): void {
  editorKind.value = kind
  editingName.value = ''
  editor.name = ''
  editor.content = ''
  editorError.value = ''
  editorOpen.value = true
}

function openEdit(kind: AIPromptDocumentKind, name: string, content: string): void {
  editorKind.value = kind
  editingName.value = name
  editor.name = name
  editor.content = content
  editorError.value = ''
  editorOpen.value = true
}

function closeEditor(): void {
  if (saving.value) return
  editorOpen.value = false
}

async function submitEditor(): Promise<void> {
  if (saving.value) return
  saving.value = true
  editorError.value = ''
  try {
    library.value = await saveAIPromptDocument(editorKind.value, editingName.value || editor.name, editor.content)
    editorOpen.value = false
    toast.success(t('settings.ai.promptLibrary.saved'))
  } catch (cause) {
    editorError.value = aiErrorMessage(cause, t('settings.ai.promptLibrary.saveFailed'))
  } finally {
    saving.value = false
  }
}

function requestDelete(kind: AIPromptDocumentKind, name: string, label: string): void {
  deleteTarget.value = { kind, name, label }
  deleteError.value = ''
  deleteOpen.value = true
}

function closeDelete(): void {
  if (deleting.value) return
  deleteOpen.value = false
}

async function confirmDelete(): Promise<void> {
  const target = deleteTarget.value
  if (!target || deleting.value) return
  deleting.value = true
  deleteError.value = ''
  try {
    library.value = await deleteAIPromptDocument(target.kind, target.name)
    deleteOpen.value = false
    toast.success(t('settings.ai.promptLibrary.deleted'))
  } catch (cause) {
    deleteError.value = aiErrorMessage(cause, t('settings.ai.promptLibrary.deleteFailed'))
  } finally {
    deleting.value = false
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
        <div class="flex shrink-0 items-center gap-1.5">
          <QtermButton
            size="xs"
            variant="outline"
            type="button"
            class="gap-1"
            data-ai-prompt-add-rule
            @click="openCreate('rule')"
          >
            <Plus class="size-3" aria-hidden="true" />
            {{ t('settings.ai.promptLibrary.addRule') }}
          </QtermButton>
          <QtermButton
            size="xs"
            variant="outline"
            type="button"
            class="gap-1"
            data-ai-prompt-add-skill
            @click="openCreate('skill')"
          >
            <Plus class="size-3" aria-hidden="true" />
            {{ t('settings.ai.promptLibrary.addSkill') }}
          </QtermButton>
          <RefreshIconButton
            :label="t('settings.ai.promptLibrary.refresh')"
            :spinning="loading"
            :disabled="loading"
            data-ai-prompt-refresh
            @click="refresh"
          />
        </div>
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
        </div>
        <p class="m-0 text-[11px] leading-4 text-qt-muted">{{ t('settings.ai.promptLibrary.rulesDescription') }}</p>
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
            <span class="min-w-0 flex-1 truncate" :title="rule.name">{{ rule.name }}</span>
            <span class="inline-flex shrink-0 items-center">
              <IconButton
                :label="t('settings.ai.promptLibrary.edit')"
                size="icon-xs"
                data-ai-prompt-rule-edit
                @click="openEdit('rule', rule.name, rule.content)"
              >
                <Pencil :size="12" />
              </IconButton>
              <IconButton
                :label="t('settings.ai.promptLibrary.delete')"
                size="icon-xs"
                danger
                data-ai-prompt-rule-delete
                @click="requestDelete('rule', rule.name, rule.name)"
              >
                <Trash2 :size="12" />
              </IconButton>
            </span>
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
        </div>
        <p class="m-0 text-[11px] leading-4 text-qt-muted">{{ t('settings.ai.promptLibrary.skillsDescription') }}</p>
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
            :key="`${skill.fileName || skill.name}-${index}`"
            class="flex min-w-0 items-center gap-1.5 rounded-md border border-qt-border px-2 py-1 text-[11px]"
            data-ai-prompt-skill-row
          >
            <span class="flex min-w-0 flex-1 flex-col gap-0.5">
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
            </span>
            <span class="inline-flex shrink-0 items-center">
              <IconButton
                :label="t('settings.ai.promptLibrary.edit')"
                size="icon-xs"
                data-ai-prompt-skill-edit
                @click="openEdit('skill', skill.fileName || skill.name, skill.content)"
              >
                <Pencil :size="12" />
              </IconButton>
              <IconButton
                :label="t('settings.ai.promptLibrary.delete')"
                size="icon-xs"
                danger
                data-ai-prompt-skill-delete
                @click="requestDelete('skill', skill.fileName || skill.name, skill.name)"
              >
                <Trash2 :size="12" />
              </IconButton>
            </span>
          </li>
        </ul>
      </section>
    </div>

    <QtermDialog v-model:open="editorOpen">
      <QtermDialogContent data-ai-prompt-editor-dialog>
        <QtermDialogHeader :title="editorTitle" @close="closeEditor" />
        <form class="dialog-body flex flex-col gap-3" @submit.prevent="submitEditor">
          <p class="m-0 text-xs leading-5 text-qt-muted" data-ai-prompt-editor-hint>
            {{ t('settings.ai.promptLibrary.dialogHint') }}
          </p>
          <QtermFormMessage v-if="editorError" variant="error" data-ai-prompt-form-error>
            {{ editorError }}
          </QtermFormMessage>
          <label class="flex flex-col gap-1 text-xs">
            <span class="text-qt-muted">
              {{
                editorKind === 'rule'
                  ? t('settings.ai.promptLibrary.ruleName')
                  : t('settings.ai.promptLibrary.skillFileName')
              }}
            </span>
            <QtermInput
              v-model="editor.name"
              name="prompt-document-name"
              :disabled="!!editingName"
              :placeholder="
                editorKind === 'rule'
                  ? t('settings.ai.promptLibrary.ruleNamePlaceholder')
                  : t('settings.ai.promptLibrary.skillFileNamePlaceholder')
              "
              data-ai-prompt-form-name
            />
          </label>
          <label class="flex flex-col gap-1 text-xs">
            <span class="text-qt-muted">{{ t('settings.ai.promptLibrary.content') }}</span>
            <QtermTextarea
              v-model="editor.content"
              rows="10"
              :placeholder="
                editorKind === 'rule'
                  ? t('settings.ai.promptLibrary.ruleContentPlaceholder')
                  : t('settings.ai.promptLibrary.skillContentPlaceholder')
              "
              data-ai-prompt-form-content
            />
          </label>
        </form>
        <QtermDialogFooter>
          <QtermButton
            variant="outline"
            size="sm"
            type="button"
            class="text-xs"
            :disabled="saving"
            data-ai-prompt-form-cancel
            @click="closeEditor"
          >
            {{ t('settings.ai.promptLibrary.cancel') }}
          </QtermButton>
          <QtermButton
            type="button"
            size="sm"
            class="text-xs"
            :disabled="saving"
            data-ai-prompt-form-save
            @click="submitEditor"
          >
            {{ saving ? t('settings.ai.promptLibrary.saving') : t('settings.ai.promptLibrary.save') }}
          </QtermButton>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>

    <QtermDialog v-model:open="deleteOpen">
      <QtermDialogContent data-ai-prompt-delete-dialog>
        <QtermDialogHeader :title="t('settings.ai.promptLibrary.deleteTitle')" @close="closeDelete" />
        <div class="dialog-body flex flex-col gap-3">
          <p class="m-0 text-xs leading-5 text-qt-text" data-ai-prompt-delete-message>
            {{
              t('settings.ai.promptLibrary.deleteConfirm', {
                name: deleteTarget?.label ?? '',
              })
            }}
          </p>
          <QtermFormMessage v-if="deleteError" variant="error" data-ai-prompt-delete-error>
            {{ deleteError }}
          </QtermFormMessage>
        </div>
        <QtermDialogFooter>
          <QtermButton
            variant="outline"
            size="sm"
            type="button"
            class="text-xs"
            :disabled="deleting"
            data-ai-prompt-delete-cancel
            @click="closeDelete"
          >
            {{ t('settings.ai.promptLibrary.cancel') }}
          </QtermButton>
          <QtermButton
            size="sm"
            type="button"
            class="text-xs"
            :disabled="deleting"
            data-ai-prompt-delete-confirm
            @click="confirmDelete"
          >
            {{ deleting ? t('settings.ai.promptLibrary.deleting') : t('settings.ai.promptLibrary.delete') }}
          </QtermButton>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>
  </div>
</template>
