<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { Check, Folder } from '@lucide/vue'
import { HostIcon, QtermButton, QtermSearchToolbar } from '../common'
import { QtermDialog, QtermDialogContent, QtermDialogFooter, QtermDialogHeader } from '../common/dialog'
import { ScrollArea } from '../common/control-primitives'
import { useI18n } from '@/locales'

export interface HostSelectionHost {
  id: string
  name: string
  address: string
  protocol?: string
  icon?: string
  groupId?: string
}

export interface HostSelectionGroup {
  id: string
  name: string
}

export interface HostSelectionValue {
  hostIds: string[]
  groupIds: string[]
}

const props = withDefaults(
  defineProps<{
    open: boolean

    title?: string

    description?: string
    hosts: HostSelectionHost[]

    groups?: HostSelectionGroup[]

    showGroups?: boolean
    selectedHostIds?: string[]
    selectedGroupIds?: string[]

    loading?: boolean
    confirmLabel?: string
    cancelLabel?: string
    clearLabel?: string
  }>(),
  {
    title: undefined,
    description: undefined,
    groups: () => [],
    showGroups: false,
    selectedHostIds: () => [],
    selectedGroupIds: () => [],
    loading: false,
    confirmLabel: undefined,
    cancelLabel: undefined,
    clearLabel: undefined,
  },
)

const emit = defineEmits<{
  'update:open': [value: boolean]
  confirm: [value: HostSelectionValue]
}>()

const { t } = useI18n()
const query = ref('')
const searchRef = ref<InstanceType<typeof QtermSearchToolbar> | null>(null)
const selectedHosts = ref<string[]>([])
const selectedGroups = ref<string[]>([])

const groupsVisible = computed(() => props.showGroups && (props.groups ?? []).length > 0)

watch(
  () => props.open,
  (open) => {
    if (!open) return
    selectedHosts.value = [...new Set(props.selectedHostIds ?? [])]

    selectedGroups.value = props.showGroups ? [...new Set(props.selectedGroupIds ?? [])] : []
    query.value = ''
    void nextTick(() => searchRef.value?.focus())
  },
  { immediate: true },
)

function normalizeText(value: string): string {
  return value.trim().toLocaleLowerCase()
}

const searchTerm = computed(() => normalizeText(query.value))
const filteredHosts = computed(() => {
  if (!searchTerm.value) return props.hosts
  return props.hosts.filter((host) => {
    const haystack = `${host.name}\n${host.address}\n${host.protocol ?? ''}`.toLocaleLowerCase()
    return haystack.includes(searchTerm.value)
  })
})
const filteredGroups = computed(() => {
  if (!groupsVisible.value) return []
  if (!searchTerm.value) return props.groups ?? []
  return (props.groups ?? []).filter((group) => group.name.toLocaleLowerCase().includes(searchTerm.value))
})

const showLoading = computed(
  () => props.loading && props.hosts.length === 0 && (!groupsVisible.value || (props.groups ?? []).length === 0),
)
const hasVisibleOptions = computed(
  () => filteredHosts.value.length > 0 || (groupsVisible.value && filteredGroups.value.length > 0),
)
const noMatchLabel = computed(() => t('settings.outputTriggers.scope.noMatch'))
const emptyHostsLabel = computed(() => t('settings.outputTriggers.scope.emptyHosts'))
const title = computed(() => props.title ?? t('settings.outputTriggers.scope.dialogTitle'))
const description = computed(() => props.description ?? t('settings.outputTriggers.scope.dialogDescription'))
const confirmLabel = computed(() => props.confirmLabel ?? t('settings.outputTriggers.scope.confirm'))
const cancelLabel = computed(() => props.cancelLabel ?? t('settings.outputTriggers.scope.cancel'))
const clearLabel = computed(() => props.clearLabel ?? t('settings.outputTriggers.scope.clear'))

const hasSelection = computed(() => selectedHosts.value.length > 0 || selectedGroups.value.length > 0)
const selectedCount = computed(() => selectedHosts.value.length + selectedGroups.value.length)
const allSelected = computed(
  () =>
    props.hosts.every((host) => selectedHosts.value.includes(host.id)) &&
    (!groupsVisible.value || (props.groups ?? []).every((group) => selectedGroups.value.includes(group.id))),
)

function isHostSelected(id: string): boolean {
  return selectedHosts.value.includes(id)
}
function isGroupSelected(id: string): boolean {
  return selectedGroups.value.includes(id)
}
function toggleHost(id: string): void {
  selectedHosts.value = isHostSelected(id)
    ? selectedHosts.value.filter((item) => item !== id)
    : [...selectedHosts.value, id]
}
function toggleGroup(id: string): void {
  selectedGroups.value = isGroupSelected(id)
    ? selectedGroups.value.filter((item) => item !== id)
    : [...selectedGroups.value, id]
}
function clearSelection(): void {
  selectedHosts.value = []
  selectedGroups.value = []
}
function selectAll(): void {
  selectedHosts.value = props.hosts.map((host) => host.id)
  selectedGroups.value = groupsVisible.value
    ? [...new Set([...selectedGroups.value, ...(props.groups ?? []).map((group) => group.id)])]
    : selectedGroups.value
}
function close(): void {
  emit('update:open', false)
}
function handleOpenChange(value: boolean): void {
  if (value) emit('update:open', true)
  else close()
}
function confirm(): void {
  emit('confirm', {
    hostIds: [...selectedHosts.value],
    groupIds: props.showGroups ? [...selectedGroups.value] : [],
  })
  emit('update:open', false)
}
</script>

<template>
  <QtermDialog :open="props.open" @update:open="handleOpenChange">
    <QtermDialogContent
      v-if="props.open"
      size="md"
      class="host-selection-dialog"
      data-host-selection-dialog
      :close-on-escape="true"
      :show-close-button="false"
    >
      <QtermDialogHeader :title="title" :description="description" @close="close" />

      <div class="flex flex-col px-4 pb-4">
        <QtermSearchToolbar
          ref="searchRef"
          v-model="query"
          class="mt-3"
          :placeholder="t('shell.splitPicker.placeholder')"
          :search-aria-label="t('shell.splitPicker.search')"
          :clear-aria-label="t('shell.splitPicker.clear')"
        >
          <QtermButton
            variant="ghost"
            size="sm"
            type="button"
            class="text-xs"
            :disabled="allSelected"
            data-host-selection-select-all
            @click="selectAll"
          >
            {{ t('settings.outputTriggers.scope.selectAll') }}
          </QtermButton>
          <QtermButton
            variant="ghost"
            size="sm"
            type="button"
            class="text-xs"
            :disabled="!hasSelection"
            data-host-selection-clear
            @click="clearSelection"
          >
            {{ clearLabel }}
          </QtermButton>
        </QtermSearchToolbar>

        <ScrollArea class="-mx-[7px] mt-2 h-72" type="hover">
          <div class="flex flex-col gap-2 px-[7px] pb-1">
            <p v-if="showLoading" class="m-0 px-2 py-6 text-center text-xs text-qt-muted">
              {{ t('settings.outputTriggers.scope.loading') }}
            </p>

            <template v-else-if="!hasVisibleOptions">
              <p class="m-0 px-2 py-6 text-center text-xs text-qt-muted">
                {{ searchTerm ? noMatchLabel : emptyHostsLabel }}
              </p>
            </template>

            <template v-else>
              <section v-if="filteredHosts.length > 0" class="flex flex-col gap-px">
                <h4 v-if="groupsVisible" class="m-0 px-2 pb-1 text-xs font-medium text-qt-muted">
                  {{ t('settings.outputTriggers.scope.hosts') }}
                </h4>
                <button
                  v-for="host in filteredHosts"
                  :key="host.id"
                  type="button"
                  class="host-row"
                  :class="{ 'has-address': Boolean(host.address), 'is-selected': isHostSelected(host.id) }"
                  :aria-pressed="isHostSelected(host.id)"
                  :data-host-option="host.id"
                  :title="host.address ? `${host.name} (${host.address})` : host.name"
                  @click="toggleHost(host.id)"
                >
                  <HostIcon :icon="host.icon" :protocol="host.protocol" :size="14" />
                  <span class="host-row-main min-w-0 flex flex-1 flex-col gap-px">
                    <span
                      class="host-name flex items-center gap-1.5 overflow-hidden text-xs text-ellipsis whitespace-nowrap"
                    >
                      {{ host.name }}
                    </span>
                    <span
                      v-if="host.address"
                      class="host-address overflow-hidden text-ellipsis whitespace-nowrap text-xs text-qt-muted"
                    >
                      {{ host.address }}
                    </span>
                  </span>
                  <span class="flex w-4 shrink-0 items-center justify-center text-qt-accent">
                    <Check v-if="isHostSelected(host.id)" :size="14" aria-hidden="true" />
                  </span>
                </button>
              </section>

              <section v-if="groupsVisible && filteredGroups.length > 0" class="flex flex-col gap-px">
                <h4 class="m-0 px-2 pb-1 text-xs font-medium text-qt-muted">
                  {{ t('settings.outputTriggers.scope.groups') }}
                </h4>
                <button
                  v-for="group in filteredGroups"
                  :key="group.id"
                  type="button"
                  class="host-row"
                  :class="{ 'is-selected': isGroupSelected(group.id) }"
                  :aria-pressed="isGroupSelected(group.id)"
                  :data-group-option="group.id"
                  :title="group.name"
                  @click="toggleGroup(group.id)"
                >
                  <Folder :size="14" aria-hidden="true" />
                  <span class="host-row-main min-w-0 flex flex-1 flex-col gap-px">
                    <span
                      class="host-name flex items-center gap-1.5 overflow-hidden text-xs text-ellipsis whitespace-nowrap"
                    >
                      {{ group.name }}
                    </span>
                  </span>
                  <span class="flex w-4 shrink-0 items-center justify-center text-qt-accent">
                    <Check v-if="isGroupSelected(group.id)" :size="14" aria-hidden="true" />
                  </span>
                </button>
              </section>
            </template>
          </div>
        </ScrollArea>
      </div>

      <QtermDialogFooter>
        <span class="mr-auto text-xs text-qt-muted" data-host-selection-summary>
          {{
            hasSelection
              ? t('settings.outputTriggers.scope.selectedCount', { count: selectedCount })
              : t('settings.outputTriggers.scope.all')
          }}
        </span>
        <QtermButton
          variant="outline"
          size="sm"
          type="button"
          class="text-xs"
          data-host-selection-cancel
          @click="close"
        >
          {{ cancelLabel }}
        </QtermButton>
        <QtermButton size="sm" type="button" class="text-xs" data-host-selection-confirm @click="confirm">
          {{ confirmLabel }}
        </QtermButton>
      </QtermDialogFooter>
    </QtermDialogContent>
  </QtermDialog>
</template>
