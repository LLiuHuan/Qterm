<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { GripVertical, Plus, Server, Trash2 } from '@lucide/vue'
import { VueDraggable } from 'vue-draggable-plus'
import { IconButton, QtermButton, QtermCheckbox, QtermInput, QtermSettingsSectionHeader } from '../../components/common'
import HostSelectionDialog, { type HostSelectionValue } from '../../components/dialogs/HostSelectionDialog.vue'
import { connectAssetChanged } from '../../services/assetEvents'
import { createHostGateway, type GroupRecord, type HostRecord } from '../../services/hosts'
import { useI18n } from '@/locales'
import {
  MAX_TERMINAL_OUTPUT_TRIGGER_RULES,
  cloneTerminalOutputTriggerRules,
  createTerminalOutputTriggerRule,
  terminalOutputTriggerNameError,
  terminalOutputTriggerPatternError,
  type TerminalOutputTriggerNameError,
  type TerminalOutputTriggerRule,
} from './terminalOutputTriggers'

const props = defineProps<{
  rules: TerminalOutputTriggerRule[]
}>()

const emit = defineEmits<{
  'update:rules': [value: TerminalOutputTriggerRule[]]
}>()

const { t } = useI18n()

const atLimit = computed(() => props.rules.length >= MAX_TERMINAL_OUTPUT_TRIGGER_RULES)
const titleText = computed(() => t('settings.outputTriggers.title', { count: props.rules.length }))
const nameErrors = computed(() => props.rules.map((_, index) => terminalOutputTriggerNameError(props.rules, index)))
const draggableRules = computed<TerminalOutputTriggerRule[]>({
  get: () => props.rules,
  set: (value) => emit('update:rules', cloneTerminalOutputTriggerRules(value)),
})

function updateRule(index: number, patch: Partial<TerminalOutputTriggerRule>): void {
  emit(
    'update:rules',
    cloneTerminalOutputTriggerRules(
      props.rules.map((rule, ruleIndex) => (ruleIndex === index ? { ...rule, ...patch } : rule)),
    ),
  )
}

function addRule(): void {
  if (atLimit.value) return
  emit('update:rules', [...cloneTerminalOutputTriggerRules(props.rules), createTerminalOutputTriggerRule()])
}

function removeRule(index: number): void {
  emit('update:rules', cloneTerminalOutputTriggerRules(props.rules.filter((_, ruleIndex) => ruleIndex !== index)))
}

function patternInvalid(rule: TerminalOutputTriggerRule): boolean {
  return terminalOutputTriggerPatternError(rule.pattern) === 'invalid'
}

function nameErrorText(error: TerminalOutputTriggerNameError | null | undefined): string {
  if (error === 'required') return t('settings.outputTriggers.rule.nameRequired')
  if (error === 'duplicate') return t('settings.outputTriggers.rule.nameDuplicate')
  return ''
}

function invalidInputFocusStyle(invalid: boolean): Record<string, string> | undefined {
  if (!invalid) return undefined
  return {
    '--qt-focus': 'var(--qt-danger)',
    '--qt-reference-input-border': 'var(--qt-danger)',
    '--qt-reference-ring': 'var(--qt-danger)',
  }
}

function noActions(rule: TerminalOutputTriggerRule): boolean {
  return !rule.notify && !rule.highlight
}

function scopeSummary(rule: TerminalOutputTriggerRule): string {
  const hosts = rule.scope.hostIds.length
  const groups = rule.scope.groupIds.length
  if (hosts === 0 && groups === 0) return t('settings.outputTriggers.scope.all')
  return t('settings.outputTriggers.scope.selected', { hosts, groups })
}

const hostGateway = createHostGateway()
const hosts = ref<HostRecord[]>([])
const groups = ref<GroupRecord[]>([])
const scopeLoading = ref(false)
const scopeRuleId = ref<string | null>(null)
let disconnectAssets: (() => void) | null = null
let disposed = false

const sortedHosts = computed(() =>
  [...hosts.value].sort(
    (left, right) =>
      (left.name || left.address).localeCompare(right.name || right.address) ||
      left.address.localeCompare(right.address),
  ),
)
const sortedGroups = computed(() => [...groups.value].sort((left, right) => left.name.localeCompare(right.name)))
const scopeRule = computed(() => props.rules.find((rule) => rule.id === scopeRuleId.value) ?? null)

async function loadScopeOptions(showLoading: boolean): Promise<void> {
  if (showLoading) scopeLoading.value = true
  try {
    const [nextHosts, nextGroups] = await Promise.all([hostGateway.list(), hostGateway.listGroups()])
    if (disposed) return
    hosts.value = nextHosts
    groups.value = nextGroups
  } catch {
  } finally {
    if (showLoading && !disposed) scopeLoading.value = false
  }
}

function openScope(index: number): void {
  const rule = props.rules[index]
  if (!rule) return
  scopeRuleId.value = rule.id
  if (hosts.value.length === 0 && groups.value.length === 0 && !scopeLoading.value) {
    void loadScopeOptions(true)
  }
}

function closeScope(): void {
  scopeRuleId.value = null
}

function applyScope(selection: HostSelectionValue): void {
  const index = props.rules.findIndex((rule) => rule.id === scopeRuleId.value)
  if (index >= 0) {
    updateRule(index, {
      scope: { hostIds: [...selection.hostIds], groupIds: [...selection.groupIds] },
    })
  }
  closeScope()
}

function handleScopeOpenChange(open: boolean): void {
  if (!open) closeScope()
}

onMounted(() => {
  void loadScopeOptions(true)
  disconnectAssets = connectAssetChanged(() => {
    void loadScopeOptions(false)
  })
})

onBeforeUnmount(() => {
  disposed = true
  disconnectAssets?.()
  disconnectAssets = null
})
</script>

<template>
  <section class="settings-panel terminal-output-triggers-settings flex flex-col gap-4" :aria-label="titleText">
    <QtermSettingsSectionHeader
      class="settings-subsection-header terminal-output-triggers-header"
      :label="titleText"
      :description="t('settings.outputTriggers.description')"
    >
      <template #actions>
        <div class="terminal-output-trigger-toolbar">
          <QtermButton variant="outline" size="sm" type="button" class="text-xs" :disabled="atLimit" @click="addRule">
            <Plus :size="14" aria-hidden="true" />
            {{ t('settings.outputTriggers.add') }}
          </QtermButton>
        </div>
      </template>
    </QtermSettingsSectionHeader>

    <p v-if="atLimit" class="m-0 text-xs text-qt-muted">
      {{ t('settings.outputTriggers.limitReached', { count: MAX_TERMINAL_OUTPUT_TRIGGER_RULES }) }}
    </p>

    <div
      class="terminal-output-trigger-rules settings-card border border-solid border-qt-border rounded-xl [background:color-mix(in_srgb,var(--qt-panel)_32%,transparent)] [-webkit-backdrop-filter:blur(16px)_saturate(135%)] [backdrop-filter:blur(16px)_saturate(135%)]"
    >
      <div class="terminal-output-trigger-head text-xs" aria-hidden="true" data-output-trigger-head>
        <span></span>
        <span>{{ t('settings.keywordHighlight.table.enabled') }}</span>
        <span>{{ t('settings.outputTriggers.rule.namePlaceholder') }}</span>
        <span>{{ t('settings.outputTriggers.rule.pattern') }}</span>
        <span>{{ t('settings.outputTriggers.rule.caseSensitive') }}</span>
        <span>{{ t('settings.outputTriggers.rule.actionsLabel') }}</span>
        <span>{{ t('settings.outputTriggers.rule.scopeLabel') }}</span>
        <span>{{ t('settings.keywordHighlight.table.actions') }}</span>
      </div>

      <div v-if="props.rules.length === 0" class="terminal-output-trigger-empty text-sm">
        {{ t('settings.outputTriggers.empty') }}
      </div>

      <VueDraggable
        v-model="draggableRules"
        class="terminal-output-trigger-list"
        tag="div"
        handle=".terminal-output-trigger-drag-handle"
        draggable=".terminal-output-trigger-row"
        direction="vertical"
        :animation="300"
        easing="cubic-bezier(0.2, 0.8, 0.2, 1)"
        ghost-class="terminal-output-trigger-ghost"
        chosen-class="terminal-output-trigger-chosen"
        drag-class="terminal-output-trigger-drag"
        fallback-class="terminal-output-trigger-dragging"
        :force-fallback="true"
        :fallback-on-body="true"
        :fallback-tolerance="4"
        :swap-threshold="0.65"
        :invert-swap="true"
        :inverted-swap-threshold="0.3"
      >
        <div
          v-for="(rule, index) in draggableRules"
          :key="rule.id"
          class="terminal-output-trigger-row"
          data-output-trigger-row
        >
          <span
            class="terminal-output-trigger-drag-handle inline-flex min-w-0 items-center text-qt-muted"
            :title="t('settings.outputTriggers.rule.drag', { index: index + 1 })"
          >
            <GripVertical :size="15" aria-hidden="true" />
          </span>

          <QtermCheckbox
            :model-value="rule.enabled"
            :aria-label="t('settings.outputTriggers.rule.enabledAria', { index: index + 1 })"
            :disabled="nameErrors[index] !== null"
            @update:model-value="updateRule(index, { enabled: $event === true })"
          />

          <div
            class="terminal-output-trigger-name min-w-0"
            :class="{ 'is-invalid': nameErrors[index] !== null }"
            :style="invalidInputFocusStyle(nameErrors[index] !== null)"
          >
            <QtermInput
              :model-value="rule.name"
              class="min-w-0"
              :aria-label="t('settings.outputTriggers.rule.nameAria', { index: index + 1 })"
              :aria-invalid="nameErrors[index] !== null"
              :title="nameErrors[index] ? nameErrorText(nameErrors[index]) : undefined"
              aria-required="true"
              :placeholder="t('settings.outputTriggers.rule.namePlaceholder')"
              maxlength="120"
              @update:model-value="updateRule(index, { name: String($event) })"
            />
          </div>

          <div
            class="terminal-output-trigger-pattern flex min-w-0 flex-col gap-1"
            :class="{ 'is-invalid': patternInvalid(rule) }"
            :style="invalidInputFocusStyle(patternInvalid(rule))"
          >
            <QtermInput
              :model-value="rule.pattern"
              class="min-w-0 font-mono"
              :aria-label="t('settings.outputTriggers.rule.patternAria', { index: index + 1 })"
              :aria-invalid="patternInvalid(rule)"
              :placeholder="t('settings.outputTriggers.rule.patternPlaceholder')"
              spellcheck="false"
              autocapitalize="off"
              autocomplete="off"
              maxlength="512"
              @update:model-value="updateRule(index, { pattern: String($event) })"
            />
            <small v-if="patternInvalid(rule)" class="text-xs text-qt-danger" role="alert">
              {{ t('settings.outputTriggers.rule.patternInvalid') }}
            </small>
          </div>

          <div class="terminal-output-trigger-case flex min-w-0 items-center">
            <QtermCheckbox
              :model-value="rule.caseSensitive"
              :aria-label="t('settings.outputTriggers.rule.caseSensitive')"
              @update:model-value="updateRule(index, { caseSensitive: $event === true })"
            />
          </div>

          <div class="terminal-output-trigger-actions flex min-w-0 flex-col gap-1">
            <div class="flex flex-wrap items-center gap-x-3 gap-y-1">
              <span class="inline-flex items-center gap-1.5 whitespace-nowrap text-xs">
                <QtermCheckbox
                  :model-value="rule.notify"
                  :aria-label="t('settings.outputTriggers.rule.notify')"
                  @update:model-value="updateRule(index, { notify: $event === true })"
                />
                <span>{{ t('settings.outputTriggers.rule.notify') }}</span>
              </span>
              <span class="inline-flex items-center gap-1.5 whitespace-nowrap text-xs">
                <QtermCheckbox
                  :model-value="rule.highlight"
                  :aria-label="t('settings.outputTriggers.rule.highlight')"
                  @update:model-value="updateRule(index, { highlight: $event === true })"
                />
                <span>{{ t('settings.outputTriggers.rule.highlight') }}</span>
              </span>
            </div>
            <small v-if="noActions(rule)" class="text-xs text-qt-danger" role="alert">
              {{ t('settings.outputTriggers.rule.actionsEmpty') }}
            </small>
          </div>

          <div class="terminal-output-trigger-scope min-w-0">
            <QtermButton
              variant="outline"
              size="sm"
              type="button"
              class="min-w-0 max-w-full gap-1.5 text-xs"
              :title="scopeSummary(rule)"
              :aria-label="t('settings.outputTriggers.rule.scopeAria', { index: index + 1 })"
              @click="openScope(index)"
            >
              <Server :size="14" aria-hidden="true" />
              <span class="min-w-0 truncate">{{ scopeSummary(rule) }}</span>
            </QtermButton>
          </div>

          <IconButton
            danger
            size="icon-sm"
            class="terminal-output-trigger-remove-button"
            :label="t('settings.outputTriggers.rule.delete', { index: index + 1 })"
            @click="removeRule(index)"
          >
            <Trash2 :size="14" aria-hidden="true" />
          </IconButton>
        </div>
      </VueDraggable>
    </div>

    <HostSelectionDialog
      :open="scopeRuleId !== null"
      :hosts="sortedHosts"
      :groups="sortedGroups"
      :show-groups="true"
      :selected-host-ids="scopeRule?.scope.hostIds ?? []"
      :selected-group-ids="scopeRule?.scope.groupIds ?? []"
      :loading="scopeLoading"
      @update:open="handleScopeOpenChange"
      @confirm="applyScope"
    />
  </section>
</template>

<style scoped>
.terminal-output-triggers-header {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 12px;
}

.terminal-output-trigger-toolbar {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px;
}

.terminal-output-trigger-toolbar :deep([data-slot='button']) {
  gap: 5px;
}

.terminal-output-trigger-rules {
  overflow: hidden;
  padding: 0 10px;
  container-type: inline-size;
  container-name: terminal-output-triggers;
}

.terminal-output-trigger-list {
  display: flex;
  flex-direction: column;
}

.terminal-output-trigger-head,
.terminal-output-trigger-row {
  display: grid;

  grid-template-columns:
    20px 30px minmax(90px, 0.85fr) minmax(132px, 1.4fr) minmax(68px, 0.5fr)
    minmax(124px, 1fr) minmax(200px, 1.05fr) 28px;
  align-items: center;
  gap: 8px;
}

.terminal-output-trigger-head {
  min-height: 38px;
  border-bottom: 1px solid var(--qt-theme-divider, var(--qt-border));
  color: var(--qt-muted);
}

.terminal-output-trigger-row {
  min-height: 52px;
  border-bottom: 1px solid var(--qt-theme-divider, var(--qt-border));
  transition:
    background-color 120ms ease,
    opacity 120ms ease;
}

.terminal-output-trigger-row:last-child {
  border-bottom: 0;
}

.terminal-output-trigger-drag-handle {
  color: var(--qt-muted);
  cursor: grab;
  transition:
    color 120ms ease,
    transform 120ms ease;
}

.terminal-output-trigger-drag-handle:hover {
  color: var(--qt-text);
  transform: scale(1.08);
}

.terminal-output-trigger-row :deep(.terminal-output-trigger-remove-button) {
  transition:
    color 120ms ease,
    background-color 120ms ease,
    transform 120ms ease;
}

.terminal-output-trigger-row :deep(.terminal-output-trigger-remove-button:hover) {
  color: var(--qt-danger);
  background: color-mix(in srgb, var(--qt-danger) 12%, transparent);
  transform: scale(1.06);
}

.terminal-output-trigger-row :deep(.terminal-output-trigger-remove-button:focus-visible) {
  color: var(--qt-danger);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--qt-danger) 28%, transparent);
}

.terminal-output-trigger-row :deep([data-slot='input']) {
  min-width: 0;
}

.terminal-output-trigger-pattern :deep([data-slot='input']) {
  font-family: var(--qt-font-mono);
}

.terminal-output-trigger-name.is-invalid :deep([data-slot='input']),
.terminal-output-trigger-pattern.is-invalid :deep([data-slot='input']) {
  border-color: var(--qt-danger) !important;

  outline: 1px solid var(--qt-danger) !important;
  outline-offset: -1px;
}

.terminal-output-trigger-empty {
  padding: 28px 12px;
  color: var(--qt-muted);
  text-align: center;
}

@container terminal-output-triggers (max-width: 750px) {
  .terminal-output-trigger-head {
    display: none;
  }

  .terminal-output-trigger-row {
    grid-template-columns: 20px 30px minmax(0, 1fr) 28px;
    gap: 8px;
    padding: 8px 0;
  }

  .terminal-output-trigger-row > :nth-child(3),
  .terminal-output-trigger-row > :nth-child(4),
  .terminal-output-trigger-row > :nth-child(5),
  .terminal-output-trigger-row > :nth-child(6),
  .terminal-output-trigger-row > :nth-child(7) {
    grid-column: 3;
  }

  .terminal-output-trigger-row > :nth-child(8) {
    grid-column: 4;
    grid-row: 1;
  }
}

@media (max-width: 1180px) {
  .terminal-output-triggers-header {
    align-items: flex-start;
    flex-direction: column;
  }
}

:global(.terminal-output-trigger-ghost) {
  display: grid !important;
  min-height: 52px !important;
  opacity: 0.42 !important;
  background: color-mix(in srgb, var(--qt-accent) 14%, var(--qt-panel)) !important;
  border: 1px dashed var(--qt-accent) !important;
  visibility: visible !important;
}

:global(.terminal-output-trigger-chosen) {
  background: color-mix(in srgb, var(--qt-accent) 8%, transparent) !important;
}

:global(.terminal-output-trigger-drag) {
  cursor: grabbing !important;
  box-shadow: 0 8px 22px rgb(0 0 0 / 18%) !important;
}

:global(.terminal-output-trigger-dragging) {
  cursor: grabbing !important;
  box-shadow: 0 10px 24px rgb(0 0 0 / 22%) !important;
  border: 1px solid color-mix(in srgb, var(--qt-accent) 45%, var(--qt-border)) !important;
}
</style>
