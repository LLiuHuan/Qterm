<script setup lang="ts">
import { ref, watch } from 'vue'
import { DatabaseBackup, HardDrive, RefreshCw } from '@lucide/vue'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/common/control-primitives'
import { useI18n } from '@/locales'
import BackupSettingsPanel from './BackupSettingsPanel.vue'
import SyncSettingsPanel from './SyncSettingsPanel.vue'

const { t } = useI18n()
const sections = [
  { value: 'storage', label: 'settings.backup.config.title', icon: HardDrive },
  { value: 'backup', label: 'settings.backup.status.title', icon: DatabaseBackup },
  { value: 'sync', label: 'settings.sync.status.title', icon: RefreshCw },
] as const
const activeTab = ref<'storage' | 'backup' | 'sync'>('storage')
const panel = ref<HTMLElement | null>(null)
const defaultDeviceName = ref<string | null>(null)
const storageRevision = ref(0)

function selectTab(value: string | number): void {
  if (value !== 'storage' && value !== 'backup' && value !== 'sync') return
  activeTab.value = value
}

function loadStorage(deviceName: string): void {
  defaultDeviceName.value = deviceName
}

function saveStorage(deviceName: string): void {
  defaultDeviceName.value = deviceName
  storageRevision.value += 1
}

function refreshSyncAfterReset(): void {
  storageRevision.value += 1
}

watch(activeTab, () => {
  const viewport = panel.value?.closest<HTMLElement>('[data-slot="scroll-area-viewport"]')
  if (viewport) viewport.scrollTop = 0
})
</script>

<template>
  <div ref="panel" class="@container min-w-0" data-settings-backup-sync>
    <Tabs :model-value="activeTab" class="min-w-0 flex-col gap-4" @update:model-value="selectTab">
      <TabsList
        class="sticky top-0 z-10 grid h-auto! w-full grid-cols-3 items-stretch gap-1 rounded-xl border border-qt-border bg-qt-panel p-1"
        :aria-label="t('settings.category.backup')"
      >
        <TabsTrigger
          v-for="section in sections"
          :key="section.value"
          :value="section.value"
          class="h-auto min-h-8 min-w-0 gap-1.5 whitespace-normal px-2 py-1.5 data-[state=active]:bg-qt-accent! data-[state=active]:text-qt-accent-text!"
        >
          <component :is="section.icon" class="hidden size-4 @sm:block" aria-hidden="true" />
          {{ t(section.label) }}
        </TabsTrigger>
      </TabsList>

      <BackupSettingsPanel
        v-show="activeTab !== 'sync'"
        :section="activeTab"
        @storage-loaded="loadStorage"
        @storage-saved="saveStorage"
        @show-section="selectTab"
        @sync-reset="refreshSyncAfterReset"
      />
      <TabsContent value="sync" force-mount class="mt-0 min-w-0 data-[state=inactive]:hidden">
        <SyncSettingsPanel :default-device-name="defaultDeviceName" :storage-revision="storageRevision" />
      </TabsContent>
    </Tabs>
  </div>
</template>
