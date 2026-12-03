<script setup>
import {ref, inject, onMounted, onUnmounted, computed} from 'vue'
import { useI18n } from 'vue-i18n'
const events = inject('events')
import Loader from '@/components/ui/Loader.vue'
import Btn from '@/components/ui/Btn.vue'
import Icon from '@/components/ui/Icon.vue'
import TextField from '@/components/ui/TextField.vue'
import { createBusyPoller } from './backup-helpers.js'

const { t, locale } = useI18n()
const toast = inject('toast')

const props = defineProps({
  server: { type: Object, required: true }
})

const backups = ref(null)
const backupName = ref("")
const busy = ref(false)
const loading = ref(false)
const sortedBackups = computed(() => backups.value.slice().sort((a, b) => b.createdAt.localeCompare(a.createdAt)));

let busyPoller = null

onMounted(async () => {
  await loadBackups()
  // a backup or restore may already be running when the tab opens
  watchBusyUntilIdle()
})

onUnmounted(() => {
  if (busyPoller) busyPoller.stop()
})

async function loadBackups() {
  try {
    backups.value = await props.server.getBackups()
  } catch {
    // keep the last known list, the API error handler already reported it
  }
}

// watches the daemon's backup and restore state until it is idle again; the
// panel returns from create and restore before the daemon finished the work,
// so the request window alone would re-enable the buttons far too early
function watchBusyUntilIdle() {
  if (busyPoller) busyPoller.stop()
  busyPoller = createBusyPoller(props.server, {
    onBusy: (state) => { busy.value = state }
  })
  busyPoller.start()
}

function isBusy() {
  return busy.value
}

function isLoading() {
  return !Array.isArray(backups.value) || loading.value
}

async function save() {
  busy.value = true
  try {
    await props.server.createBackup(backupName.value)
    toast.success(t('backup.BackupStarted'))
    await loadBackups()
    watchBusyUntilIdle()
  } catch {
    // the API client already surfaced the failure through its error handler
    busy.value = false
  }
}

/*
const numFormat = new Intl.NumberFormat('en-US', { maximumFractionDigits: 2 })
function formatFileSize(size) {
  if (!size) return '0 B'
  if (size < Math.pow(2, 10)) return numFormat.format(size) + ' B'
  if (size < Math.pow(2, 20)) return numFormat.format(size / Math.pow(2, 10)) + ' KiB'
  if (size < Math.pow(2, 30)) return numFormat.format(size / Math.pow(2, 20)) + ' MiB'
  if (size < Math.pow(2, 40)) return numFormat.format(size / Math.pow(2, 30)) + ' GiB'
  return numFormat.format(size / Math.pow(2, 40)) + ' TiB'
}
*/

function promptRestore(file){
  events.emit(
      'confirm',
      {
        title: t('backup.RestorePrompt'),
        body: t('backup.RestorePromptBody'),
      },
      {
        text: t('backup.Restore'),
        icon: 'remove',
        action: () => {
          restore(file)
        }
      },
      {
        color: 'neutral'
      }
    )
}

async function restore(file) {
  busy.value = true
  try {
    loading.value = true
    await props.server.restoreBackup(file.id);
    toast.success(t('backup.RestoreStarted'))
    watchBusyUntilIdle()
  } catch {
    // the API client already surfaced the failure through its error handler
    busy.value = false
  }
  finally {
    loading.value = false
  }
}

function promptDelete(file){
  events.emit(
      'confirm',
      {
        title: t('backup.DeletePrompt'),
        body: t('backup.DeletePromptBody'),
      },
      {
        text: t('backup.Delete'),
        icon: 'restore',
        color: 'error',
        action: () => {
          deleteBackup(file)
        }
      },
      {
        color: 'primary'
      }
    )
}

async function deleteBackup(file) {
  try {
    loading.value = true
    await props.server.deleteBackup(file.id);
    toast.success(t('backup.Deleted'))
    await loadBackups()
  }
  catch {
    // the API client already surfaced the failure through its error handler
  }
  finally {
    loading.value = false
  }
}

const intl = new Intl.DateTimeFormat(
  [locale.value.replace('_', '-'), 'en'],
  { day: '2-digit', month: '2-digit', year: 'numeric', hour: 'numeric', minute: 'numeric', second: 'numeric' }
)

function guardDownload(e) {
  // an anchor cannot be disabled natively, so block navigation while the
  // daemon is writing an archive, because that download would be truncated
  if (busy.value) e.preventDefault()
}

</script>

<template>
  <div class="backup-manager">
    <h2 v-text="t('backup.Backup')" />
    <div v-if="server.hasScope('server.backup.create')">
      <text-field v-model="backupName" :label="t('backup.Name')" />
      <btn color="primary" :disabled="isBusy() || isLoading()" @click="save()">
        <icon v-if="!isBusy()" name="plus" />
        <icon v-else name="loading" spin /> {{ t('backup.Create') }}
      </btn>
    </div>

    <div class="group-header">
      <div class="title">
        <h3 v-text="t('backup.BackupsHeader')" />
      </div>
    </div>
    <div class="backup-list">
      <loader v-if="isLoading()" />
      <!-- eslint-disable-next-line vue/no-template-shadow -->
      <div v-for="backup in sortedBackups" v-else :key="backup.id" tabindex="0" class="backup">
        <icon class="file-icon" name="file" />
        <div class="details">
          <div class="name">{{ backup.name }} ({{ intl.format(new Date(backup.createdAt)) }})</div>
          <!--<div class="size">{{ formatFileSize(backup.fileSize) }}</div> -->
        </div>
        <btn
          v-if="server.hasScope('server.backup.restore')"
          tabindex="-1"
          variant="icon"
          :tooltip="t('backup.Restore')"
          :disabled="isBusy() || isLoading()"
          @click.stop="promptRestore(backup)"
        >
          <icon name="restore" />
        </btn>
        <a
          tabindex="-1"
          class="dl-link"
          :href="isBusy() ? undefined : props.server.getBackupUrl(backup.id)"
          :aria-disabled="isBusy() || undefined"
          target="_blank"
          rel="noopener"
          @click="guardDownload"
        >
          <btn tabindex="-1" variant="icon" :tooltip="t('backup.Download')" :disabled="isBusy()">
            <icon name="download" />
          </btn>
        </a>
        <btn
          v-if="server.hasScope('server.backup.delete')"
          tabindex="-1"
          variant="icon"
          :tooltip="t('backup.Delete')"
          :disabled="isBusy() || isLoading()"
          @click.stop="promptDelete(backup)"
        >
          <icon name="remove" />
        </btn>
      </div>
    </div>
  </div>
</template>
