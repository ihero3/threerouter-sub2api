<template>
  <div class="min-h-screen bg-[#0b0d10] text-[#e8eaed]">
    <header class="flex flex-wrap items-baseline gap-x-4 gap-y-1 border-b border-[#282d35] px-5 py-4">
      <h1 class="text-base font-semibold">
        {{ detail ? `${detail.projectName} / ${detail.timelineName}` : t('review.pageTitle') }}
      </h1>
      <span v-if="detail" class="text-xs text-[#9aa3ad]">
        {{ t('review.shots', { count: detail.targets.length }) }} · {{ timecode(detail.durationMs) }}
      </span>
      <span v-if="detail" class="text-xs text-[#9aa3ad]">
        {{ detail.status === 'ready' ? t('review.statusReady') : t('review.statusPending') }}
      </span>
      <a
        v-if="reviewId"
        :href="notesUrl"
        class="ml-auto text-xs text-[#9aa3ad] underline decoration-[#3b4250] underline-offset-2 hover:text-[#e8eaed]"
      >
        {{ t('review.downloadNotes') }}
      </a>
    </header>

    <div
      v-if="error"
      role="alert"
      class="mx-5 mt-4 rounded-lg border border-red-500/50 bg-red-500/10 px-3 py-2 text-sm text-red-300"
    >
      {{ error }}
    </div>

    <main class="grid gap-4 p-5 lg:grid-cols-[minmax(0,1.55fr)_minmax(320px,1fr)]">
      <section class="overflow-hidden rounded-xl border border-[#282d35] bg-[#15181d]">
        <video
          ref="videoRef"
          controls
          playsinline
          preload="metadata"
          class="aspect-video w-full bg-black"
          :src="detail?.media.proxyUrl"
          @timeupdate="onTimeUpdate"
          @error="onVideoError"
        >
          <track
            v-if="detail?.media.vttUrl"
            kind="subtitles"
            srclang="zh"
            :label="t('review.subtitleTrack')"
            :src="detail.media.vttUrl"
            default
          />
        </video>
        <div class="relative h-[22px] border-t border-[#282d35] bg-[#101318]">
          <button
            v-for="target in detail?.targets ?? []"
            :key="`${target.targetKind}:${target.targetId}`"
            type="button"
            class="absolute bottom-0 top-0 w-px bg-[#282d35] hover:bg-[#2f6fed]"
            :style="{ left: `${Math.min(100, (target.startMs / Math.max(1, detail?.durationMs ?? 1)) * 100)}%` }"
            :title="t('review.seekShot', { index: target.index, time: timecode(target.startMs) })"
            :aria-label="t('review.seekShot', { index: target.index, time: timecode(target.startMs) })"
            @click="seek(target.startMs)"
          />
        </div>
        <div class="flex items-center gap-2.5 border-t border-[#282d35] px-3 py-2 text-xs tabular-nums text-[#9aa3ad]">
          <span>{{ timecode(currentMs) }}</span>
          <span>·</span>
          <span>
            {{ currentTarget
              ? t('review.currentShot', { index: currentTarget.index })
              : t('review.betweenShots') }}
          </span>
        </div>
      </section>

      <aside class="overflow-hidden rounded-xl border border-[#282d35] bg-[#15181d]">
        <div class="border-b border-[#282d35] px-3 py-2.5 text-sm font-semibold">
          {{ t('review.form.title') }}
          <span class="ml-1 font-normal text-[#9aa3ad]">
            {{ notes.length === 0 ? t('review.form.noNotes') : t('review.form.noteCount', { count: notes.length }) }}
          </span>
        </div>
        <form class="flex flex-col gap-2 border-b border-[#282d35] p-3" @submit.prevent="submitNote">
          <label class="flex flex-col gap-1 text-xs text-[#9aa3ad]">
            {{ t('review.form.anchor') }}
            <select
              v-model="anchor"
              class="rounded-lg border border-[#282d35] bg-[#0f1216] px-2.5 py-2 text-sm text-[#e8eaed]"
              @change="anchorTouched = true"
            >
              <option value="timeline:timeline">{{ t('review.wholeTimeline') }}</option>
              <option
                v-for="target in detail?.targets ?? []"
                :key="`${target.targetKind}:${target.targetId}`"
                :value="`${target.targetKind}:${target.targetId}`"
              >
                {{ t('review.shot', { index: target.index }) }}
              </option>
            </select>
          </label>
          <label class="flex flex-col gap-1 text-xs text-[#9aa3ad]">
            {{ t('review.form.author') }}
            <input
              v-model="author"
              maxlength="60"
              :placeholder="t('review.form.authorPlaceholder')"
              class="rounded-lg border border-[#282d35] bg-[#0f1216] px-2.5 py-2 text-sm text-[#e8eaed]"
            />
          </label>
          <label class="flex flex-col gap-1 text-xs text-[#9aa3ad]">
            {{ t('review.form.body') }}
            <textarea
              v-model="body"
              maxlength="2000"
              required
              :placeholder="t('review.form.bodyPlaceholder')"
              class="min-h-[76px] resize-y rounded-lg border border-[#282d35] bg-[#0f1216] px-2.5 py-2 text-sm text-[#e8eaed]"
            />
          </label>
          <div class="flex gap-2">
            <button
              type="submit"
              :disabled="submitting || !detail"
              class="rounded-lg bg-[#2f6fed] px-3.5 py-2 text-sm font-semibold text-white disabled:opacity-50"
            >
              {{ submitting ? t('review.form.submitting') : t('review.form.submit') }}
            </button>
            <button
              type="button"
              :disabled="refreshing"
              class="rounded-lg border border-[#282d35] px-3.5 py-2 text-sm text-[#9aa3ad] disabled:opacity-50"
              @click="reloadNotes"
            >
              {{ t('review.form.refresh') }}
            </button>
          </div>
        </form>

        <div class="flex max-h-[56vh] flex-col gap-2.5 overflow-auto p-3">
          <p v-if="sortedNotes.length === 0" class="text-xs text-[#9aa3ad]">
            {{ t('review.form.noNotesHint') }}
          </p>
          <article
            v-for="note in sortedNotes"
            :key="note.id"
            class="rounded-lg border border-[#282d35] p-2.5"
            :class="{ 'opacity-60': note.resolved }"
          >
            <div class="mb-1.5 flex flex-wrap items-center gap-2 text-xs text-[#9aa3ad]">
              <a
                v-if="note.atMs !== undefined"
                href="#"
                class="text-[#2f6fed] no-underline tabular-nums"
                @click.prevent="seek(note.atMs ?? 0, true)"
              >
                {{ timecode(note.atMs) }}
              </a>
              <span>{{ noteWhere(note) }}</span>
              <span>{{ note.author }}</span>
              <span v-if="note.resolved" class="rounded-full bg-emerald-500/15 px-1.5 text-emerald-400">
                {{ t('review.form.resolved') }}
              </span>
            </div>
            <div class="whitespace-pre-wrap break-words text-sm">{{ note.body }}</div>
          </article>
        </div>
      </aside>
    </main>

    <footer class="px-5 pb-5 text-xs text-[#9aa3ad]">{{ t('review.footer') }}</footer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { getReview, listReviewNotes, notesDownloadUrl, postReviewNote, reviewErrorMessage } from '@/api/review'
import type { ReviewNote } from '@/api/review'

const { t } = useI18n()
const route = useRoute()
const reviewId = computed(() => String(route.params.id ?? ''))

const detail = ref<Awaited<ReturnType<typeof getReview>> | null>(null)
const notes = ref<ReviewNote[]>([])
const currentMs = ref(0)
const anchor = ref('timeline:timeline')
const anchorTouched = ref(false)
const author = ref('')
const body = ref('')
const error = ref('')
const submitting = ref(false)
const refreshing = ref(false)
const mediaRetried = ref(false)
const videoRef = ref<HTMLVideoElement | null>(null)

const notesUrl = computed(() => notesDownloadUrl(reviewId.value))
const sortedNotes = computed(() =>
  [...notes.value].sort((a, b) => (a.atMs ?? 0) - (b.atMs ?? 0))
)
const currentTarget = computed(() => {
  const targets = detail.value?.targets ?? []
  let hit: (typeof targets)[number] | undefined
  for (const target of targets) {
    if (currentMs.value >= target.startMs && currentMs.value <= target.endMs) hit = target
  }
  return hit
})

function timecode(ms: number): string {
  const safe = Math.max(0, Number(ms) || 0)
  const minutes = Math.floor(safe / 60000)
  const seconds = ((safe % 60000) / 1000).toFixed(1).padStart(4, '0')
  return `${minutes}:${seconds}`
}

function noteWhere(note: ReviewNote): string {
  if (note.targetKind === 'timeline') return t('review.wholeTimeline')
  const target = detail.value?.targets.find(
    (item) => item.targetKind === note.targetKind && item.targetId === note.targetId
  )
  return target ? t('review.shot', { index: target.index }) : t('review.shotDeleted')
}

function seek(ms: number, pause = false): void {
  if (!videoRef.value) return
  videoRef.value.currentTime = ms / 1000
  if (pause) videoRef.value.pause()
}

function onTimeUpdate(): void {
  currentMs.value = (videoRef.value?.currentTime ?? 0) * 1000
}

// 锚点默认跟随播放头；用户手动选过之后不再抢他的选择。
watch(currentTarget, (hit) => {
  if (anchorTouched.value) return
  anchor.value = hit ? `${hit.targetKind}:${hit.targetId}` : 'timeline:timeline'
})

async function loadDetail(): Promise<void> {
  error.value = ''
  try {
    detail.value = await getReview(reviewId.value)
    notes.value = detail.value.notes ?? []
  } catch (err) {
    error.value = reviewErrorMessage(err, t('review.loadFailed'))
  }
}

// 长挂页面时 presigned 地址会过期：403 后重拉一次详情换新地址，不静默循环。
function onVideoError(): void {
  if (!mediaRetried.value && reviewId.value) {
    mediaRetried.value = true
    void loadDetail()
    return
  }
  error.value = t('review.videoFailed')
}

async function submitNote(): Promise<void> {
  const text = body.value.trim()
  if (!text) {
    error.value = t('review.form.emptyBody')
    return
  }
  const [kind, targetId] = anchor.value.split(':')
  const hit = currentTarget.value
  const atMs =
    kind !== 'timeline' && hit && hit.targetKind === kind && hit.targetId === targetId
      ? Math.round((videoRef.value?.currentTime ?? 0) * 1000)
      : undefined
  submitting.value = true
  error.value = ''
  try {
    const note = await postReviewNote(reviewId.value, {
      targetKind: kind,
      targetId,
      ...(atMs === undefined ? {} : { atMs }),
      author: author.value.trim(),
      body: text,
    })
    notes.value = [...notes.value, note]
    body.value = ''
  } catch (err) {
    error.value = reviewErrorMessage(err, t('review.form.submitFailed'))
  } finally {
    submitting.value = false
  }
}

async function reloadNotes(): Promise<void> {
  refreshing.value = true
  error.value = ''
  try {
    notes.value = await listReviewNotes(reviewId.value)
  } catch (err) {
    error.value = reviewErrorMessage(err, t('review.form.refreshFailed'))
  } finally {
    refreshing.value = false
  }
}

onMounted(() => {
  void loadDetail()
})
</script>
