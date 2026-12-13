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

      <!-- 账号额度：独立于项目列表加载，接口失败就整块隐藏，不影响成片库本身。 -->
      <div v-if="usage" class="card p-4" data-project-usage>
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="text-sm font-medium text-gray-900 dark:text-white">
            {{ t('projectLibrary.usage', {
              used: fileBytes(usage.usedBytes),
              limit: fileBytes(usage.limitBytes),
              percent: usagePercent,
            }) }}
          </span>
          <span
            v-if="usageFull"
            data-project-usage-full
            class="text-xs font-medium text-red-600 dark:text-red-400"
          >{{ t('projectLibrary.usageFull') }}</span>
          <span
            v-else-if="usageWarning"
            data-project-usage-warning
            class="text-xs font-medium text-amber-600 dark:text-amber-400"
          >{{ t('projectLibrary.usageWarning') }}</span>
        </div>
        <div class="mt-2 h-2 w-full overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
          <div
            data-project-usage-bar
            class="h-full rounded-full transition-all"
            :class="usageFull ? 'bg-red-500' : usageWarning ? 'bg-amber-500' : 'bg-primary-500'"
            :style="{ width: `${usagePercent}%` }"
          />
        </div>
        <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">{{ t('projectLibrary.usageHint') }}</p>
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
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import {
  fileBytes, getProjectUsage, listProjects, projectErrorMessage,
  type CloudProjectItem, type ProjectMediaUsage,
} from '@/api/projects'

const { t } = useI18n()
const router = useRouter()

const projects = ref<CloudProjectItem[]>([])
const usage = ref<ProjectMediaUsage | null>(null)
const loading = ref(false)
const error = ref('')

/** 百分比只用于展示，阈值也只在前端判断：服务端只回字节数，改提醒线不用发版。 */
const usagePercent = computed(() => {
  if (usage.value === null || usage.value.limitBytes <= 0) return 0
  return Math.min(100, Math.max(0, Math.round(usage.value.usedBytes / usage.value.limitBytes * 100)))
})
const usageWarning = computed(() => usagePercent.value >= 80)
const usageFull = computed(() => usage.value !== null && usage.value.limitBytes > 0
  && usage.value.usedBytes >= usage.value.limitBytes)

async function loadUsage(): Promise<void> {
  try {
    usage.value = await getProjectUsage()
  } catch {
    // 额度是附加信息：失败就整块不显示，绝不能把成片库本身拖成错误态。
    usage.value = null
  }
}

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  await loadUsage()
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
