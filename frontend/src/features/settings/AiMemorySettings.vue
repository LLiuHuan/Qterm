<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { Brain, Pencil, Plus, Trash2 } from '@lucide/vue'
import {
  IconButton,
  QtermButton,
  QtermEmptyState,
  QtermFormMessage,
  QtermSettingsSectionHeader,
  QtermTextarea,
  RefreshIconButton,
} from '../../components/common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../../components/common/dialog'
import {
  Select as QtermSelect,
  SelectContent,
  SelectItem as QtermSelectItem,
  SelectTrigger as QtermSelectTrigger,
  SelectValue,
} from '../../components/common/form-controls'
import { ScrollArea } from '../../components/common/control-primitives'
import { useI18n } from '../../locales'
import { aiErrorMessage } from '../../services/ai'
import { createHostGateway } from '../../services/hosts'
import { deleteAIMemory, loadAIMemories, saveAIMemory, type AIMemory } from '../../services/aiMemory'
import { toast } from '../../services/toast'

const { t } = useI18n()

const GLOBAL_SCOPE_VALUE = '__qterm_global_scope__'

interface HostOption {
  id: string
  name: string
}

const memories = ref<AIMemory[]>([])
const hosts = ref<HostOption[]>([])
const loading = ref(false)
const loadError = ref('')

const editorOpen = ref(false)
const editingId = ref('')
const editor = reactive({ text: '', hostId: '' })
const editorError = ref('')
const saving = ref(false)

const deleteOpen = ref(false)
const deleteTarget = ref<AIMemory | null>(null)
const deleteError = ref('')
const deletingId = ref('')

const editorTitle = computed(() =>
  t(editingId.value ? 'settings.ai.memory.editTitle' : 'settings.ai.memory.createTitle'),
)
const textLength = computed(() => [...editor.text.trim()].length)
const scopeOptions = computed(() => {
  const options = [{ value: GLOBAL_SCOPE_VALUE, label: t('settings.ai.memory.scopeGlobal') }]
  for (const host of hosts.value) {
    options.push({ value: host.id, label: host.name })
  }
  if (editor.hostId && !hosts.value.some((host) => host.id === editor.hostId)) {
    options.push({ value: editor.hostId, label: t('settings.ai.memory.scopeHostUnknown') })
  }
  return options
})

function hostName(hostId: string): string {
  return hosts.value.find((host) => host.id === hostId)?.name || t('settings.ai.memory.scopeHostUnknown')
}

function scopeLabel(memory: AIMemory): string {
  return memory.hostId ? hostName(memory.hostId) : t('settings.ai.memory.scopeGlobal')
}

async function load(): Promise<void> {
  if (loading.value) return
  loading.value = true
  loadError.value = ''
  try {
    memories.value = await loadAIMemories()
  } catch (cause) {
    loadError.value = aiErrorMessage(cause, t('settings.ai.memory.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function loadHosts(): Promise<void> {
  try {
    const records = await createHostGateway().list()
    hosts.value = records
      .map((record) => ({ id: record.id, name: record.name || record.address || record.id }))
      .filter((record) => record.id)
  } catch {
    hosts.value = []
  }
}

function openCreate(): void {
  editingId.value = ''
  editor.text = ''
  editor.hostId = ''
  editorError.value = ''
  editorOpen.value = true
}

function openEdit(memory: AIMemory): void {
  editingId.value = memory.id
  editor.text = memory.text
  editor.hostId = memory.hostId ?? ''
  editorError.value = ''
  editorOpen.value = true
}

function closeEditor(): void {
  if (saving.value) return
  editorOpen.value = false
}

async function submit(): Promise<void> {
  const text = editor.text.trim()
  if (!text || textLength.value > 500) {
    editorError.value = t('settings.ai.memory.invalid')
    return
  }
  saving.value = true
  editorError.value = ''
  try {
    memories.value = await saveAIMemory({ id: editingId.value, text, hostId: editor.hostId })
    editorOpen.value = false
    toast.success(t('settings.ai.memory.saved'))
  } catch (cause) {
    editorError.value = aiErrorMessage(cause, t('settings.ai.memory.saveFailed'))
  } finally {
    saving.value = false
  }
}

function requestDelete(memory: AIMemory): void {
  deleteTarget.value = memory
  deleteError.value = ''
  deleteOpen.value = true
}

function closeDelete(): void {
  if (deletingId.value) return
  deleteOpen.value = false
}

async function confirmDelete(): Promise<void> {
  const target = deleteTarget.value
  if (!target || deletingId.value) return
  deletingId.value = target.id
  deleteError.value = ''
  try {
    memories.value = await deleteAIMemory(target.id)
    deleteOpen.value = false
    toast.success(t('settings.ai.memory.deleted'))
  } catch (cause) {
    deleteError.value = aiErrorMessage(cause, t('settings.ai.memory.deleteFailed'))
  } finally {
    deletingId.value = ''
  }
}

onMounted(() => {
  void load()
  void loadHosts()
})
</script>

<template>
  <div class="flex flex-col gap-4" data-ai-memory-settings>
    <QtermSettingsSectionHeader
      class="settings-subsection-header flex-cb mt-2 gap-3"
      :label="t('settings.ai.memory.title')"
      :description="t('settings.ai.memory.description')"
    >
      <template #actions>
        <div class="flex shrink-0 items-center gap-1.5">
          <QtermButton size="xs" variant="outline" type="button" class="gap-1" data-ai-memory-add @click="openCreate">
            <Plus class="size-3" aria-hidden="true" />
            {{ t('settings.ai.memory.add') }}
          </QtermButton>
          <RefreshIconButton
            :label="t('settings.ai.memory.refresh')"
            :spinning="loading"
            :disabled="loading"
            data-ai-memory-refresh
            @click="load"
          />
        </div>
      </template>
    </QtermSettingsSectionHeader>

    <div
      class="settings-card flex flex-col gap-3 rounded-xl border border-solid border-qt-border px-3 py-3 [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
      data-ai-memory-list
    >
      <p class="m-0 text-xs text-qt-muted" data-ai-memory-hint>{{ t('settings.ai.memory.hint') }}</p>
      <p v-if="loading" class="m-0 text-xs text-qt-muted">{{ t('settings.ai.memory.loading') }}</p>
      <QtermFormMessage v-if="loadError" variant="error" data-ai-memory-load-error>
        {{ loadError }}
      </QtermFormMessage>
      <QtermEmptyState
        v-if="!loading && !loadError && !memories.length"
        variant="outlined"
        :icon="Brain"
        :title="t('settings.ai.memory.emptyTitle')"
        :description="t('settings.ai.memory.emptyHint')"
        data-ai-memory-empty
      />
      <ScrollArea
        v-else-if="memories.length"
        type="hover"
        :scroll-hide-delay="600"
        :class="memories.length > 6 ? 'h-72' : ''"
        data-ai-memory-scroll
      >
        <ul class="m-0 flex list-none flex-col gap-1 p-0">
          <li
            v-for="memory in memories"
            :key="memory.id"
            class="flex min-w-0 items-start gap-2 rounded-md border border-qt-border px-2 py-1.5"
            data-ai-memory-row
          >
            <Brain class="mt-0.5 size-3.5 shrink-0 text-qt-muted" aria-hidden="true" />
            <span class="flex min-w-0 flex-1 flex-col gap-0.5">
              <span class="min-w-0 break-words text-xs leading-5 text-qt-text" data-ai-memory-text>{{
                memory.text
              }}</span>
              <span class="text-[11px] text-qt-muted" data-ai-memory-scope>{{ scopeLabel(memory) }}</span>
            </span>
            <span class="inline-flex shrink-0 items-center">
              <IconButton
                :label="t('settings.ai.memory.edit')"
                size="icon-xs"
                data-ai-memory-edit
                @click="openEdit(memory)"
              >
                <Pencil :size="12" />
              </IconButton>
              <IconButton
                :label="t('settings.ai.memory.delete')"
                size="icon-xs"
                danger
                data-ai-memory-delete
                @click="requestDelete(memory)"
              >
                <Trash2 :size="12" />
              </IconButton>
            </span>
          </li>
        </ul>
      </ScrollArea>
    </div>

    <QtermDialog v-model:open="editorOpen">
      <QtermDialogContent data-ai-memory-dialog :close-on-escape="true">
        <QtermDialogHeader :title="editorTitle" @close="closeEditor" />
        <form class="dialog-body flex flex-col gap-3" @submit.prevent="submit">
          <p class="m-0 text-xs text-qt-muted" data-ai-memory-form-hint>{{ t('settings.ai.memory.formHint') }}</p>
          <label class="flex flex-col gap-1 text-xs text-qt-muted">
            <span>{{ t('settings.ai.memory.textLabel') }}</span>
            <QtermTextarea
              v-model="editor.text"
              rows="5"
              maxlength="500"
              :placeholder="t('settings.ai.memory.textPlaceholder')"
              data-ai-memory-form-text
            />
          </label>
          <p class="m-0 text-right text-[11px] text-qt-muted" data-ai-memory-form-count>
            {{ t('settings.ai.memory.textCount', { count: textLength }) }}
          </p>
          <label class="flex flex-col gap-1 text-xs text-qt-muted">
            <span>{{ t('settings.ai.memory.scope') }}</span>
            <QtermSelect
              :model-value="editor.hostId || GLOBAL_SCOPE_VALUE"
              @update:model-value="(value) => (editor.hostId = value === GLOBAL_SCOPE_VALUE ? '' : String(value ?? ''))"
            >
              <QtermSelectTrigger class="w-full" :aria-label="t('settings.ai.memory.scope')" data-ai-memory-form-scope>
                <SelectValue />
              </QtermSelectTrigger>
              <SelectContent position="popper">
                <QtermSelectItem v-for="option in scopeOptions" :key="option.value" :value="option.value">
                  {{ option.label }}
                </QtermSelectItem>
              </SelectContent>
            </QtermSelect>
          </label>
          <QtermFormMessage v-if="editorError" variant="error" data-ai-memory-form-error>
            {{ editorError }}
          </QtermFormMessage>
          <QtermDialogFooter>
            <QtermButton
              variant="outline"
              size="sm"
              type="button"
              class="text-xs"
              :disabled="saving"
              data-ai-memory-form-cancel
              @click="closeEditor"
            >
              {{ t('settings.ai.memory.cancel') }}
            </QtermButton>
            <QtermButton size="sm" type="submit" class="text-xs" :disabled="saving" data-ai-memory-form-save>
              {{ saving ? t('settings.ai.memory.saving') : t('settings.ai.memory.save') }}
            </QtermButton>
          </QtermDialogFooter>
        </form>
      </QtermDialogContent>
    </QtermDialog>

    <QtermDialog v-model:open="deleteOpen">
      <QtermDialogContent data-ai-memory-delete-dialog :close-on-escape="true">
        <QtermDialogHeader :title="t('settings.ai.memory.deleteTitle')" @close="closeDelete" />
        <div class="dialog-body flex flex-col gap-3">
          <p class="m-0 text-sm leading-6 text-qt-muted" data-ai-memory-delete-message>
            {{ t('settings.ai.memory.deleteConfirm', { text: deleteTarget?.text ?? '' }) }}
          </p>
          <QtermFormMessage v-if="deleteError" variant="error" data-ai-memory-delete-error>
            {{ deleteError }}
          </QtermFormMessage>
        </div>
        <QtermDialogFooter>
          <QtermButton
            variant="outline"
            size="sm"
            type="button"
            class="text-xs"
            :disabled="!!deletingId"
            data-ai-memory-delete-cancel
            @click="closeDelete"
          >
            {{ t('settings.ai.memory.cancel') }}
          </QtermButton>
          <QtermButton
            size="sm"
            type="button"
            class="text-xs"
            :disabled="!!deletingId"
            data-ai-memory-delete-confirm
            @click="confirmDelete"
          >
            {{ deletingId ? t('settings.ai.memory.deleting') : t('settings.ai.memory.delete') }}
          </QtermButton>
        </QtermDialogFooter>
      </QtermDialogContent>
    </QtermDialog>
  </div>
</template>
