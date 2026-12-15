<template>
  <div class="tv" :data-theme="pageTheme">
    <div class="scroll-progress" :style="{ transform: `scaleX(${progress / 100})` }"></div>

    <nav class="nav" :class="{ solid: navScrolled }">
      <div class="wrap nav-inner">
        <a class="brand" href="#top" :aria-label="siteName + ' Home'">
          <img class="brand-logo" :src="siteLogo || '/logo.webp'" :alt="siteName + ' Logo'" />
          <span class="brand-text"><b>{{ siteName }}</b><small>AI VIDEO PRODUCTION</small></span>
        </a>
        <div class="nav-links">
          <a href="#why">为什么</a>
          <a href="#pipeline">生产链路</a>
          <a href="#modes">四个模式</a>
          <a href="#caps">核心机制</a>
          <a href="#faq">常见问题</a>
        </div>
        <div class="nav-actions">
          <LocaleSwitcher v-if="showLanguageSwitcher" class="nav-locale" />
          <router-link :to="dashboardPath" class="nav-login">{{ isAuthenticated ? '控制台' : '登录' }}</router-link>
          <button
            class="theme-toggle"
            type="button"
            :aria-label="pageTheme === 'dark' ? '切换到浅色模式' : '切换到深色模式'"
            :title="pageTheme === 'dark' ? '切换到浅色模式' : '切换到深色模式'"
            @click="toggleTheme"
          >
            <svg class="ico-sun" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41" /></svg>
            <svg class="ico-moon" viewBox="0 0 24 24" aria-hidden="true"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z" /></svg>
          </button>
          <router-link class="nav-cta" to="/login">开始测试 <span aria-hidden="true">→</span></router-link>
        </div>
      </div>
    </nav>

    <main id="top">
      <!-- HERO：全屏动态影像 -->
      <section class="hero">
        <div class="hero-media" aria-hidden="true">
          <video src="/media/site-b/clip-01.mp4" poster="/media/site-b/poster-01.jpg" autoplay muted loop playsinline preload="auto"></video>
          <div class="hero-grain"></div>
          <div class="hero-fade"></div>
        </div>
        <div class="hero-grid-lines" aria-hidden="true"></div>
        <div class="wrap hero-inner">
          <div class="hero-copy">
            <p class="hero-eyebrow"><i class="live"></i>AI-NATIVE MEDIA PRODUCTION SYSTEM</p>
            <h1 class="hero-title">让每个团队拥有自己的 <span class="grad">AI 制片厂</span></h1>
            <p class="hero-sub">从一句剧本，到一部可交付的短剧。剧本 · 分镜 · 生成 · 配音 · 剪辑 · 成片，一个工作台完成。不是又一个生成器，是生成器之上的 AI 生产系统。</p>
            <div class="hero-actions">
              <router-link class="btn btn-solid" to="/login">开始测试 <span aria-hidden="true">→</span></router-link>
              <a class="btn btn-line" href="#pipeline">看一遍完整链路</a>
            </div>
            <ul class="hero-facts">
              <li><b>4</b><span>家模型服务商</span></li>
              <li><b>6</b><span>步到成片</span></li>
              <li><b>0</b><span>配置上手</span></li>
              <li><b>本地</b><span>素材优先留存</span></li>
            </ul>
          </div>

          <div class="hero-reel">
            <div class="reel-card">
              <img src="/media/site-b/still-01.jpg" alt="《霓虹雨夜》第 1 镜生成画面：雨夜霓虹街口，角色撑黑伞回头" width="1000" height="1333" fetchpriority="high" />
              <span class="reel-scrim"></span>
              <div class="reel-top">
                <span class="reel-badge"><i></i>SAMPLE OUTPUT</span>
                <span class="reel-ep">EP.01 · 霓虹雨夜</span>
              </div>
              <a class="reel-play" href="#output" aria-label="观看同一条分镜生成的视频">
                <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M8 5.5v13l10.5-6.5z" /></svg>
              </a>
              <div class="reel-caption">
                <div><b>第 1 镜 · 定妆级画面</b><span>同一个角色，跨 10 集不穿帮</span></div>
                <span class="reel-spec">1152×1536</span>
              </div>
            </div>
            <div class="reel-chip reel-chip-a">
              <i></i>
              <div><b>角色一致性</b><small>跨集复用 · 不重抽卡</small></div>
            </div>
            <div class="reel-chip reel-chip-b">
              <b>6 步</b><small>剧本 → 成片</small>
            </div>
          </div>
        </div>
      </section>

      <!-- 产品舞台 -->
      <section class="showcase">
        <div class="wrap">
          <div class="showcase-frame">
            <div class="showcase-bar">
              <span class="dots"><i></i><i></i><i></i></span>
              <span class="path">三视创作 / 霓虹雨夜 / 第 1 集 / 剧本工作台</span>
              <span class="rec"><i></i>REC</span>
            </div>
            <img
              src="/media/site-b/shot-script1.jpg"
              alt="三视创作工作台：剧本生成页，左侧为分段与分镜提示词、引用资源与模型选择，右侧为预览面板，显示第 1 镜的实际生成结果"
              width="1760"
              height="1280"
              loading="eager"
            />
            <div class="showcase-tag"><b>一屏完成</b><span>写剧本 · 拆分镜 · 出图出片 · 时间轴精剪</span></div>
          </div>
          <div class="promo-slot"><PromoBanner /></div>
        </div>
      </section>

      <!-- 流动字幕 -->
      <div class="ticker" aria-hidden="true">
        <div class="ticker-track">
          <span>剧本结构化</span><i>◆</i><span>分段 · 分镜</span><i>◆</i><span>角色一致性</span><i>◆</i><span>多模型路由</span><i>◆</i><span>逐镜生成</span><i>◆</i><span>三轨剪辑</span><i>◆</i><span>字幕与配音</span><i>◆</i><span>一键成片</span><i>◆</i>
          <span>剧本结构化</span><i>◆</i><span>分段 · 分镜</span><i>◆</i><span>角色一致性</span><i>◆</i><span>多模型路由</span><i>◆</i><span>逐镜生成</span><i>◆</i><span>三轨剪辑</span><i>◆</i><span>字幕与配音</span><i>◆</i><span>一键成片</span><i>◆</i>
        </div>
      </div>

      <!-- WHY -->
      <section id="why" class="sec">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">THE BREAK / 01</p>
            <h2>一条 3 分钟短剧，传统要跨 <em>7 个工具</em></h2>
            <p>每一次跨工具，都是一次重新描述、重新抽卡、重新对账。</p>
          </header>
          <div class="why-list">
            <div v-for="card in whyCards" :key="card.k" class="why-item">
              <span class="why-idx">{{ card.k.split(' / ')[0] }}</span>
              <div class="why-copy">
                <h3>{{ card.title }}</h3>
                <p>{{ card.desc }}</p>
              </div>
              <span class="why-tag">{{ card.k.split(' / ')[1] }}</span>
            </div>
          </div>
          <blockquote class="why-quote">
            工具越碎，返工越多。
            <small>真正被浪费的不是生成次数，是「让同一个人、同一个场景、同一套风格保持一致」的协作成本。</small>
          </blockquote>
        </div>
      </section>

      <!-- PIPELINE -->
      <section id="pipeline" class="sec pipeline">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">THE SOLUTION / 03</p>
            <h2>AI 制片厂：一条从剧本到成片的产线</h2>
            <p>不是把工具做得更多，而是把链路收得更短。一个事实源、实体隔离、模型可插拔——每一步都写回同一个项目。</p>
          </header>
          <ol class="flow">
            <li v-for="step in pipeSteps" :key="step.n" class="flow-step">
              <span class="flow-dot"></span>
              <em>{{ step.n }}</em>
              <h3>{{ step.title }}</h3>
              <p>{{ step.desc }}</p>
            </li>
          </ol>
          <div class="flow-caps">
            <div v-for="cap in pipeCaps" :key="cap.n" class="flow-cap">
              <span class="kicker">{{ cap.n }}</span>
              <h4>{{ cap.title }}</h4>
              <p>{{ cap.desc }}</p>
            </div>
          </div>
        </div>
      </section>
      <!-- REAL OUTPUT -->
      <section id="output" class="sec out">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">REAL OUTPUT / 02</p>
            <h2>从「抽卡」，到「可复现的镜头生产」</h2>
            <p>目标：同一个角色，跨 10 集不穿帮。下面两张图来自同一个项目：《霓虹雨夜》第 1 集。左图是第 1 镜生成的定妆级画面，右图是同一条分镜生成的 5 秒视频。定妆照、场景图、道具图一次沉淀，多集复用。</p>
          </header>
          <div class="out-grid">
            <figure class="out-still">
              <img src="/media/site-b/still-01.jpg" alt="第 1 镜生成画面：雨夜霓虹街口，角色撑黑伞回头" width="1000" height="1333" loading="lazy" />
              <figcaption><b>静帧</b><span>1152×1536 · 图生图</span></figcaption>
            </figure>
            <figure class="out-clip">
              <video src="/media/site-b/clip-01.mp4" poster="/media/site-b/poster-01.jpg" controls playsinline preload="metadata"></video>
              <figcaption><b>同一条分镜的视频</b><span>768×1024 · 5.2 秒 · 图生视频</span></figcaption>
            </figure>
            <div class="out-note">
              <span class="kicker">PROJECT ASSETS</span>
              <p>角色「小雨」+ 场景「雨夜霓虹街口」+ 道具「黑伞」——引用只存 ID，断链可显示、可修复。单镜可按镜头重生成，不影响其他镜头。</p>
            </div>
          </div>
        </div>
      </section>


      <!-- MODES -->
      <section id="modes" class="sec modes">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">PRODUCT / 04</p>
            <h2>四个模式，一套项目资源</h2>
            <p>从一键出图到专业剪辑，共用同一套资源、任务与项目。一个项目，一份事实源；四个模式共用同一套资源与任务账本。</p>
          </header>
        </div>
        <article v-for="(mode, mi) in modes" :key="mode.title" class="mode" :class="{ flip: mi % 2 === 1 }">
          <div class="wrap mode-inner">
            <div class="mode-copy">
              <p class="kicker">{{ mode.kicker }}</p>
              <h3>{{ mode.title }}</h3>
              <p class="mode-desc">{{ mode.desc }}</p>
              <ul>
                <li v-for="item in mode.items" :key="item">{{ item }}</li>
              </ul>
            </div>
            <figure class="mode-media">
              <img :src="mode.image" :alt="mode.alt" :width="mode.width" :height="mode.height" loading="lazy" />
              <figcaption>{{ mode.caption }}</figcaption>
            </figure>
          </div>
        </article>
        <div class="wrap">
          <div class="base-row">
            <div v-for="item in baseItems" :key="item.n" class="base-cell">
              <span class="base-no">{{ item.n }}</span>
              <h4>{{ item.title }}</h4>
              <p>{{ item.desc }}</p>
            </div>
          </div>
        </div>
      </section>

      <!-- CAPABILITIES -->
      <section id="caps" class="sec">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">GENERATION &amp; FINISH / 05</p>
            <h2>模型可换，资源不换，镜头不穿帮</h2>
            <p>不押注单一模型，也不让用户为换模型重做资源。只有「模型不被该服务商接受」才回退；鉴权、配额、网络错误响亮失败，绝不重复扣费。</p>
          </header>
          <div class="bento">
            <article v-for="(cap, ci) in caps" :key="cap.n" class="bento-card" :class="{ wide: ci === 0 }">
              <span class="kicker">{{ cap.n }}</span>
              <h3>{{ cap.title }}</h3>
              <p>{{ cap.desc }}</p>
              <dl>
                <template v-for="row in cap.rows" :key="row.dt">
                  <dt>{{ row.dt }}</dt>
                  <dd>{{ row.dd }}</dd>
                </template>
              </dl>
              <div v-if="ci === 0" class="entity-map" aria-hidden="true">
                <div class="entity-entities">
                  <span class="entity-node">角色</span>
                  <span class="entity-node">道具</span>
                  <span class="entity-node">场景</span>
                </div>
                <div class="entity-join"><span>独立提示词 · 拼接而非重写</span></div>
                <div class="entity-shot">分镜 · 长相不漂移</div>
              </div>
            </article>
          </div>
        </div>
      </section>

      <!-- COMPARE -->
      <section id="compare" class="sec compare">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">POSITIONING / 06</p>
            <h2>最完整的生产线</h2>
            <p>单点能力容易被追平；跨工具闭环与资源沉淀不会。我们的身位：做「AI 制片厂」的操作系统，而不是再做一个模型。</p>
          </header>
          <div class="table-wrap">
            <table class="matrix">
              <thead>
                <tr><th scope="col">维度</th><th scope="col">单点工具常见做法</th><th scope="col">三视创作</th></tr>
              </thead>
              <tbody>
                <tr><td>剧本 → 成片闭环</td><td>跨 7 个工具，重新描述、抽卡、对账</td><td><span class="mark">●</span> 一个工作台完成</td></tr>
                <tr><td>角色 / 场景一致性</td><td>每个工具里重新描述，一致性靠抽卡</td><td><span class="mark">●</span> 资源 + 引用，跨集复用</td></tr>
                <tr><td>多模型路由与兜底</td><td>押注单一模型，换模型重做资源</td><td><span class="mark">●</span> 4 家按家族自动路由，登录免配置</td></tr>
                <tr><td>本地 / 隐私 / 登录免配置</td><td>素材上传第三方，密钥托管</td><td><span class="mark">●</span> 本地优先，密钥自带</td></tr>
                <tr><td>成本可核算、可复用</td><td>分散计费，月底手工对账</td><td><span class="mark">●</span> 任务账本记录状态 / 耗时 / 成本 / 重跑</td></tr>
              </tbody>
            </table>
          </div>
        </div>
      </section>

      <!-- MID CTA -->
      <section class="sec cta-band">
        <div class="wrap">
          <div class="cta-band-inner">
            <p class="kicker">TRY IT ON A REAL PROJECT</p>
            <h2>先用一个真实项目跑通，再复制到下一部</h2>
            <p>不需要重构现有流程：安装、登录、导入剧本，四步就能看到第一版成片。</p>
            <div class="hero-actions">
              <router-link class="btn btn-solid" to="/login">开始测试 <span aria-hidden="true">→</span></router-link>
              <a class="btn btn-line" href="#start-steps">查看上手步骤</a>
            </div>
          </div>
        </div>
      </section>

      <!-- AUDIENCE -->
      <section id="who" class="sec">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">WHO IT'S FOR / 07</p>
            <h2>满足低成本专业成片需求</h2>
            <p>不是给模型爱好者试参数的工具，是给需要按时交付、需要控制成本、需要复用资源的人用的工作台。</p>
          </header>
          <div class="aud">
            <div v-for="(item, ai) in audiences" :key="item.title" class="aud-card">
              <span class="aud-no">0{{ ai + 1 }}</span>
              <h3>{{ item.title }}</h3>
              <p>{{ item.desc }}</p>
              <span class="aud-tag">{{ item.tag }}</span>
            </div>
          </div>
        </div>
      </section>

      <!-- STEPS -->
      <section id="start-steps" class="sec steps-sec">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">GET STARTED / 08</p>
            <h2>从安装到第一部成片，只需四步</h2>
            <p>不需要重构现有流程。先用一个真实项目跑通，再把模板复制到下一部。</p>
          </header>
          <div class="steps">
            <div v-for="step in startSteps" :key="step.n" class="step">
              <span class="step-n">{{ step.n }}</span>
              <h3>{{ step.title }}</h3>
              <p>{{ step.desc }}</p>
            </div>
          </div>
          <div class="hero-actions">
            <router-link class="btn btn-solid" to="/login">开始测试 <span aria-hidden="true">→</span></router-link>
          </div>
        </div>
      </section>

      <!-- FAQ -->
      <section id="faq" class="sec faq-sec">
        <div class="wrap faq-grid">
          <header class="sec-head">
            <p class="kicker">FAQ / 09</p>
            <h2>常见问题</h2>
            <p>还有别的？直接写信给我们：contact@threevideo.com</p>
          </header>
          <div class="faq">
            <details v-for="(item, index) in faqs" :key="item.q" :open="index === 0">
              <summary>{{ item.q }}</summary>
              <p>{{ item.a }}</p>
            </details>
          </div>
        </div>
      </section>

      <!-- FINAL -->
      <section id="start" class="final">
        <div class="final-media" aria-hidden="true">
          <video src="/media/site-b/clip-01.mp4" poster="/media/site-b/poster-01.jpg" autoplay muted loop playsinline preload="none"></video>
          <div class="final-fade"></div>
        </div>
        <div class="wrap final-inner">
          <img class="final-logo" :src="siteLogo || '/logo.webp'" :alt="siteName + ' Logo'" loading="lazy" />
          <p class="kicker">START HERE / 10</p>
          <h2>让每个团队都拥有自己的 AI 制片厂</h2>
          <p>从一句剧本，到一部可交付的短剧。{{ siteName }} 生态 · 桌面创作端。</p>
          <div class="hero-actions center">
            <router-link class="btn btn-solid" to="/login">开始测试 <span aria-hidden="true">→</span></router-link>
          </div>
          <p class="contact">contact@threevideo.com · 三视创作 Three Video</p>
        </div>
      </section>
    </main>

    <PublicSiteFooter />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useAppStore } from '@/stores'
import { useAuthStore } from '@/stores/auth'
import { useSEO } from '@/composables/useSEO'
import { useLocaleAccess } from '@/composables/useLocaleAccess'
import { sanitizeUrl } from '@/utils/url'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import PromoBanner from '@/components/common/PromoBanner.vue'
import PublicSiteFooter from '@/components/layout/PublicSiteFooter.vue'

const appStore = useAppStore()
const authStore = useAuthStore()
const siteName = computed(() => appStore.cachedPublicSettings?.site_name || appStore.siteName || 'Sub2API')
const { localeSwitcherVisible: showLanguageSwitcher } = useLocaleAccess()

const isAuthenticated = computed(() => authStore.isAuthenticated)
const dashboardPath = computed(() => authStore.isAuthenticated ? (authStore.isAdmin ? '/admin' : '/dashboard') : '/login')
// 站点 Logo 是可选覆盖项：留空（或仍是历史默认 /logo.webp）时，
// 使用「通用设置」上传的站点 Logo。
const siteLogo = computed(() => {
  const profileLogo = appStore.activeSiteProfile?.logo || ''
  const sharedLogo = appStore.cachedPublicSettings?.site_logo || appStore.siteLogo || ''
  const preferred = profileLogo && profileLogo !== '/logo.webp' ? profileLogo : sharedLogo
  return sanitizeUrl(preferred, { allowRelative: true, allowDataUrl: true })
})

type PageTheme = 'dark' | 'light'
const THEME_KEY = 'site-b-theme'
const pageTheme = ref<PageTheme>('dark')
const navScrolled = ref(false)
const progress = ref(0)

function toggleTheme() {
  pageTheme.value = pageTheme.value === 'dark' ? 'light' : 'dark'
  try {
    localStorage.setItem(THEME_KEY, pageTheme.value)
  } catch {
    // 忽略隐私模式下的存储异常
  }
}

function handleScroll() {
  const max = document.documentElement.scrollHeight - window.innerHeight
  progress.value = max > 0 ? Math.min(100, Math.max(0, (window.scrollY / max) * 100)) : 0
  navScrolled.value = window.scrollY > 12
}

const whyCards = [
  { k: '01 / 穿帮', title: '一致性靠抽卡', desc: '角色脸、服装、场景在每个工具里重新描述。' },
  { k: '02 / 返工', title: '一镜不满意，整链重来', desc: '时间与调用成本不可见。' },
  { k: '03 / 断链', title: '素材无法复用、无法交付', desc: '散落在文件夹、聊天记录、网盘。' },
]

const pipeSteps = [
  { n: '01', title: '剧本', desc: '长文本理解，保留原文与引用。' },
  { n: '02', title: '分段·分镜', desc: '30 / 60 / 180 秒，一键拆镜。' },
  { n: '03', title: '资源库', desc: '角色 / 场景 / 道具，参考图与定妆照。' },
  { n: '04', title: '逐镜生成', desc: '图 / 视频，多模型可换。' },
  { n: '05', title: '时间轴', desc: '三轨剪辑，字幕与配音。' },
  { n: '06', title: '成片', desc: '成品导出，竖屏预设。' },
]

const pipeCaps = [
  { n: '01 / 一个事实源', title: '全局引用资源', desc: '项目 → 集 → 分段 → 分镜，全局引用资源，断链可显示、可修复。' },
  { n: '02 / 实体隔离', title: '分镜只做拼接', desc: '每个角色 / 道具 / 场景独立提示词，分镜只做拼接，从源头防穿帮。' },
  { n: '03 / 模型可插拔', title: '不锁死单一模型', desc: '4 家服务商按家族自动路由，登录免配置，本地优先。' },
]

const modes = [
  {
    kicker: '01 / 轻量 · QUICK CREATE',
    title: '快速创作',
    desc: '一句话出一镜。对话即创作，结果自动登记进素材库。',
    items: [
      '文生图 / 图生视频，最多 8 张参考图',
      '产物自动入库，可继续看图生视频或加入时间轴',
    ],
    image: '/media/site-b/shot-quick.jpg',
    alt: '快速创作页：提示词输入、生图与生视频切换、参考图区域与高级参数',
    width: 1700,
    height: 802,
    caption: '实际界面：一次请求只表达一个画面；生成结果进入项目素材库，而不是散落在下载目录。',
  },
  {
    kicker: '02 / 核心 · SCRIPT TO SHOT',
    title: '剧本生成',
    desc: '剧集 → 集 → 分段 → 分镜。逐镜可改、可生成、可追溯；先结构化，再生成，先隔离实体，再拼接分镜。',
    items: [
      '四步递进抽取：角色 → 道具 → 场景 → 分镜',
      '引用语法 @n 绑定项目资源，断链可显示、可修复',
      '男频 / 女频风格路由：男频重爽点与权力关系，女频重情感与微表情',
    ],
    image: '/media/site-b/shot-script-band.jpg',
    alt: '分镜编辑区：镜头 1 的图片提示词、引用的场景与风格、图像模型选择与生成按钮',
    width: 1780,
    height: 790,
    caption: '实际界面：一镜之内，图片提示词与视频提示词分开写；@1 场景、@2 风格以引用绑定，改风格只改一处。',
  },
  {
    kicker: '03 / 专业 · NODE WORKFLOW',
    title: '专业工作流',
    desc: '15 类节点、5 套模板。可编排、可复用、可缓存。',
    items: [
      '节点级缓存命中就不重跑，失败只重跑该节点及其下游',
      '兼容 ComfyUI 的 UI 与 API 两种 JSON，以及本产品的项目包',
      '映射不了的节点保留为外部节点：看得见、导得回，但不假装能运行',
    ],
    image: '/media/site-b/shot-script1.jpg',
    alt: '专业工作流画布：创作输入、剧本、分镜、图片生成、视频生成与预览节点依次连接，右侧预览为真实生成结果',
    width: 2238,
    height: 1257,
    caption: '实际界面：节点图把产线固定下来，可保存、可套模板、可缓存；右侧预览是真实的生成结果。',
  },
  {
    kicker: '04 / 交付 · TIMELINE',
    title: '时间轴 · 成片',
    desc: '最后一公里：在同一个工作台里剪完、配完、导出。生成不是终点，可播放的成片才是。',
    items: [
      '三轨剪辑：视频 / 音频 / 字幕，分割、复制、裁剪、自动接续',
      '字幕导入 / 导出 / 按字数断行；TTS 合成、音色克隆、配音计划与时长估算',
      '抖音竖版 / YouTube 1080p 预设，2K / 60fps / 自定义码率',
    ],
    image: '/media/site-b/shot-timeline.jpg',
    alt: '时间轴页：视频轨一条 30 秒片段，字幕轨三段字幕卡片，下方为片段参数与导出设置',
    width: 1680,
    height: 888,
    caption: '实际界面：V1 视频轨、A1 音频轨、S1 字幕轨；下方是片段起点 / 时长 / 变速 / 淡入淡出，以及导出规格与「导出成片」。',
  },
]

const baseItems = [
  { n: '01', title: '剧集资源库', desc: '角色 / 场景 / 道具 / 音色' },
  { n: '02', title: '全局素材库', desc: '图 / 视频 / 音频，跨集复用' },
  { n: '03', title: '任务账本', desc: '状态 / 耗时 / 成本 / 重跑' },
  { n: '04', title: '项目包', desc: '导出 / 导入 / 搬机器' },
]

const caps = [
  {
    n: '01 / ASSETS',
    title: '实体隔离与防穿帮',
    desc: '角色、场景、道具各自独立提示词，分镜只做拼接，不让模型重写长相。',
    rows: [
      { dt: '四步递进抽取', dd: '角色 → 道具 → 场景 → 分镜，一次只解决一类实体。' },
      { dt: '跨集复用', dd: '定妆照、场景图、道具图一次沉淀，多集复用；同一个角色，跨 10 集不穿帮。' },
    ],
  },
  {
    n: '02 / ROUTING',
    title: '四家服务商，按家族路由',
    desc: 'Threevideo（聚合器 · 默认）· 万象 wanx（阿里云百炼）· MiniMax（官方平台）· Seedance 2.5（火山引擎 Ark）。',
    rows: [
      { dt: '生成能力', dd: '文生图 / 图生图最多 8 张参考图；文生视频 / 图生视频首尾帧驱动；视频编辑与续写。' },
      { dt: '可靠性', dd: '幂等键 · 不重复扣费 · 异步轮询 · 取消 · 登录免配置 / 本地优先。' },
    ],
  },
  {
    n: '03 / DELIVERY',
    title: '剪完、配完、导出',
    desc: '生成 → 剪辑 → 成片，不再导出来回倒腾。三轨剪辑、字幕烧录可关、TTS 与音色克隆，导出预设就位。',
    rows: [
      { dt: '进度可见', dd: '可取消、可重试；导出历史与失败原因，不抛栈。' },
      { dt: '规格受控', dd: '抖音竖版 / YouTube 1080p 预设，2K / 60fps / 自定义码率。' },
    ],
  },
]

const audiences = [
  { title: '短剧团队', desc: '多集、多角色、强一致性。把跨集返工压到最低，让每一集都接得住上一集。', tag: '系列短剧 / 漫剧' },
  { title: '品牌与广告', desc: '同一产品、同一人物快速出多版创意；改文案不用重拍，换尺寸不用重做。', tag: '多版本投放' },
  { title: 'MCN 与工作室', desc: '模板化产线、批量任务、成本可核算。把成熟的一条产线复制给每个小组。', tag: '批量交付' },
  { title: '独立创作者', desc: '一个人也能跑完剧本到成片。没有团队，也能有稳定的产出节奏。', tag: '个人 IP' },
]

const startSteps = [
  { n: 'STEP 01', title: '安装并登录', desc: '在 DSH 桌面端安装三视创作插件，登录后按提示配置模型服务。' },
  { n: 'STEP 02', title: '导入剧本', desc: '粘贴或导入剧本，设定集数、每集段数与目标时长。' },
  { n: 'STEP 03', title: '拆分镜并生成', desc: '一键拆成集、分段、分镜；确认实体提示词后逐镜生成。' },
  { n: 'STEP 04', title: '时间轴出片', desc: '剪辑、字幕、配音，选好规格直接导出成片。' },
]

const faqs = [
  {
    q: '和直接用各家模型网页版有什么区别？',
    a: '网页版解决“生成一次”，这里解决“生成一百次还能对齐”。区别在三处：角色与场景是项目资源而非每次重写的描述；每一镜的提示词、模型与产物都写回同一个项目；剪辑、字幕与导出在同一处完成，不需要跨软件搬运和二次对账。',
  },
  {
    q: '支持哪些模型？可以自带密钥吗？',
    a: '已接入四家服务商：Threevideo（聚合器 · 默认）、万象 wanx（阿里云百炼）、MiniMax（官方平台）、Seedance 2.5（火山引擎 Ark）。覆盖文生图 / 图生图（最多 8 张参考图）、文生视频 / 图生视频（首尾帧驱动）与视频编辑。按家族自动路由，聚合器兜底；支持登录免配置，换模型不需要重做角色与场景资源。',
  },
  {
    q: '我的素材会被上传吗？',
    a: '项目与素材默认保存在本机。只有在你发起生成时，才会把该次任务必要的输入（提示词、参考图等）发送给所选服务商。诊断日志不含提示词与绝对路径。',
  },
  {
    q: '生成失败会重复扣费吗？',
    a: '不会。提交超时只按 request_id 反查结果；一旦拿到任务 ID，不再重提同样的任务。可重试错误使用退避重试，鉴权、配额、网络等错误会直接报出，不伪装成一次成功。',
  },
  {
    q: '需要会剪辑吗？',
    a: '不需要。时间轴按镜头顺序排列，支持分割、复制、裁剪、自动接续与字幕断行；选好竖屏或横屏预设即可导出。会剪辑的人也可以用三轨时间轴做精修，并用预设固定导出规格。',
  },
  {
    q: '能导出什么规格？',
    a: 'MP4。分辨率、帧率（24 / 25 / 30 / 60）、画面比例与码率均可设定并保存为预设，字幕可选烧录或归一化音量。导出进度可见、可取消；失败保留原因并可重试。',
  },
  {
    q: '能导入已有的工作流吗？',
    a: '可以。兼容常见 UI 格式（nodes + links，LiblibAI 导出同构）与 API 格式（class_type + inputs），也支持本产品的项目包。无法映射的节点会保留为外部节点：看得见、导得回。',
  },
]

useSEO({
  title: computed(() => `${siteName.value} - AI 原生影视创作工作台`),
  description: computed(() => `${siteName.value} 是 AI 原生影视创作工作台：让每个团队都拥有自己的 AI 制片厂。从一句剧本，到一部可交付的短剧；剧本、分镜、生成、配音、剪辑、成片，一个工作台完成。`),
  keywords: 'AI 制片厂,AI 短剧,剧本生成,分镜生成,AI 生图,AI 生视频,时间轴剪辑,AI 影视创作',
  ogType: 'website',
  ogSiteName: siteName,
})

onMounted(() => {
  try {
    const saved = localStorage.getItem(THEME_KEY)
    if (saved === 'light' || saved === 'dark') {
      pageTheme.value = saved
    } else if (window.matchMedia?.('(prefers-color-scheme: light)').matches) {
      pageTheme.value = 'light'
    }
  } catch {
    // 忽略隐私模式下的存储异常
  }
  handleScroll()
  window.addEventListener('scroll', handleScroll, { passive: true })
  initReveal()
})

onBeforeUnmount(() => {
  window.removeEventListener('scroll', handleScroll)
  revealObserver?.disconnect()
  revealObserver = null
})

let revealObserver: IntersectionObserver | null = null

// 进入视口时轻微上浮显现，减少长页面的生硬切换
function initReveal() {
  if (typeof IntersectionObserver === 'undefined') return
  if (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return
  const targets = document.querySelectorAll<HTMLElement>(
    '.tv .sec-head, .tv .why-list, .tv .why-quote, .tv .showcase-frame, .tv .out-grid, .tv .flow, .tv .flow-caps, .tv .mode, .tv .base-row, .tv .bento, .tv .table-wrap, .tv .cta-band-inner, .tv .aud, .tv .steps, .tv .faq-grid',
  )
  revealObserver = new IntersectionObserver(
    (entries) => {
      entries.forEach((entry) => {
        if (!entry.isIntersecting) return
        entry.target.classList.add('is-visible')
        revealObserver?.unobserve(entry.target)
      })
    },
    { rootMargin: '0px 0px -10% 0px', threshold: 0.08 },
  )
  targets.forEach((el) => {
    el.classList.add('reveal-target')
    revealObserver?.observe(el)
  })
}
</script>

<style scoped>
.tv {
  --bg: #05070c;
  --bg-rgb: 5, 7, 12;
  --bg2: #090d15;
  --bg2-rgb: 9, 13, 21;
  --ink: #f3f6fb;
  --ink-rgb: 243, 246, 251;
  --muted: #a3b0c4;
  --muted-rgb: 163, 176, 196;
  --dim: #74839a;
  --rule: rgba(160, 180, 210, 0.14);
  --rule-strong: rgba(160, 180, 210, 0.28);
  --accent: #7aa8ff;
  --accent-rgb: 122, 168, 255;
  --accent2: #4be3c8;
  --accent2-rgb: 75, 227, 200;
  --warm: #f0b56a;
  --warm-rgb: 240, 181, 106;
  --surface: #0d131d;
  --surface-1: rgba(255, 255, 255, 0.04);
  --surface-2: rgba(255, 255, 255, 0.015);
  --hero-ink: #ffffff;
  --on-accent: #04121a;
  --font-serif: 'Noto Serif SC', 'Source Han Serif SC', 'Songti SC', 'SimSun', Georgia, serif;
  --font-sans: 'Noto Sans SC', 'Microsoft YaHei', system-ui, -apple-system, sans-serif;
  --font-mono: 'JetBrains Mono', 'IBM Plex Mono', Consolas, monospace;
  --max: 1240px;
  --nav-h: 72px;
  --ease: cubic-bezier(0.22, 0.75, 0.2, 1);

  min-height: 100vh;
  background: var(--bg);
  color: var(--ink);
  font-family: var(--font-sans);
  font-size: 18px;
  line-height: 1.8;
  overflow-x: hidden;
  -webkit-font-smoothing: antialiased;
  transition: background-color 0.35s ease, color 0.35s ease;
}

.tv[data-theme='light'] {
  --bg: #f5f7fb;
  --bg-rgb: 245, 247, 251;
  --bg2: #ffffff;
  --bg2-rgb: 255, 255, 255;
  --ink: #0c1322;
  --ink-rgb: 12, 19, 34;
  --muted: #46536a;
  --muted-rgb: 70, 83, 106;
  --dim: #6b7789;
  --rule: rgba(12, 19, 34, 0.12);
  --rule-strong: rgba(12, 19, 34, 0.24);
  --accent: #2f6bff;
  --accent-rgb: 47, 107, 255;
  --accent2: #0e9c8a;
  --accent2-rgb: 14, 156, 138;
  --warm: #b3690c;
  --warm-rgb: 179, 105, 12;
  --surface: #ffffff;
  --surface-1: rgba(12, 19, 34, 0.04);
  --surface-2: rgba(12, 19, 34, 0.015);
  --hero-ink: #0c1322;
  --on-accent: #ffffff;
}

.tv *,
.tv *::before,
.tv *::after {
  box-sizing: border-box;
}

.tv img,
.tv video {
  max-width: 100%;
  display: block;
}

.tv a {
  color: inherit;
  text-decoration: none;
}

.tv a:focus-visible,
.tv button:focus-visible,
.tv summary:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 3px;
}

.tv h1,
.tv h2,
.tv h3,
.tv h4 {
  font-family: var(--font-serif);
  font-weight: 700;
  line-height: 1.14;
  letter-spacing: -0.02em;
  margin: 0;
  color: var(--ink);
  text-wrap: balance;
}

.tv p {
  margin: 0;
}

.tv ul,
.tv ol {
  margin: 0;
  padding: 0;
  list-style: none;
}

.tv .wrap {
  width: 100%;
  max-width: var(--max);
  margin: 0 auto;
  padding: 0 32px;
}

.tv .kicker {
  display: flex;
  align-items: center;
  gap: 12px;
  font-family: var(--font-mono);
  font-size: 14px;
  letter-spacing: 0.18em;
  text-transform: uppercase;
  color: var(--accent);
  line-height: 1.6;
}

.tv .kicker::before {
  content: '';
  width: 26px;
  height: 2px;
  border-radius: 2px;
  background: linear-gradient(90deg, var(--accent), var(--accent2));
}

.scroll-progress {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  height: 3px;
  z-index: 200;
  transform-origin: 0 50%;
  background: linear-gradient(90deg, var(--accent), var(--accent2));
  box-shadow: 0 0 18px rgba(var(--accent2-rgb), 0.6);
}

/* ---------- nav ---------- */
.nav {
  position: fixed;
  top: 0;
  left: 0;
  right: 0;
  height: var(--nav-h);
  z-index: 120;
  display: flex;
  align-items: center;
  border-bottom: 1px solid transparent;
  transition: background 0.35s ease, border-color 0.35s ease, backdrop-filter 0.35s ease;
}

.nav.solid {
  background: rgba(var(--bg-rgb), 0.82);
  border-bottom-color: var(--rule);
  backdrop-filter: blur(18px) saturate(1.4);
  -webkit-backdrop-filter: blur(18px) saturate(1.4);
}

.nav-inner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
}

.brand {
  display: flex;
  align-items: center;
  gap: 12px;
  flex: none;
}

.brand-logo {
  width: 32px;
  height: 32px;
  flex: none;
  border-radius: 24%;
  object-fit: contain;
  box-shadow: 0 0 0 1px var(--rule-strong);
}

.brand-text {
  display: flex;
  flex-direction: column;
  line-height: 1.1;
}

.brand-text b {
  font-family: var(--font-serif);
  font-size: 17px;
  letter-spacing: 0.06em;
  color: var(--ink);
}

.brand-text small {
  font-family: var(--font-mono);
  font-size: 10.5px;
  letter-spacing: 0.24em;
  color: var(--dim);
  margin-top: 3px;
}

.nav-links {
  display: flex;
  gap: 30px;
  font-size: 15.5px;
  color: var(--muted);
}

.nav-links a {
  position: relative;
  transition: color 0.2s;
}

.nav-links a::after {
  content: '';
  position: absolute;
  left: 0;
  right: 100%;
  bottom: -6px;
  height: 1.5px;
  background: linear-gradient(90deg, var(--accent), var(--accent2));
  transition: right 0.25s var(--ease);
}

.nav-links a:hover {
  color: var(--ink);
}

.nav-links a:hover::after {
  right: 0;
}

.nav-actions {
  display: flex;
  align-items: center;
  gap: 14px;
}

.nav-login {
  font-size: 15.5px;
  color: var(--muted);
  transition: color 0.2s;
}

.nav-login:hover {
  color: var(--ink);
}

.nav-actions :deep(.nav-locale > button) {
  padding: 6px 10px;
  border-radius: 999px;
  color: var(--muted);
}

.nav-actions :deep(.nav-locale > button:hover) {
  background: var(--surface-1);
  color: var(--ink);
}

.nav-actions :deep(.nav-locale .absolute) {
  background: var(--surface);
  border-color: var(--rule);
  box-shadow: 0 20px 44px rgba(0, 0, 0, 0.4);
}

.nav-actions :deep(.nav-locale .absolute button) {
  color: var(--ink);
}

.nav-actions :deep(.nav-locale .absolute button:hover) {
  background: var(--surface-1);
}

.theme-toggle {
  width: 38px;
  height: 38px;
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: 1px solid var(--rule-strong);
  border-radius: 50%;
  background: transparent;
  color: var(--muted);
  cursor: pointer;
  transition: color 0.2s, border-color 0.2s, background 0.2s, transform 0.2s;
}

.theme-toggle:hover {
  color: var(--ink);
  border-color: var(--accent);
  background: var(--surface-1);
  transform: rotate(18deg);
}

.theme-toggle svg {
  width: 17px;
  height: 17px;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.7;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.theme-toggle .ico-moon {
  display: none;
}

.tv[data-theme='light'] .theme-toggle .ico-sun {
  display: none;
}

.tv[data-theme='light'] .theme-toggle .ico-moon {
  display: block;
}

.nav-cta {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 10px 20px;
  border-radius: 999px;
  font-size: 15px;
  font-weight: 600;
  color: var(--on-accent);
  background: linear-gradient(100deg, var(--accent), var(--accent2));
  box-shadow: 0 8px 26px rgba(var(--accent-rgb), 0.35);
  transition: transform 0.2s, box-shadow 0.2s;
}

.nav-cta:hover {
  transform: translateY(-1px);
  box-shadow: 0 12px 32px rgba(var(--accent2-rgb), 0.42);
}

/* ---------- hero ---------- */
.hero {
  position: relative;
  min-height: 100vh;
  min-height: 760px;
  display: flex;
  align-items: center;
  padding: calc(var(--nav-h) + 90px) 0 130px;
  overflow: hidden;
  isolation: isolate;
}

.hero-media {
  position: absolute;
  inset: 0;
  z-index: 0;
}

.hero-media video {
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: 50% 32%;
  filter: saturate(0.9) contrast(1.05) brightness(0.72);
  transform: scale(1.06);
}

.hero-grain {
  position: absolute;
  inset: 0;
  opacity: 0.16;
  mix-blend-mode: overlay;
  background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='160' height='160'%3E%3Cfilter id='n'%3E%3CfeTurbulence type='fractalNoise' baseFrequency='.85' numOctaves='3' stitchTiles='stitch'/%3E%3C/filter%3E%3Crect width='160' height='160' filter='url(%23n)' opacity='.5'/%3E%3C/svg%3E");
  pointer-events: none;
}

.hero-fade {
  position: absolute;
  inset: 0;
  background:
    radial-gradient(90% 80% at 78% 24%, rgba(var(--accent-rgb), 0.18), transparent 62%),
    linear-gradient(90deg, rgba(var(--bg-rgb), 0.94) 0%, rgba(var(--bg-rgb), 0.7) 46%, rgba(var(--bg-rgb), 0.25) 100%),
    linear-gradient(180deg, rgba(var(--bg-rgb), 0.72) 0%, rgba(var(--bg-rgb), 0.18) 38%, var(--bg) 98%);
}

.hero-grid-lines {
  position: absolute;
  inset: 0;
  z-index: 0;
  background-image:
    linear-gradient(rgba(var(--accent-rgb), 0.06) 1px, transparent 1px),
    linear-gradient(90deg, rgba(var(--accent-rgb), 0.06) 1px, transparent 1px);
  background-size: 84px 84px;
  -webkit-mask-image: radial-gradient(70% 60% at 30% 40%, #000, transparent 78%);
  mask-image: radial-gradient(70% 60% at 30% 40%, #000, transparent 78%);
}

.tv[data-theme='light'] .hero-media video {
  filter: saturate(0.75) contrast(1.02) brightness(1.05);
}

.tv[data-theme='light'] .hero-fade {
  background:
    radial-gradient(90% 80% at 78% 24%, rgba(var(--accent-rgb), 0.12), transparent 62%),
    linear-gradient(90deg, rgba(var(--bg-rgb), 0.96) 0%, rgba(var(--bg-rgb), 0.82) 46%, rgba(var(--bg-rgb), 0.55) 100%),
    linear-gradient(180deg, rgba(var(--bg-rgb), 0.8) 0%, rgba(var(--bg-rgb), 0.5) 40%, var(--bg) 98%);
}

.tv[data-theme='light'] .hero-grain {
  opacity: 0.06;
}

.hero-inner {
  position: relative;
  z-index: 1;
  display: grid;
  grid-template-columns: minmax(0, 1.08fr) minmax(0, 0.92fr);
  align-items: center;
  gap: clamp(40px, 5vw, 86px);
}

.hero-copy {
  min-width: 0;
}

/* ---------- hero reel：右侧成片样片，形成左文右图的视觉锚点 ---------- */
.hero-reel {
  position: relative;
  min-width: 0;
  justify-self: end;
  width: 100%;
  max-width: 452px;
  padding: 26px 26px 0 0;
}

.reel-card {
  position: relative;
  aspect-ratio: 3 / 3.7;
  overflow: hidden;
  border: 1px solid rgba(var(--accent-rgb), 0.32);
  border-radius: 22px;
  background: #05070c;
  box-shadow:
    0 40px 90px rgba(3, 6, 14, 0.55),
    0 0 0 1px rgba(255, 255, 255, 0.05) inset,
    -18px 18px 60px rgba(var(--accent-rgb), 0.14);
  transform: rotate(1.4deg);
  transition: transform 0.5s var(--ease), box-shadow 0.5s;
}

.hero-reel:hover .reel-card {
  transform: rotate(0deg) translateY(-6px);
  box-shadow:
    0 52px 110px rgba(3, 6, 14, 0.62),
    0 0 0 1px rgba(255, 255, 255, 0.08) inset,
    -22px 22px 76px rgba(var(--accent-rgb), 0.22);
}

.reel-card > img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: 50% 38%;
  transform: scale(1.02);
  transition: transform 0.9s var(--ease);
}

.hero-reel:hover .reel-card > img {
  transform: scale(1.07);
}

.reel-scrim {
  position: absolute;
  inset: 0;
  background:
    linear-gradient(180deg, rgba(4, 8, 18, 0.62) 0%, transparent 26%, transparent 55%, rgba(4, 8, 18, 0.9) 100%);
  pointer-events: none;
}

.reel-top,
.reel-caption {
  position: absolute;
  left: 0;
  right: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  color: #fff;
  pointer-events: none;
}

.reel-top {
  top: 0;
  padding: 20px 22px;
}

.reel-badge {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 6px 12px;
  border: 1px solid rgba(255, 255, 255, 0.28);
  border-radius: 999px;
  background: rgba(8, 14, 26, 0.42);
  backdrop-filter: blur(10px);
  font-family: var(--font-mono);
  font-size: 10.5px;
  letter-spacing: 0.14em;
}

.reel-badge i {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #ff5c7a;
  box-shadow: 0 0 10px #ff5c7a;
  animation: live-pulse 2.2s ease-in-out infinite;
}

.reel-ep {
  font-family: var(--font-mono);
  font-size: 11.5px;
  letter-spacing: 0.1em;
  color: rgba(255, 255, 255, 0.82);
}

.reel-play {
  position: absolute;
  left: 50%;
  top: 50%;
  display: grid;
  place-items: center;
  width: 62px;
  height: 62px;
  margin: -31px 0 0 -31px;
  border: 1px solid rgba(255, 255, 255, 0.55);
  border-radius: 50%;
  background: rgba(255, 255, 255, 0.14);
  backdrop-filter: blur(12px);
  transition: transform 0.3s var(--ease), background 0.3s, border-color 0.3s;
}

.reel-play svg {
  width: 26px;
  height: 26px;
  margin-left: 3px;
  fill: #fff;
}

.reel-play:hover {
  transform: scale(1.1);
  background: rgba(var(--accent-rgb), 0.85);
  border-color: rgba(255, 255, 255, 0.9);
}

.reel-caption {
  bottom: 0;
  align-items: flex-end;
  padding: 22px;
}

.reel-caption b {
  display: block;
  font-family: var(--font-serif);
  font-size: 17px;
  font-weight: 600;
}

.reel-caption span {
  display: block;
  margin-top: 5px;
  font-size: 12.5px;
  color: rgba(255, 255, 255, 0.72);
}

.reel-caption .reel-spec {
  flex: none;
  font-family: var(--font-mono);
  font-size: 10.5px;
  letter-spacing: 0.06em;
  color: rgba(255, 255, 255, 0.58);
}

.reel-chip {
  position: absolute;
  z-index: 2;
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 16px;
  border: 1px solid var(--rule-strong);
  border-radius: 14px;
  background: rgba(var(--surface-rgb, 13, 19, 29), 0.92);
  backdrop-filter: blur(18px) saturate(1.3);
  box-shadow: 0 20px 46px rgba(3, 6, 14, 0.4);
  color: var(--ink);
}

.reel-chip b {
  display: block;
  font-family: var(--font-serif);
  font-size: 14.5px;
  font-weight: 600;
}

.reel-chip small {
  display: block;
  margin-top: 2px;
  font-size: 11.5px;
  color: var(--muted);
}

.reel-chip-a {
  left: -46px;
  bottom: 84px;
}

.reel-chip-a i {
  width: 9px;
  height: 9px;
  border-radius: 50%;
  background: var(--accent2);
  box-shadow: 0 0 0 4px rgba(var(--accent2-rgb), 0.16), 0 0 14px rgba(var(--accent2-rgb), 0.6);
}

.reel-chip-b {
  right: -30px;
  top: 74px;
  flex-direction: column;
  align-items: flex-start;
  gap: 0;
}

.reel-chip-b b {
  font-family: var(--font-mono);
  font-size: 18px;
  letter-spacing: -0.02em;
  color: var(--accent);
}

.tv[data-theme='light'] .reel-chip {
  background: rgba(255, 255, 255, 0.94);
  border-color: rgba(12, 19, 34, 0.14);
  box-shadow: 0 20px 46px rgba(20, 30, 55, 0.16);
}

.hero-eyebrow {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  padding: 8px 16px 8px 12px;
  border: 1px solid var(--rule-strong);
  border-radius: 999px;
  background: rgba(var(--bg-rgb), 0.45);
  backdrop-filter: blur(10px);
  font-family: var(--font-mono);
  font-size: 13px;
  letter-spacing: 0.16em;
  color: var(--ink);
  text-transform: uppercase;
}

.hero-eyebrow .live {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--accent2);
  box-shadow: 0 0 0 3px rgba(var(--accent2-rgb), 0.18), 0 0 14px rgba(var(--accent2-rgb), 0.9);
  animation: live-pulse 2.2s ease-in-out infinite;
}

@keyframes live-pulse {
  0%, 100% { opacity: 1; transform: scale(1); }
  50% { opacity: 0.45; transform: scale(0.82); }
}

.hero-title {
  max-width: none;
  margin: 30px 0 0;
  font-size: clamp(40px, 5vw, 74px);
  line-height: 1.08;
  letter-spacing: -0.035em;
  color: var(--hero-ink);
  text-wrap: balance;
}

.hero-title .grad {
  display: inline-block;
  background: linear-gradient(100deg, var(--accent) 4%, var(--accent2) 82%);
  -webkit-background-clip: text;
  background-clip: text;
  -webkit-text-fill-color: transparent;
  color: var(--accent);
}

.hero-sub {
  max-width: 620px;
  margin-top: 28px;
  font-size: 20px;
  line-height: 1.9;
  color: var(--muted);
}

.hero-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 14px;
  margin-top: 38px;
}

.hero-actions.center {
  justify-content: center;
}

.btn {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  padding: 16px 30px;
  border-radius: 999px;
  font-size: 16.5px;
  font-weight: 600;
  border: 1px solid transparent;
  cursor: pointer;
  transition: transform 0.22s var(--ease), box-shadow 0.22s, background 0.22s, border-color 0.22s;
}

.btn-solid {
  position: relative;
  overflow: hidden;
  color: var(--on-accent);
  background: linear-gradient(100deg, var(--accent), var(--accent2));
  box-shadow: 0 14px 38px rgba(var(--accent-rgb), 0.38);
}

.btn-solid::after {
  content: '';
  position: absolute;
  top: 0;
  bottom: 0;
  left: -60%;
  width: 40%;
  background: linear-gradient(90deg, transparent, rgba(255, 255, 255, 0.55), transparent);
  transform: skewX(-18deg);
  animation: btn-sweep 5.5s ease-in-out infinite;
  pointer-events: none;
}

.btn-solid:hover {
  transform: translateY(-2px);
  box-shadow: 0 20px 46px rgba(var(--accent2-rgb), 0.45);
}

@keyframes btn-sweep {
  0%, 60% { left: -60%; }
  88%, 100% { left: 140%; }
}

.btn-line {
  border-color: var(--rule-strong);
  color: var(--ink);
  background: rgba(var(--bg-rgb), 0.3);
  backdrop-filter: blur(8px);
}

.btn-line:hover {
  border-color: var(--accent);
  transform: translateY(-2px);
  box-shadow: 0 14px 34px rgba(var(--bg-rgb), 0.4);
}

.hero-facts {
  display: flex;
  flex-wrap: wrap;
  gap: 0;
  margin-top: 56px;
  padding-top: 26px;
  border-top: 1px solid var(--rule);
  max-width: 780px;
}

.hero-facts li {
  flex: 1 1 0;
  min-width: 130px;
  padding-right: 24px;
  border-right: 1px solid var(--rule);
}

.hero-facts li:last-child {
  border-right: 0;
}

.hero-facts li + li {
  padding-left: 24px;
}

.hero-facts b {
  display: block;
  font-family: var(--font-serif);
  font-size: clamp(28px, 2.6vw, 38px);
  line-height: 1.1;
  color: var(--hero-ink);
}

.hero-facts span {
  display: block;
  margin-top: 6px;
  font-size: 15px;
  color: var(--muted);
}

/* ---------- showcase ---------- */
.showcase {
  position: relative;
  z-index: 2;
  margin-top: -110px;
  padding-bottom: 10px;
}

.showcase-frame {
  position: relative;
  border: 1px solid var(--rule-strong);
  border-radius: 20px;
  overflow: hidden;
  background: var(--surface);
  box-shadow:
    0 50px 120px rgba(0, 0, 0, 0.55),
    0 0 0 1px rgba(var(--accent-rgb), 0.12),
    0 0 90px rgba(var(--accent-rgb), 0.12);
}

.tv[data-theme='light'] .showcase-frame {
  box-shadow:
    0 40px 90px rgba(16, 30, 60, 0.18),
    0 0 0 1px rgba(var(--accent-rgb), 0.16);
}

.showcase-bar {
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 12px 18px;
  border-bottom: 1px solid var(--rule);
  background: var(--surface-1);
  font-family: var(--font-mono);
  font-size: 13px;
  letter-spacing: 0.06em;
  color: var(--dim);
}

.showcase-bar .dots {
  display: flex;
  gap: 6px;
}

.showcase-bar .dots i {
  width: 9px;
  height: 9px;
  border-radius: 50%;
  background: var(--rule-strong);
}

.showcase-bar .dots i:first-child {
  background: var(--warm);
  opacity: 0.85;
}

.showcase-bar .dots i:nth-child(2) {
  background: var(--accent2);
  opacity: 0.6;
}

.showcase-bar .path {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.showcase-bar .rec {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: #ff6b6b;
  letter-spacing: 0.18em;
}

.showcase-bar .rec i {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: currentColor;
  box-shadow: 0 0 10px currentColor;
  animation: live-pulse 1.6s ease-in-out infinite;
}

.showcase-frame > img {
  width: 100%;
  height: auto;
}

.showcase-tag {
  position: absolute;
  right: 22px;
  bottom: 22px;
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 14px 20px;
  border: 1px solid var(--rule-strong);
  border-radius: 12px;
  background: rgba(var(--bg-rgb), 0.78);
  backdrop-filter: blur(14px);
  box-shadow: 0 18px 40px rgba(0, 0, 0, 0.35);
}

.showcase-tag b {
  font-size: 15px;
  color: var(--ink);
}

.showcase-tag span {
  font-size: 13.5px;
  color: var(--muted);
}

.promo-slot {
  margin-top: 34px;
}

/* ---------- ticker ---------- */
.ticker {
  margin-top: 54px;
  border-top: 1px solid var(--rule);
  border-bottom: 1px solid var(--rule);
  background: var(--bg2);
  overflow: hidden;
}

.ticker-track {
  display: flex;
  align-items: center;
  gap: 34px;
  width: max-content;
  padding: 17px 0;
  animation: ticker-run 38s linear infinite;
}

.ticker-track span {
  font-family: var(--font-serif);
  font-size: 19px;
  letter-spacing: 0.02em;
  color: var(--muted);
  white-space: nowrap;
}

.ticker-track i {
  font-style: normal;
  font-size: 11px;
  color: var(--accent);
  opacity: 0.7;
}

@keyframes ticker-run {
  to {
    transform: translateX(-50%);
  }
}

/* ---------- sections ---------- */
.sec {
  position: relative;
  padding: 124px 0;
  border-top: 1px solid var(--rule);
  scroll-margin-top: var(--nav-h);
}

.sec-head {
  max-width: 1140px;
  margin-bottom: 64px;
}

/* 章节小标：左侧渐变短线 + 延伸至行尾的细分割线，形成编辑式网格 */
.sec-head .kicker {
  gap: 14px;
  font-size: 13px;
  letter-spacing: 0.22em;
}

.sec-head .kicker::after {
  content: '';
  flex: 1;
  height: 1px;
  background: linear-gradient(90deg, var(--rule-strong), transparent);
}

.sec-head h2 {
  margin-top: 24px;
  font-size: clamp(34px, 4vw, 56px);
  line-height: 1.16;
  letter-spacing: -0.025em;
}

.sec-head h2 em {
  font-style: normal;
  color: var(--accent);
}

.sec-head > p:not(.kicker) {
  max-width: 1050px;
  margin-top: 20px;
  font-size: 19.5px;
  line-height: 1.9;
  color: var(--muted);
}

/* ---------- why ---------- */
.why-list {
  border-top: 1px solid var(--rule);
}

.why-item {
  display: grid;
  grid-template-columns: 96px minmax(0, 1fr) auto;
  align-items: center;
  gap: 34px;
  padding: 36px 8px;
  border-bottom: 1px solid var(--rule);
  transition: background 0.3s ease, padding 0.3s ease;
}

.why-item:hover {
  background: linear-gradient(90deg, rgba(var(--accent-rgb), 0.07), transparent 70%);
}

.why-idx {
  font-family: var(--font-serif);
  font-size: 44px;
  line-height: 1;
  color: transparent;
  -webkit-text-stroke: 1px rgba(var(--accent-rgb), 0.55);
}

.why-copy h3 {
  font-size: clamp(23px, 2.2vw, 31px);
}

.why-copy p {
  margin-top: 10px;
  font-size: 18px;
  color: var(--muted);
}

.why-tag {
  padding: 7px 16px;
  border: 1px solid var(--rule-strong);
  border-radius: 999px;
  font-family: var(--font-mono);
  font-size: 13px;
  letter-spacing: 0.12em;
  color: var(--warm);
  white-space: nowrap;
}

.why-quote {
  margin: 66px 0 0;
  padding: 6px 0 6px 30px;
  border-left: 3px solid;
  border-image: linear-gradient(180deg, var(--accent), var(--accent2)) 1;
  font-family: var(--font-serif);
  font-size: clamp(25px, 3vw, 40px);
  line-height: 1.45;
  letter-spacing: -0.02em;
  color: var(--ink);
}

.why-quote small {
  display: block;
  margin-top: 16px;
  max-width: 780px;
  font-family: var(--font-sans);
  font-size: 18px;
  line-height: 1.8;
  letter-spacing: 0;
  color: var(--muted);
}

/* ---------- output ---------- */
.out {
  background:
    radial-gradient(70% 60% at 85% 0%, rgba(var(--accent-rgb), 0.1), transparent 60%),
    var(--bg2);
}

.out-grid {
  display: grid;
  grid-template-columns: 1.04fr 1fr;
  gap: 22px;
}

.out-still,
.out-clip {
  position: relative;
  margin: 0;
  border: 1px solid var(--rule-strong);
  border-radius: 18px;
  overflow: hidden;
  background: #000;
  aspect-ratio: 4 / 5;
}

.out-still img,
.out-clip video {
  width: 100%;
  height: 100%;
  object-fit: cover;
  transition: transform 0.9s var(--ease);
}

.out-still:hover img {
  transform: scale(1.035);
}

.out-still figcaption,
.out-clip figcaption {
  position: absolute;
  left: 0;
  right: 0;
  bottom: 0;
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  padding: 26px 22px 18px;
  background: linear-gradient(180deg, transparent, rgba(0, 0, 0, 0.86));
  color: #fff;
  font-size: 14.5px;
  letter-spacing: 0.02em;
  pointer-events: none;
}

.out-still figcaption b,
.out-clip figcaption b {
  font-size: 17px;
  font-weight: 600;
}

.out-still figcaption span,
.out-clip figcaption span {
  font-family: var(--font-mono);
  font-size: 12.5px;
  color: rgba(255, 255, 255, 0.72);
}

.out-note {
  grid-column: 1 / -1;
  display: grid;
  grid-template-columns: 190px minmax(0, 1fr);
  gap: 30px;
  align-items: start;
  margin-top: 14px;
  padding: 26px 0 0;
  border-top: 1px solid var(--rule);
}

.out-note p {
  font-size: 18px;
  color: var(--muted);
  line-height: 1.85;
}

/* ---------- pipeline ---------- */
.flow {
  position: relative;
  display: grid;
  grid-template-columns: repeat(6, 1fr);
  border-top: 1px solid var(--rule-strong);
}

.flow-step {
  position: relative;
  padding: 38px 24px 0 0;
}

.flow-dot {
  position: absolute;
  top: -7px;
  left: 0;
  width: 13px;
  height: 13px;
  border-radius: 50%;
  background: linear-gradient(135deg, var(--accent), var(--accent2));
  box-shadow: 0 0 0 4px rgba(var(--accent-rgb), 0.14), 0 0 18px rgba(var(--accent2-rgb), 0.55);
}

.flow-step em {
  font-family: var(--font-mono);
  font-style: normal;
  font-size: 13px;
  letter-spacing: 0.16em;
  color: var(--accent);
}

.flow-step h3 {
  margin-top: 12px;
  font-size: 22px;
}

.flow-step p {
  margin-top: 10px;
  font-size: 16.5px;
  line-height: 1.75;
  color: var(--muted);
}

.flow-caps {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 26px;
  margin-top: 66px;
}

.flow-cap {
  padding-left: 22px;
  border-left: 1px solid var(--rule-strong);
}

.flow-cap h4 {
  margin-top: 12px;
  font-size: 21px;
}

.flow-cap p {
  margin-top: 10px;
  font-size: 17px;
  line-height: 1.8;
  color: var(--muted);
}

/* ---------- modes ---------- */
.modes {
  padding-bottom: 0;
}

.mode {
  padding: 24px 0;
  transition: background 0.4s ease;
}

.mode:nth-of-type(even) {
  background: var(--bg2);
  padding: 76px 0;
  margin: 40px 0;
  border-top: 1px solid var(--rule);
  border-bottom: 1px solid var(--rule);
}

.mode:nth-of-type(odd) {
  padding: 76px 0;
}

.mode-inner {
  display: grid;
  grid-template-columns: 0.92fr 1.08fr;
  gap: 70px;
  align-items: center;
}

.mode.flip .mode-copy {
  order: 2;
}

.mode.flip .mode-media {
  order: 1;
}

.mode-copy h3 {
  margin-top: 18px;
  font-size: clamp(30px, 3.4vw, 46px);
  line-height: 1.12;
}

.mode-no {
  display: block;
  margin-bottom: 8px;
  font-family: var(--font-mono);
  font-size: 14px;
  letter-spacing: 0.24em;
  color: transparent;
  -webkit-text-stroke: 1px rgba(var(--accent-rgb), 0.7);
}

.mode-desc {
  margin-top: 18px;
  font-size: 18.5px;
  line-height: 1.9;
  color: var(--muted);
}

.mode-copy ul {
  display: grid;
  gap: 13px;
  margin-top: 26px;
}

.mode-copy li {
  position: relative;
  padding-left: 30px;
  font-size: 17px;
  line-height: 1.75;
  color: var(--ink);
}

.mode-copy li::before {
  content: '';
  position: absolute;
  left: 2px;
  top: 9px;
  width: 7px;
  height: 13px;
  border-right: 2px solid var(--accent2);
  border-bottom: 2px solid var(--accent2);
  transform: rotate(42deg);
}

.mode-media {
  position: relative;
  margin: 0;
  border: 1px solid var(--rule-strong);
  border-radius: 18px;
  overflow: hidden;
  background: var(--surface);
  box-shadow: 0 34px 80px rgba(0, 0, 0, 0.42);
}

.tv[data-theme='light'] .mode-media {
  box-shadow: 0 30px 70px rgba(16, 30, 60, 0.16);
}

.mode-media img {
  width: 100%;
  height: auto;
  transition: transform 0.8s var(--ease);
}

.mode-media:hover img {
  transform: scale(1.025);
}

.mode-media figcaption {
  padding: 16px 20px 18px;
  border-top: 1px solid var(--rule);
  background: var(--surface-1);
  font-size: 14.5px;
  line-height: 1.7;
  color: var(--muted);
}

.base-row {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 0;
  margin-top: 30px;
  padding: 70px 0 0;
  border-top: 1px solid var(--rule);
}

.base-cell {
  padding: 0 24px 0 0;
}

.base-no {
  font-family: var(--font-mono);
  font-size: 13px;
  letter-spacing: 0.18em;
  color: var(--accent);
}

.base-cell h4 {
  margin-top: 10px;
  font-size: 19px;
}

.base-cell p {
  margin-top: 8px;
  font-size: 16.5px;
  color: var(--muted);
}

/* ---------- bento ---------- */
.bento {
  display: grid;
  grid-template-columns: 1.12fr 0.88fr;
  gap: 20px;
}

.bento-card {
  position: relative;
  overflow: hidden;
  padding: 40px 38px;
  border: 1px solid var(--rule);
  border-radius: 20px;
  background: linear-gradient(155deg, var(--surface-1), transparent 58%);
  transition: transform 0.3s var(--ease), border-color 0.3s, box-shadow 0.3s;
}

.bento-card.wide {
  grid-row: span 2;
  display: flex;
  flex-direction: column;
  background:
    radial-gradient(90% 80% at 100% 0%, rgba(var(--accent-rgb), 0.14), transparent 60%),
    linear-gradient(155deg, var(--surface-1), transparent 58%);
}

/* 主卡底部：实体隔离关系图，填满跨行留下的空间并强化「防穿帮」主题 */
.entity-map {
  margin-top: 222px;
  padding-top: 36px;
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.entity-entities {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 12px;
}

.entity-node {
  position: relative;
  padding: 18px 10px 16px;
  text-align: center;
  border: 1px solid var(--rule-strong);
  border-radius: 14px;
  background: var(--surface-1);
  font-family: var(--font-serif);
  font-size: clamp(15px, 1.5vw, 19px);
  color: var(--ink);
}

.entity-node::before {
  content: '';
  display: block;
  width: 8px;
  height: 8px;
  margin: 0 auto 10px;
  border-radius: 50%;
  background: var(--accent2);
  box-shadow: 0 0 0 4px rgba(var(--accent2-rgb), 0.15), 0 0 16px rgba(var(--accent2-rgb), 0.45);
}

.entity-node::after {
  content: '↓';
  position: absolute;
  left: 50%;
  bottom: -26px;
  transform: translateX(-50%);
  font-family: var(--font-mono);
  font-size: 17px;
  color: var(--dim);
}

.entity-join {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 14px;
  margin-top: 22px;
}

.entity-join::before,
.entity-join::after {
  content: '';
  flex: 1;
  height: 1px;
  background: linear-gradient(90deg, transparent, var(--rule-strong), transparent);
}

.entity-join span {
  flex: none;
  font-family: var(--font-mono);
  font-size: 12.5px;
  letter-spacing: 0.08em;
  color: var(--accent2);
}

.entity-shot {
  align-self: center;
  min-width: 62%;
  padding: 16px 20px;
  text-align: center;
  border: 1px solid rgba(var(--accent-rgb), 0.42);
  border-radius: 14px;
  background: linear-gradient(110deg, rgba(var(--accent-rgb), 0.12), rgba(var(--accent2-rgb), 0.08));
  font-family: var(--font-serif);
  font-size: clamp(16px, 1.7vw, 21px);
  color: var(--ink);
  box-shadow: 0 12px 32px rgba(var(--bg-rgb), 0.3);
}

.bento-card:hover {
  transform: translateY(-4px);
  border-color: rgba(var(--accent-rgb), 0.4);
  box-shadow: 0 26px 60px rgba(var(--bg-rgb), 0.5);
}

.bento-card h3 {
  margin-top: 16px;
  font-size: clamp(22px, 2vw, 28px);
}

.bento-card > p {
  margin-top: 12px;
  font-size: 17.5px;
  line-height: 1.85;
  color: var(--muted);
}

.bento-card dl {
  display: grid;
  gap: 18px;
  margin: 28px 0 0;
}

.bento-card dt {
  font-family: var(--font-mono);
  font-size: 13.5px;
  letter-spacing: 0.1em;
  color: var(--accent2);
}

.bento-card dd {
  margin: 6px 0 0;
  font-size: 17px;
  line-height: 1.8;
  color: var(--ink);
}

/* ---------- compare ---------- */
.compare {
  background: var(--bg2);
}

.table-wrap {
  overflow: auto;
  border: 1px solid var(--rule);
  border-radius: 20px;
  background: var(--bg);
}

.tv table {
  width: 100%;
  min-width: 720px;
  border-collapse: collapse;
  font-size: 17px;
  color: var(--ink);
}

.tv th,
.tv td {
  padding: 20px 24px;
  text-align: left;
  border-bottom: 1px solid var(--rule);
  vertical-align: top;
  line-height: 1.7;
}

.tv thead th {
  background: linear-gradient(100deg, rgba(var(--accent-rgb), 0.14), rgba(var(--accent2-rgb), 0.08));
  font-family: var(--font-mono);
  font-size: 14px;
  letter-spacing: 0.1em;
  text-transform: uppercase;
  color: var(--ink);
  font-weight: 500;
}

.tv tbody tr {
  transition: background 0.2s;
}

.tv tbody tr:hover {
  background: rgba(var(--accent-rgb), 0.05);
}

.tv tbody tr:last-child td {
  border-bottom: 0;
}

.tv td:first-child {
  width: 22%;
  font-weight: 600;
}

.tv td:nth-child(2) {
  color: var(--dim);
}

.tv td:nth-child(3) {
  color: var(--ink);
}

.mark {
  margin-right: 8px;
  color: var(--accent2);
  font-size: 12px;
}

/* ---------- cta band ---------- */
.cta-band {
  padding: 110px 0;
}

.cta-band-inner {
  position: relative;
  overflow: hidden;
  padding: clamp(46px, 6vw, 82px);
  border: 1px solid var(--rule-strong);
  border-radius: 28px;
  background:
    radial-gradient(80% 120% at 0% 0%, rgba(var(--accent-rgb), 0.22), transparent 58%),
    radial-gradient(70% 120% at 100% 100%, rgba(var(--accent2-rgb), 0.18), transparent 58%),
    var(--surface);
  box-shadow: 0 40px 100px rgba(0, 0, 0, 0.4);
}

.cta-band-inner::before {
  content: '';
  position: absolute;
  right: -140px;
  top: -140px;
  width: 420px;
  height: 420px;
  border-radius: 50%;
  border: 1px solid rgba(var(--accent-rgb), 0.25);
  box-shadow: 0 0 120px rgba(var(--accent-rgb), 0.18) inset;
  pointer-events: none;
}

.cta-band-inner h2 {
  margin-top: 20px;
  font-size: clamp(30px, 3.8vw, 52px);
  line-height: 1.16;
}

.cta-band-inner > p:not(.kicker) {
  max-width: 640px;
  margin-top: 20px;
  font-size: 19px;
  color: var(--muted);
}

/* ---------- audience ---------- */
.aud {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 20px;
}

.aud-card {
  position: relative;
  padding: 40px;
  border: 1px solid var(--rule);
  border-radius: 20px;
  background: linear-gradient(160deg, var(--surface-1), transparent 65%);
  transition: transform 0.3s var(--ease), border-color 0.3s, box-shadow 0.3s;
}

.aud-card:hover {
  transform: translateY(-4px);
  border-color: rgba(var(--accent2-rgb), 0.4);
  box-shadow: 0 26px 60px rgba(var(--bg-rgb), 0.45);
}

.aud-no {
  font-family: var(--font-mono);
  font-size: 13px;
  letter-spacing: 0.2em;
  color: var(--dim);
}

.aud-card h3 {
  margin-top: 16px;
  font-size: clamp(23px, 2.2vw, 29px);
}

.aud-card p {
  margin-top: 12px;
  font-size: 17.5px;
  line-height: 1.85;
  color: var(--muted);
}

.aud-tag {
  display: inline-block;
  margin-top: 22px;
  padding: 6px 14px;
  border: 1px solid var(--rule-strong);
  border-radius: 999px;
  font-family: var(--font-mono);
  font-size: 12.5px;
  letter-spacing: 0.1em;
  color: var(--accent2);
}

/* ---------- steps ---------- */
.steps-sec {
  background: var(--bg2);
}

.steps {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  border-top: 1px solid var(--rule-strong);
}

.step {
  position: relative;
  padding: 40px 26px 0 0;
}

.step-n {
  font-family: var(--font-mono);
  font-size: 13px;
  letter-spacing: 0.18em;
  color: var(--accent);
}

.step h3 {
  margin-top: 14px;
  font-size: 22px;
}

.step p {
  margin-top: 10px;
  font-size: 17px;
  line-height: 1.8;
  color: var(--muted);
}

.steps-sec .hero-actions {
  margin-top: 46px;
}

/* ---------- faq ---------- */
.faq-grid {
  display: grid;
  grid-template-columns: 0.82fr 1.18fr;
  gap: 72px;
  align-items: start;
}

.faq-sec .sec-head {
  position: sticky;
  top: calc(var(--nav-h) + 40px);
  margin-bottom: 0;
}

.faq {
  border-top: 1px solid var(--rule);
}

.tv details {
  border-bottom: 1px solid var(--rule);
}

.tv summary {
  list-style: none;
  cursor: pointer;
  padding: 24px 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
  font-size: 19px;
  font-weight: 600;
  color: var(--ink);
  transition: color 0.2s;
}

.tv summary:hover {
  color: var(--accent);
}

.tv summary::-webkit-details-marker {
  display: none;
}

.tv summary::after {
  content: '+';
  flex: none;
  width: 30px;
  height: 30px;
  display: grid;
  place-items: center;
  border: 1px solid var(--rule-strong);
  border-radius: 50%;
  color: var(--accent);
  font-family: var(--font-mono);
  font-size: 16px;
  font-weight: 400;
}

.tv details[open] summary::after {
  content: '−';
  background: rgba(var(--accent-rgb), 0.12);
  border-color: var(--accent);
}

.tv details p {
  padding: 0 0 26px;
  max-width: 760px;
  color: var(--muted);
  font-size: 17px;
  line-height: 1.9;
}

/* ---------- final ---------- */
.final {
  position: relative;
  min-height: 86vh;
  display: flex;
  align-items: center;
  padding: 130px 0;
  text-align: center;
  overflow: hidden;
  border-top: 1px solid var(--rule);
  scroll-margin-top: var(--nav-h);
}

.final-media {
  position: absolute;
  inset: 0;
  z-index: 0;
}

.final-media video {
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: 50% 30%;
  filter: brightness(0.42) saturate(0.8);
  transform: scale(1.05);
}

.final-fade {
  position: absolute;
  inset: 0;
  background:
    radial-gradient(70% 60% at 50% 50%, rgba(var(--accent-rgb), 0.16), transparent 70%),
    linear-gradient(180deg, var(--bg) 0%, rgba(var(--bg-rgb), 0.6) 40%, rgba(var(--bg-rgb), 0.8) 70%, var(--bg) 100%);
}

.tv[data-theme='light'] .final-media video {
  filter: brightness(0.9) saturate(0.6);
}

.tv[data-theme='light'] .final-fade {
  background:
    radial-gradient(70% 60% at 50% 50%, rgba(var(--accent-rgb), 0.12), transparent 70%),
    linear-gradient(180deg, var(--bg) 0%, rgba(var(--bg-rgb), 0.86) 40%, rgba(var(--bg-rgb), 0.94) 72%, var(--bg) 100%);
}

.final-inner {
  position: relative;
  z-index: 1;
  max-width: 1180px;
  margin: 0 auto;
  padding: 0 32px;
}

.final-logo {
  width: 64px;
  height: 64px;
  margin: 0 auto 26px;
  border-radius: 24%;
  object-fit: contain;
  box-shadow: 0 0 0 1px var(--rule-strong), 0 18px 46px rgba(0, 0, 0, 0.45);
}

.final .kicker {
  justify-content: center;
}

.final .kicker::before {
  display: none;
}

.final h2 {
  margin-top: 22px;
  font-size: clamp(36px, 4.4vw, 62px);
  line-height: 1.16;
  letter-spacing: -0.03em;
  color: var(--hero-ink);
}

.final-inner > p:not(.kicker):not(.contact) {
  margin-top: 22px;
  font-size: 19.5px;
  color: var(--muted);
}

.final .hero-actions {
  margin-top: 36px;
}

.contact {
  margin-top: 32px;
  font-family: var(--font-mono);
  font-size: 14px;
  letter-spacing: 0.06em;
  color: var(--dim);
}

/* ---------- footer ---------- */
.tv :deep(footer) {
  position: relative;
  z-index: 1;
  border-top: 1px solid var(--rule);
  background: var(--bg);
  padding: 44px 24px 30px;
  color: var(--muted);
  font-size: 15.5px;
}

.tv :deep(footer > div),
.tv :deep(footer p) {
  color: var(--muted);
}

.tv :deep(footer a),
.tv :deep(footer button) {
  color: var(--muted);
  transition: color 0.2s;
}

.tv :deep(footer a:hover),
.tv :deep(footer button:hover) {
  color: var(--ink);
}

.tv :deep(footer .text-sm) {
  font-size: 15px;
}

.tv :deep(footer .text-xs) {
  font-size: 14px;
  color: var(--dim);
}

/* ---------- motion ---------- */
.reveal-target {
  opacity: 0;
  transform: translateY(26px);
  transition: opacity 0.85s ease, transform 0.85s var(--ease);
}

.reveal-target.is-visible {
  opacity: 1;
  transform: none;
}

@media (max-width: 1120px) {
  .flow {
    grid-template-columns: repeat(3, 1fr);
    row-gap: 40px;
    border-top: 0;
  }
  .flow-step {
    padding-top: 26px;
    border-top: 1px solid var(--rule-strong);
  }
  .flow-dot {
    top: -7px;
  }
  .mode-inner {
    gap: 44px;
  }
  .hero-inner {
    gap: 36px;
  }
  .hero-title {
    font-size: clamp(40px, 4.6vw, 64px);
  }
}

@media (max-width: 960px) {
  .nav-links {
    display: none;
  }
  .hero {
    min-height: 86vh;
  }
  .hero-inner {
    grid-template-columns: minmax(0, 1fr);
    gap: 54px;
  }
  .hero-reel {
    justify-self: center;
    max-width: 400px;
    padding-right: 0;
  }
  .reel-chip-a {
    left: -20px;
  }
  .reel-chip-b {
    right: -14px;
  }
  .hero-facts {
    flex-wrap: wrap;
    gap: 18px 0;
  }
  .hero-facts li {
    flex: 1 1 40%;
  }
  .hero-facts li:nth-child(2) {
    border-right: 0;
  }
  .showcase {
    margin-top: -80px;
  }
  .out-grid {
    grid-template-columns: 1fr;
  }
  .out-note {
    grid-template-columns: 1fr;
    gap: 12px;
  }
  .mode-inner,
  .mode.flip .mode-copy,
  .mode.flip .mode-media {
    grid-template-columns: 1fr;
    order: 0;
  }
  .mode-copy {
    order: 1 !important;
  }
  .mode-media {
    order: 2 !important;
  }
  .bento {
    grid-template-columns: 1fr;
  }
  .bento-card.wide {
    grid-row: auto;
  }
  .steps,
  .base-row {
    grid-template-columns: 1fr 1fr;
    row-gap: 34px;
  }
  .faq-grid {
    grid-template-columns: 1fr;
    gap: 36px;
  }
  .faq-sec .sec-head {
    position: static;
  }
}

@media (max-width: 720px) {
  .tv {
    font-size: 17px;
  }
  .tv .wrap {
    padding: 0 20px;
  }
  .sec {
    padding: 82px 0;
  }
  .sec-head {
    margin-bottom: 44px;
  }
  .sec-head > p:not(.kicker) {
    font-size: 18px;
  }
  .hero {
    min-height: 92vh;
    padding-top: calc(var(--nav-h) + 70px);
    padding-bottom: 110px;
  }
  .hero-sub {
    font-size: 18px;
  }
  .hero-facts li {
    min-width: 120px;
  }
  .hero-facts b {
    font-size: 26px;
  }
  .hero-facts span {
    font-size: 14px;
  }
  .hero-reel {
    max-width: 340px;
  }
  .reel-card {
    transform: none;
  }
  .reel-chip {
    padding: 9px 12px;
  }
  .reel-chip-a {
    left: -8px;
    bottom: 70px;
  }
  .reel-chip-b {
    right: -8px;
    top: 60px;
  }
  .showcase {
    margin-top: -60px;
  }
  .showcase-tag {
    display: none;
  }
  .showcase-bar {
    font-size: 12px;
  }
  .ticker-track span {
    font-size: 17px;
  }
  .why-item {
    grid-template-columns: 64px minmax(0, 1fr);
    gap: 18px;
    padding: 28px 4px;
  }
  .why-idx {
    font-size: 34px;
  }
  .why-tag {
    display: none;
  }
  .why-quote {
    padding-left: 20px;
  }
  .flow {
    grid-template-columns: 1fr;
    row-gap: 0;
  }
  .flow-step {
    padding: 26px 0;
    border-top: 1px solid var(--rule);
  }
  .flow-caps,
  .aud {
    grid-template-columns: 1fr;
  }
  .flow-caps {
    margin-top: 44px;
    gap: 30px;
  }
  .steps,
  .base-row {
    grid-template-columns: 1fr;
  }
  .step {
    padding: 26px 0;
    border-top: 1px solid var(--rule);
  }
  .steps {
    border-top: 0;
  }
  .bento-card,
  .aud-card {
    padding: 30px 24px;
  }
  .cta-band-inner {
    border-radius: 20px;
  }
  .tv table {
    font-size: 15.5px;
  }
  .nav-login {
    display: none;
  }
  .btn {
    width: 100%;
    justify-content: center;
  }
  .final {
    min-height: 74vh;
    padding: 96px 0;
  }
}

@media (max-width: 560px) {
  .nav-actions {
    gap: 8px;
  }
  .nav-actions :deep(.nav-locale > button) {
    padding: 4px 6px;
  }
  .brand-text small {
    display: none;
  }
  .nav-cta {
    padding: 9px 16px;
    font-size: 14px;
  }
  .brand-logo {
    width: 28px;
    height: 28px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .ticker-track,
  .btn-solid::after,
  .hero-eyebrow .live,
  .showcase-bar .rec i {
    animation: none !important;
  }
  .reveal-target {
    opacity: 1;
    transform: none;
    transition: none;
  }
  .bento-card:hover,
  .aud-card:hover,
  .out-still:hover img,
  .mode-media:hover img {
    transform: none;
  }
}
</style>
