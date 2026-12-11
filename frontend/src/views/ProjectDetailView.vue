<template>
  <AppLayout>
    <div class="space-y-4">
      <div class="card p-4">
        <div class="flex flex-wrap items-center gap-3">
          <button class="btn btn-secondary" @click="goBack">
            {{ t('projectLibrary.detail.back') }}
          </button>
          <div class="min-w-0 flex-1">
            <h1 class="truncate text-base font-semibold text-gray-900 dark:text-white" :title="titleText">
              {{ titleText }}
            </h1>
            <p v-if="snapshot" class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              <span class="font-mono">{{ t('projectLibrary.revision', { revision: snapshot.revision }) }}</span>
              <template v-if="snapshotTime">
                <span class="mx-1">·</span>
                <span>{{ t('projectLibrary.updatedAt', { time: snapshotTime }) }}</span>
              </template>
              <span v-if="snapshot.accountName" class="mx-1">·</span>
              <span v-if="snapshot.accountName">{{ snapshot.accountName }}</span>
            </p>
          </div>
        </div>
      </div>

      <!-- 只读提示：这条最容易忘，所以放在最上面而不是页脚。 -->
      <div class="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-700 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-300">
        {{ t('projectLibrary.detail.readOnly') }}
      </div>

      <div
        v-if="error"
        role="alert"
        class="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-600 dark:border-red-500/40 dark:bg-red-500/10 dark:text-red-300"
      >
        {{ error }}
      </div>

      <div v-if="loading && snapshot === null" class="card p-8 text-center text-sm text-gray-500 dark:text-gray-400">
        {{ t('common.loading') }}
      </div>

      <div v-else class="grid gap-4 lg:grid-cols-[minmax(0,1.6fr)_minmax(300px,1fr)]">
        <section class="space-y-4">
          <div class="card overflow-hidden">
            <video
              v-if="currentMedia?.url"
              ref="videoRef"
              controls
              playsinline
              preload="metadata"
              class="aspect-video w-full bg-black"
              :src="currentMedia.url"
            />
            <div v-else class="flex aspect-video w-full flex-col items-center justify-center gap-2 bg-gray-50 px-6 text-center dark:bg-dark-800">
              <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('projectLibrary.detail.noMedia') }}</p>
              <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('projectLibrary.detail.noMediaHint') }}</p>
            </div>
            <div v-if="currentMedia" class="flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-gray-200 px-3 py-2 text-xs text-gray-500 dark:border-dark-700 dark:text-gray-400">
              <span class="truncate font-medium text-gray-700 dark:text-gray-200" :title="currentMedia.fileName">
                {{ currentMedia.fileName }}
              </span>
              <span>{{ fileBytes(currentMedia.bytes) }}</span>
              <span class="font-mono">{{ t('projectLibrary.detail.version', { revision: currentMedia.revision }) }}</span>
              <span
                v-if="mediaSpecText(currentMedia) !== ''"
                class="font-mono"
                data-project-media-spec
              >{{ mediaSpecText(currentMedia) }}</span>
              <span>
                {{ t('projectLibrary.detail.uploadedAt', {
                  time: shortTime(currentMedia.createdAt),
                  name: currentMedia.accountName || '—',
                }) }}
              </span>
            </div>
          </div>

          <div class="card p-4">
            <h2 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('projectLibrary.detail.mediaTitle') }}</h2>
            <div v-if="media.length === 0" class="mt-2 text-xs text-gray-500 dark:text-gray-400">
              {{ t('projectLibrary.detail.noMedia') }}
            </div>
            <ul v-else class="mt-2 divide-y divide-gray-100 dark:divide-dark-700">
              <li v-for="item in media" :key="item.id">
                <button
                  type="button"
                  :data-project-media="item.id"
                  :class="[
                    'flex w-full flex-wrap items-center gap-2 py-2 text-left text-xs',
                    item.id === currentMedia?.id ? 'text-primary-600 dark:text-primary-400' : 'text-gray-700 hover:text-gray-900 dark:text-gray-300 dark:hover:text-white',
                  ]"
                  @click="selectMedia(item)"
                >
                  <span class="truncate" :title="item.fileName">{{ item.fileName }}</span>
                  <span class="text-gray-400 dark:text-gray-500">{{ fileBytes(item.bytes) }}</span>
                  <span class="font-mono text-gray-400 dark:text-gray-500">{{ t('projectLibrary.revision', { revision: item.revision }) }}</span>
                </button>
              </li>
            </ul>
          </div>

          <div class="card p-4">
            <h2 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('projectLibrary.detail.revisionsTitle') }}</h2>
            <div v-if="revisions.length === 0" class="mt-2 text-xs text-gray-500 dark:text-gray-400">
              {{ t('projectLibrary.detail.revisionsEmpty') }}
            </div>
            <ul v-else class="mt-2 divide-y divide-gray-100 text-xs dark:divide-dark-700">
              <li v-for="item in revisions" :key="item.revision" class="flex flex-wrap items-center gap-2 py-2">
                <span class="font-mono text-gray-900 dark:text-white">v{{ item.revision }}</span>
                <span class="text-gray-500 dark:text-gray-400">{{ summaryCountsText(item.summary) }}</span>
                <span class="ml-auto text-gray-400 dark:text-gray-500">{{ shortTime(item.createdAt) }}</span>
              </li>
            </ul>
          </div>
        </section>

        <aside class="space-y-4">
          <div class="card p-4">
            <h2 class="text-sm font-semibold text-gray-900 dark:text-white">{{ t('projectLibrary.detail.structureTitle') }}</h2>
            <p v-if="structureError" class="mt-2 text-xs text-amber-600 dark:text-amber-400">{{ structureError }}</p>
            <template v-else>
              <p class="mt-2 text-xs text-gray-500 dark:text-gray-400">{{ structureCounts }}</p>
              <p v-if="structure.timelines.length === 0" class="mt-2 text-xs text-gray-400 dark:text-gray-500">
                {{ t('projectLibrary.detail.revisionsEmpty') }}
              </p>
              <ul v-else class="mt-2 space-y-2">
                <li
                  v-for="timeline in structure.timelines"
                  :key="timeline.id"
                  class="rounded-lg border border-gray-100 px-3 py-2 dark:border-dark-700"
                >
                  <div class="flex items-center gap-2 text-xs">
                    <span class="truncate font-medium text-gray-800 dark:text-gray-100" :title="timeline.name">{{ timeline.name }}</span>
                    <span class="ml-auto shrink-0 text-gray-400 dark:text-gray-500">{{ t('projectLibrary.detail.clips', { count: timeline.clips.length }) }}</span>
                  </div>
                  <div class="mt-1 font-mono text-[11px] text-gray-400 dark:text-gray-500">{{ timecode(timeline.durationMs) }}</div>
                </li>
              </ul>
            </template>
          </div>
        </aside>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
/**
 * 成片库详情（P2-4 L3-A7）：播放器 + 版本历史 + 项目结构（只读）。
 *
 * 三份数据各自加载：成片挂了不该把版本历史也弄空，反过来同理。
 * `syncJson` 是插件写的**展示素材**，解析失败只提示一句，不当成页面级错误。
 * 这里没有任何写接口调用——单一真源仍然在工作台插件那一侧。
 */
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import {
  fileBytes, getProjectSnapshot, listProjectMedia, listProjectRevisions, mediaSpecText,
  projectErrorMessage, timecode,
  type CloudProjectMediaItem, type CloudProjectRevisionItem, type CloudProjectSnapshot, type ProjectSummary,
} from '@/api/projects'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const projectId = computed(() => String(route.params.id ?? ''))
const snapshot = ref<CloudProjectSnapshot | null>(null)
const revisions = ref<CloudProjectRevisionItem[]>([])
const media = ref<CloudProjectMediaItem[]>([])
const currentMedia = ref<CloudProjectMediaItem | null>(null)
const loading = ref(false)
const error = ref('')
const structureError = ref('')

const titleText = computed(() => snapshot.value?.summary?.projectName
  || parsedProjectName.value
  || projectId.value)

/** 从 syncJson 里读项目名（summary 缺失时的兜底；解析失败就退回 id）。 */
const parsedProjectName = computed<string>(() => {
  const parsed = syncJsonValue.value
  const project = parsed?.project as { name?: unknown } | undefined
  return typeof project?.name === 'string' ? project.name : ''
})

/** syncJson 解析结果；`null` = 拿不到或不是合法 JSON（不是错误，只是没得展示）。 */
const syncJsonValue = computed<Record<string, unknown> | null>(() => {
  const raw = snapshot.value?.syncJson
  if (!raw) return null
  try {
    const parsed = JSON.parse(raw) as unknown
    return typeof parsed === 'object' && parsed !== null ? parsed as Record<string, unknown> : null
  } catch {
    return null
  }
})

interface StructureTimeline { id: string; name: string; durationMs: number; clips: unknown[] }

/** 结构清单：只认数组里带 id 的条目，缺字段给空值（旧版本 syncJson 也照样能看）。 */
const structure = computed<{ assets: number; workflows: number; timelines: StructureTimeline[] }>(() => {
  const value = syncJsonValue.value
  const arrays = (key: string): unknown[] => Array.isArray(value?.[key]) ? value[key] as unknown[] : []
  return {
    assets: arrays('assets').length,
    workflows: arrays('workflows').length,
    timelines: arrays('timelines').map((raw, index) => {
      const item = (raw ?? {}) as Record<string, unknown>
      return {
        id: typeof item.id === 'string' ? item.id : `timeline-${index}`,
        name: typeof item.name === 'string' ? item.name : `#${index + 1}`,
        durationMs: typeof item.durationMs === 'number' ? item.durationMs : 0,
        clips: Array.isArray(item.clips) ? item.clips as unknown[] : [],
      }
    }),
  }
})

const structureCounts = computed(() => {
  const summary = snapshot.value?.summary
  const counts = t('projectLibrary.detail.counts', {
    assets: summary?.assets ?? structure.value.assets,
    timelines: summary?.timelines ?? structure.value.timelines.length,
    workflows: summary?.workflows ?? structure.value.workflows,
  })
  const duration = summary?.totalDurationMs
  const parts = [counts]
  if (typeof duration === 'number' && duration > 0) parts.push(t('projectLibrary.detail.totalDuration', { time: timecode(duration) }))
  if (typeof summary?.missing === 'number' && summary.missing > 0) parts.push(t('projectLibrary.detail.missing', { count: summary.missing }))
  return parts.join(' · ')
})

function summaryCountsText(summary: ProjectSummary | null): string {
  return t('projectLibrary.detail.counts', {
    assets: summary?.assets ?? 0,
    timelines: summary?.timelines ?? 0,
    workflows: summary?.workflows ?? 0,
  })
}

function shortTime(stamp: string): string {
  const parsed = Date.parse(stamp)
  // 项目还没有任何提交时后端回的是 Go 零值时间，格式化出来是 "1-01-01 08:05"，
  // 比空字符串更像 bug，所以这里当没时间处理。
  if (Number.isNaN(parsed) || new Date(parsed).getFullYear() < 1970) return ''
  const date = new Date(parsed)
  const pad = (value: number): string => String(value).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

const snapshotTime = computed(() => shortTime(snapshot.value?.createdAt ?? ''))

function selectMedia(item: CloudProjectMediaItem): void {
  currentMedia.value = item
}

function goBack(): void {
  void router.push('/projects')
}

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  structureError.value = ''
  const [snapshotResult, revisionsResult, mediaResult] = await Promise.allSettled([
    getProjectSnapshot(projectId.value),
    listProjectRevisions(projectId.value),
    listProjectMedia(projectId.value),
  ])

  if (snapshotResult.status === 'fulfilled') {
    snapshot.value = snapshotResult.value
    if (syncJsonValue.value === null && snapshotResult.value.syncJson !== '') {
      structureError.value = t('projectLibrary.detail.structureMissing')
    }
  } else {
    error.value = `${t('projectLibrary.detail.loadFailed')}: ${projectErrorMessage(snapshotResult.reason, t('projectLibrary.detail.notFound'))}`
  }
  if (revisionsResult.status === 'fulfilled') revisions.value = revisionsResult.value
  if (mediaResult.status === 'fulfilled') {
    media.value = mediaResult.value
    // 默认播最新一条（服务端按 created_at DESC 返回，别在客户端再排一次）
    if (currentMedia.value === null && media.value.length > 0) currentMedia.value = media.value[0] ?? null
  }
  loading.value = false
}

onMounted(() => { void load() })
</script>
