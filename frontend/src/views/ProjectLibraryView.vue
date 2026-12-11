<template>
  <AppLayout>
    <div class="space-y-4">
      <div class="card p-4">
        <div class="flex flex-wrap items-center gap-3">
          <div class="min-w-0 flex-1">
            <h1 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('projectLibrary.title') }}</h1>
            <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">{{ t('projectLibrary.subtitle') }}</p>
          </div>
          <button class="btn btn-secondary" :disabled="loading" :title="t('projectLibrary.reload')" @click="load">
            <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
          </button>
        </div>
      </div>

      <div
        v-if="error"
        role="alert"
        class="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-600 dark:border-red-500/40 dark:bg-red-500/10 dark:text-red-300"
      >
        {{ error }}
      </div>

      <div v-if="loading && projects.length === 0" class="card p-8 text-center text-sm text-gray-500 dark:text-gray-400">
        {{ t('common.loading') }}
      </div>

      <div v-else-if="!loading && projects.length === 0 && !error" class="card p-8 text-center">
        <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('projectLibrary.empty') }}</p>
      </div>

      <div v-else class="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
        <button
          v-for="project in projects"
          :key="project.id"
          type="button"
          :data-project-item="project.id"
          class="card flex flex-col gap-2 p-4 text-left transition hover:border-primary-300 hover:shadow-sm dark:hover:border-primary-500/40"
          @click="open(project.id)"
        >
          <span class="truncate text-sm font-semibold text-gray-900 dark:text-white" :title="project.name">
            {{ project.name }}
          </span>
          <span class="flex flex-wrap items-center gap-2 text-xs text-gray-500 dark:text-gray-400">
            <span class="rounded-full bg-gray-100 px-2 py-0.5 dark:bg-dark-700">
              {{ t(`projectLibrary.role.${project.role}`) }}
            </span>
            <span class="font-mono">{{ t('projectLibrary.revision', { revision: project.latestRevision }) }}</span>
            <span v-if="project.updatedAt">{{ t('projectLibrary.updatedAt', { time: shortTime(project.updatedAt) }) }}</span>
          </span>
          <span class="mt-1 text-xs font-medium text-primary-600 dark:text-primary-400">{{ t('projectLibrary.open') }}</span>
        </button>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
/**
 * 我的成片库（P2-4 L3-A7）。
 *
 * **只读**：这里没有任何写入口，上传与提交都在工作台插件里。列表来自
 * `GET /v1/projects`（按成员关系过滤，非成员看不到）。
 */
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { listProjects, projectErrorMessage, type CloudProjectItem } from '@/api/projects'

const { t } = useI18n()
const router = useRouter()

const projects = ref<CloudProjectItem[]>([])
const loading = ref(false)
const error = ref('')

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    projects.value = await listProjects()
  } catch (thrown) {
    error.value = `${t('projectLibrary.loadFailed')}: ${projectErrorMessage(thrown, '')}`.replace(/: $/, '')
  } finally {
    loading.value = false
  }
}

function open(id: string): void {
  void router.push(`/projects/${encodeURIComponent(id)}`)
}

/** ISO → `YYYY-MM-DD HH:mm`（本地时区；跨天的"刚刚更新"也算能看懂）。 */
function shortTime(stamp: string): string {
  const parsed = Date.parse(stamp)
  if (Number.isNaN(parsed)) return stamp
  const date = new Date(parsed)
  const pad = (value: number): string => String(value).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

onMounted(() => { void load() })
</script>
