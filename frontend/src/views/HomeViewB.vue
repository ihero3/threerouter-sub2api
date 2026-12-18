<template>
  <div class="tv" :data-theme="pageTheme">
    <div class="scroll-progress" :style="{ transform: `scaleX(${progress / 100})` }"></div>

    <nav class="nav" :class="{ solid: navScrolled }">
      <div class="wrap nav-inner">
        <a class="brand" href="#top" :aria-label="brandName">
          <img class="brand-logo" :src="siteLogo || '/logo.webp'" :alt="brandName + ' Logo'" />
          <span class="brand-text"><b>{{ brandName }}</b><small>{{ t('siteB.brand.sub') }}</small></span>
        </a>
        <div class="nav-links">
          <a href="#why">{{ t('siteB.nav.why') }}</a>
          <a href="#pipeline">{{ t('siteB.nav.pipeline') }}</a>
          <a href="#modes">{{ t('siteB.nav.modes') }}</a>
          <a href="#caps">{{ t('siteB.nav.caps') }}</a>
          <a href="#open">{{ t('siteB.nav.open') }}</a>
          <a href="#faq">{{ t('siteB.nav.faq') }}</a>
        </div>
        <div class="nav-actions">
          <LocaleSwitcher v-if="showLanguageSwitcher" class="nav-locale" />
          <router-link :to="dashboardPath" class="nav-login">{{ isAuthenticated ? t('siteB.nav.dashboard') : t('siteB.nav.login') }}</router-link>
          <button
            class="theme-toggle"
            type="button"
            :aria-label="pageTheme === 'dark' ? t('siteB.nav.toLight') : t('siteB.nav.toDark')"
            :title="pageTheme === 'dark' ? t('siteB.nav.toLight') : t('siteB.nav.toDark')"
            @click="toggleTheme"
          >
            <svg class="ico-sun" viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41" /></svg>
            <svg class="ico-moon" viewBox="0 0 24 24" aria-hidden="true"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z" /></svg>
          </button>
          <router-link class="nav-cta" to="/login">{{ t('siteB.nav.cta') }} <span aria-hidden="true">→</span></router-link>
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
            <h1 class="hero-title">{{ t('siteB.hero.titleA') }}<span class="grad">{{ t('siteB.hero.titleGrad') }}</span></h1>
            <p class="hero-sub">{{ t('siteB.hero.sub') }}</p>
            <div class="hero-actions">
              <router-link class="btn btn-solid" to="/login">{{ t('siteB.hero.cta') }} <span aria-hidden="true">→</span></router-link>
              <a class="btn btn-line" href="#pipeline">{{ t('siteB.hero.pipeline') }}</a>
            </div>
            <ul class="hero-flags">
              <li>
                <a class="hero-flag" href="https://github.com/ihero3/deepseek-harness" target="_blank" rel="noopener">
                  <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M12 .8a11.2 11.2 0 0 0-3.54 21.83c.56.1.77-.24.77-.54v-1.9c-3.12.68-3.78-1.5-3.78-1.5-.51-1.3-1.25-1.64-1.25-1.64-1.02-.7.08-.68.08-.68 1.12.08 1.71 1.15 1.71 1.15 1 1.72 2.63 1.22 3.27.93.1-.72.39-1.22.71-1.5-2.49-.28-5.11-1.24-5.11-5.54 0-1.22.44-2.22 1.15-3-.12-.28-.5-1.42.11-2.96 0 0 .94-.3 3.08 1.15a10.7 10.7 0 0 1 5.6 0c2.14-1.45 3.08-1.15 3.08-1.15.61 1.54.23 2.68.11 2.96.72.78 1.15 1.78 1.15 3 0 4.31-2.63 5.26-5.13 5.53.4.35.76 1.03.76 2.08v3.08c0 .3.2.65.78.54A11.2 11.2 0 0 0 12 .8z" /></svg>
                  <b>{{ t('siteB.hero.flagOpenB') }}</b><span>{{ t('siteB.hero.flagOpenS') }}</span>
                </a>
              </li>
              <li>
                <a class="hero-flag" href="/dsh.html">
                  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3v12" /><path d="M7 10l5 5 5-5" /><path d="M5 21h14" /></svg>
                  <b>{{ t('siteB.hero.flagFreeB') }}</b><span>{{ t('siteB.hero.flagFreeS') }}</span>
                </a>
              </li>
            </ul>
            <ul class="hero-facts">
              <li><b>4</b><span>{{ t('siteB.hero.factModels') }}</span></li>
              <li><b>6</b><span>{{ t('siteB.hero.factSteps') }}</span></li>
              <li><b>0</b><span>{{ t('siteB.hero.factConfig') }}</span></li>
              <li><b>{{ t('siteB.hero.factLocalN') }}</b><span>{{ t('siteB.hero.factLocal') }}</span></li>
            </ul>
          </div>

          <div class="hero-reel">
            <div class="reel-card">
              <img src="/media/site-b/still-01.jpg" :alt="t('siteB.reel.alt')" width="1000" height="1333" fetchpriority="high" />
              <span class="reel-scrim"></span>
              <div class="reel-top">
                <span class="reel-badge"><i></i>SAMPLE OUTPUT</span>
                <span class="reel-ep">{{ t('siteB.reel.ep') }}</span>
              </div>
              <a class="reel-play" href="#output" :aria-label="t('siteB.reel.playAria')">
                <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M8 5.5v13l10.5-6.5z" /></svg>
              </a>
              <div class="reel-caption">
                <div><b>{{ t('siteB.reel.shotTitle') }}</b><span>{{ t('siteB.reel.shotSub') }}</span></div>
                <span class="reel-spec">1152×1536</span>
              </div>
            </div>
            <div class="reel-chip reel-chip-a">
              <i></i>
              <div><b>{{ t('siteB.reel.chipTitle') }}</b><small>{{ t('siteB.reel.chipSub') }}</small></div>
            </div>
            <div class="reel-chip reel-chip-b">
              <b>{{ t('siteB.reel.chipStepsN') }}</b><small>{{ t('siteB.reel.chipStepsSub') }}</small>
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
              <span class="path">{{ t('siteB.showcase.path') }}</span>
              <span class="rec"><i></i>REC</span>
            </div>
            <img
              src="/media/site-b/shot-script1.jpg"
              :alt="t('siteB.showcase.alt')"
              width="1760"
              height="1280"
              loading="eager"
            />
            <div class="showcase-tag"><b>{{ t('siteB.showcase.tagTitle') }}</b><span>{{ t('siteB.showcase.tagSub') }}</span></div>
          </div>
          <div class="promo-slot"><PromoBanner /></div>
        </div>
      </section>

      <!-- 流动字幕 -->
      <div class="ticker" aria-hidden="true">
        <div class="ticker-track">
          <template v-for="n in 2" :key="n">
            <span>{{ t('siteB.ticker.a') }}</span><i>◆</i><span>{{ t('siteB.ticker.b') }}</span><i>◆</i><span>{{ t('siteB.ticker.c') }}</span><i>◆</i><span>{{ t('siteB.ticker.d') }}</span><i>◆</i><span>{{ t('siteB.ticker.e') }}</span><i>◆</i><span>{{ t('siteB.ticker.f') }}</span><i>◆</i><span>{{ t('siteB.ticker.g') }}</span><i>◆</i><span>{{ t('siteB.ticker.h') }}</span><i>◆</i>
          </template>
        </div>
      </div>

      <!-- WHY -->
      <section id="why" class="sec">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">{{ t('siteB.why.kicker') }}</p>
            <h2>{{ t('siteB.why.titleA') }}<em>{{ t('siteB.why.titleEm') }}</em></h2>
            <p>{{ t('siteB.why.sub') }}</p>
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
            {{ t('siteB.why.quote') }}
            <small>{{ t('siteB.why.quoteSub') }}</small>
          </blockquote>
        </div>
      </section>

      <!-- PIPELINE -->
      <section id="pipeline" class="sec pipeline">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">{{ t('siteB.pipeline.kicker') }}</p>
            <h2>{{ t('siteB.pipeline.title') }}</h2>
            <p>{{ t('siteB.pipeline.sub') }}</p>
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
            <p class="kicker">{{ t('siteB.output.kicker') }}</p>
            <h2>{{ t('siteB.output.title') }}</h2>
            <p>{{ t('siteB.output.sub') }}</p>
          </header>
          <div class="out-grid">
            <figure class="out-still">
              <img src="/media/site-b/still-01.jpg" :alt="t('siteB.output.stillAlt')" width="1000" height="1333" loading="lazy" />
              <figcaption><b>{{ t('siteB.output.stillLabel') }}</b><span>{{ t('siteB.output.stillSpec') }}</span></figcaption>
            </figure>
            <figure class="out-clip">
              <video src="/media/site-b/clip-01.mp4" poster="/media/site-b/poster-01.jpg" controls playsinline preload="metadata"></video>
              <figcaption><b>{{ t('siteB.output.clipLabel') }}</b><span>{{ t('siteB.output.clipSpec') }}</span></figcaption>
            </figure>
            <div class="out-note">
              <span class="kicker">{{ t('siteB.output.noteKicker') }}</span>
              <p>{{ t('siteB.output.note') }}</p>
            </div>
          </div>
        </div>
      </section>


      <!-- MODES -->
      <section id="modes" class="sec modes">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">{{ t('siteB.modes.kicker') }}</p>
            <h2>{{ t('siteB.modes.title') }}</h2>
            <p>{{ t('siteB.modes.sub') }}</p>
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
            <p class="kicker">{{ t('siteB.caps.kicker') }}</p>
            <h2>{{ t('siteB.caps.title') }}</h2>
            <p>{{ t('siteB.caps.sub') }}</p>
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
                  <span class="entity-node">{{ t('siteB.caps.entityChar') }}</span>
                  <span class="entity-node">{{ t('siteB.caps.entityProp') }}</span>
                  <span class="entity-node">{{ t('siteB.caps.entityScene') }}</span>
                </div>
                <div class="entity-join"><span>{{ t('siteB.caps.entityJoin') }}</span></div>
                <div class="entity-shot">{{ t('siteB.caps.entityShot') }}</div>
              </div>
            </article>
          </div>
        </div>
      </section>

      <!-- COMPARE -->
      <section id="compare" class="sec compare">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">{{ t('siteB.compare.kicker') }}</p>
            <h2>{{ t('siteB.compare.title') }}</h2>
            <p>{{ t('siteB.compare.sub') }}</p>
          </header>
          <div class="table-wrap">
            <table class="matrix">
              <thead>
                <tr><th scope="col">{{ t('siteB.compare.th1') }}</th><th scope="col">{{ t('siteB.compare.th2') }}</th><th scope="col">{{ t('siteB.compare.th3') }}</th></tr>
              </thead>
              <tbody>
                <tr><td>{{ t('siteB.compare.r1a') }}</td><td>{{ t('siteB.compare.r1b') }}</td><td><span class="mark">●</span> {{ t('siteB.compare.r1c') }}</td></tr>
                <tr><td>{{ t('siteB.compare.r2a') }}</td><td>{{ t('siteB.compare.r2b') }}</td><td><span class="mark">●</span> {{ t('siteB.compare.r2c') }}</td></tr>
                <tr><td>{{ t('siteB.compare.r3a') }}</td><td>{{ t('siteB.compare.r3b') }}</td><td><span class="mark">●</span> {{ t('siteB.compare.r3c') }}</td></tr>
                <tr><td>{{ t('siteB.compare.r4a') }}</td><td>{{ t('siteB.compare.r4b') }}</td><td><span class="mark">●</span> {{ t('siteB.compare.r4c') }}</td></tr>
                <tr><td>{{ t('siteB.compare.r5a') }}</td><td>{{ t('siteB.compare.r5b') }}</td><td><span class="mark">●</span> {{ t('siteB.compare.r5c') }}</td></tr>
                <tr><td>{{ t('siteB.compare.r6a') }}</td><td>{{ t('siteB.compare.r6b') }}</td><td><span class="mark">●</span> {{ t('siteB.compare.r6c') }}</td></tr>
              </tbody>
            </table>
          </div>
        </div>
      </section>

      <!-- OPEN SOURCE & FREE -->
      <section id="open" class="sec open">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">{{ t('siteB.open.kicker') }}</p>
            <h2>{{ t('siteB.open.titleA') }}<em>{{ t('siteB.open.titleEm1') }}</em>{{ t('siteB.open.titleMid') }}<em class="em-teal">{{ t('siteB.open.titleEm2') }}</em>{{ t('siteB.open.titleTail') }}</h2>
            <p>{{ t('siteB.open.sub') }}</p>
          </header>
          <div class="open-board">
            <article class="open-panel open-source">
              <span class="open-ghost" aria-hidden="true">{{ t('siteB.open.ghostSrc') }}</span>
              <p class="kicker">{{ t('siteB.open.srcKicker') }}</p>
              <h3>{{ t('siteB.open.srcTitle') }}</h3>
              <p>{{ t('siteB.open.srcDesc') }}</p>
              <div class="repo-bar">
                <span class="repo-dots" aria-hidden="true"><i></i><i></i><i></i></span>
                <code>github.com/ihero3/deepseek-harness</code>
                <span class="repo-license">MIT</span>
              </div>
              <ul class="open-points">
                <li><b>{{ t('siteB.open.srcP1b') }}</b><span>{{ t('siteB.open.srcP1s') }}</span></li>
                <li><b>{{ t('siteB.open.srcP2b') }}</b><span>{{ t('siteB.open.srcP2s') }}</span></li>
                <li><b>{{ t('siteB.open.srcP3b') }}</b><span>{{ t('siteB.open.srcP3s') }}</span></li>
              </ul>
              <div class="open-foot">
                <a class="open-link" href="https://github.com/ihero3/deepseek-harness" target="_blank" rel="noopener">{{ t('siteB.open.srcLink') }} <span aria-hidden="true">↗</span></a>
              </div>
            </article>

            <article class="open-panel open-free">
              <span class="open-ghost" aria-hidden="true">{{ t('siteB.open.ghostFree') }}</span>
              <p class="kicker">{{ t('siteB.open.freeKicker') }}</p>
              <h3>{{ t('siteB.open.freeTitle') }}</h3>
              <p>{{ t('siteB.open.freeDesc') }}</p>
              <div class="free-zero">
                <b>{{ t('siteB.open.freeZero') }}</b>
                <div>
                  <strong>{{ t('siteB.open.freeZeroB') }}</strong>
                  <span v-if="newUserCredits > 0">{{ t('siteB.open.freePromo', { amount: newUserAmount }) }}</span>
                  <span v-else>{{ t('siteB.open.freeZeroS') }}</span>
                </div>
              </div>
              <ul class="open-points">
                <li><b>{{ t('siteB.open.freeP1b') }}</b><span>{{ t('siteB.open.freeP1s') }}</span></li>
                <li><b>{{ t('siteB.open.freeP2b') }}</b><span>{{ t('siteB.open.freeP2s') }}</span></li>
                <li><b>{{ t('siteB.open.freeP3b') }}</b><span>{{ t('siteB.open.freeP3s') }}</span></li>
              </ul>
              <div class="open-foot">
                <a class="open-link" href="/dsh.html">{{ t('siteB.open.freeLink') }} <span aria-hidden="true">→</span></a>
              </div>
            </article>
          </div>
          <p class="open-fineprint">{{ t('siteB.open.fine1') }}<a href="https://github.com/deepseek-ai/deepseek-harness" target="_blank" rel="noopener">{{ t('siteB.open.fineAnchor') }}</a>{{ t('siteB.open.fine2') }}</p>
        </div>
      </section>

      <!-- MID CTA -->
      <section class="sec cta-band">
        <div class="wrap">
          <div class="cta-band-inner">
            <p class="kicker">{{ t('siteB.cta.kicker') }}</p>
            <h2>{{ t('siteB.cta.title') }}</h2>
            <p>{{ t('siteB.cta.sub') }}</p>
            <div class="hero-actions">
              <router-link class="btn btn-solid" to="/login">{{ t('siteB.cta.primary') }} <span aria-hidden="true">→</span></router-link>
              <a class="btn btn-line" href="#start-steps">{{ t('siteB.cta.secondary') }}</a>
            </div>
          </div>
        </div>
      </section>

      <!-- AUDIENCE -->
      <section id="who" class="sec">
        <div class="wrap">
          <header class="sec-head">
            <p class="kicker">{{ t('siteB.audience.kicker') }}</p>
            <h2>{{ t('siteB.audience.title') }}</h2>
            <p>{{ t('siteB.audience.sub') }}</p>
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
            <p class="kicker">{{ t('siteB.steps.kicker') }}</p>
            <h2>{{ t('siteB.steps.title') }}</h2>
            <p>{{ t('siteB.steps.sub') }}</p>
          </header>
          <div class="steps">
            <div v-for="step in startSteps" :key="step.n" class="step">
              <span class="step-n">{{ step.n }}</span>
              <h3>{{ step.title }}</h3>
              <p>{{ step.desc }}</p>
            </div>
          </div>
          <div class="hero-actions">
            <router-link class="btn btn-solid" to="/login">{{ t('siteB.final.cta') }} <span aria-hidden="true">→</span></router-link>
          </div>
        </div>
      </section>

      <!-- FAQ -->
      <section id="faq" class="sec faq-sec">
        <div class="wrap faq-grid">
          <header class="sec-head">
            <p class="kicker">{{ t('siteB.faq.kicker') }}</p>
            <h2>{{ t('siteB.faq.title') }}</h2>
            <p>{{ t('siteB.faq.sub') }}</p>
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
          <img class="final-logo" :src="siteLogo || '/logo.webp'" :alt="brandName + ' Logo'" loading="lazy" />
          <p class="kicker">{{ t('siteB.final.kicker') }}</p>
          <h2>{{ t('siteB.final.title') }}</h2>
          <p>{{ t('siteB.final.sub') }}</p>
          <div class="hero-actions center">
            <router-link class="btn btn-solid" to="/login">{{ t('siteB.final.cta') }} <span aria-hidden="true">→</span></router-link>
          </div>
          <p class="contact">{{ t('siteB.final.contact') }}</p>
        </div>
      </section>
    </main>

    <PublicSiteFooter />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores'
import { useAuthStore } from '@/stores/auth'
import { useSEO } from '@/composables/useSEO'
import { useLocaleAccess } from '@/composables/useLocaleAccess'
import { usePromoAmounts } from '@/composables/usePromoAmounts'
import { sanitizeUrl } from '@/utils/url'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import PromoBanner from '@/components/common/PromoBanner.vue'
import PublicSiteFooter from '@/components/layout/PublicSiteFooter.vue'

const appStore = useAppStore()
const authStore = useAuthStore()
const { t, locale } = useI18n()
// 后台配置了站点名称时优先使用（仅中文界面；英文界面沿用英文品牌名）。
const configuredSiteName = computed(() => {
  const name = appStore.cachedPublicSettings?.site_name || appStore.siteName || ''
  return name && name !== 'Sub2API' ? name : ''
})
const brandName = computed(() => (locale.value === 'zh' && configuredSiteName.value) || t('siteB.brand.name'))
const { localeSwitcherVisible: showLanguageSwitcher } = useLocaleAccess()
const { newUserCredits, newUserAmount } = usePromoAmounts()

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

const whyCards = computed(() => [
  { k: `01 / ${t('siteB.why.c1Tag')}`, title: t('siteB.why.c1Title'), desc: t('siteB.why.c1Desc') },
  { k: `02 / ${t('siteB.why.c2Tag')}`, title: t('siteB.why.c2Title'), desc: t('siteB.why.c2Desc') },
  { k: `03 / ${t('siteB.why.c3Tag')}`, title: t('siteB.why.c3Title'), desc: t('siteB.why.c3Desc') },
])

const pipeSteps = computed(() => [
  { n: '01', title: t('siteB.pipeline.s1t'), desc: t('siteB.pipeline.s1d') },
  { n: '02', title: t('siteB.pipeline.s2t'), desc: t('siteB.pipeline.s2d') },
  { n: '03', title: t('siteB.pipeline.s3t'), desc: t('siteB.pipeline.s3d') },
  { n: '04', title: t('siteB.pipeline.s4t'), desc: t('siteB.pipeline.s4d') },
  { n: '05', title: t('siteB.pipeline.s5t'), desc: t('siteB.pipeline.s5d') },
  { n: '06', title: t('siteB.pipeline.s6t'), desc: t('siteB.pipeline.s6d') },
])

const pipeCaps = computed(() => [
  { n: t('siteB.pipeline.c1n'), title: t('siteB.pipeline.c1t'), desc: t('siteB.pipeline.c1d') },
  { n: t('siteB.pipeline.c2n'), title: t('siteB.pipeline.c2t'), desc: t('siteB.pipeline.c2d') },
  { n: t('siteB.pipeline.c3n'), title: t('siteB.pipeline.c3t'), desc: t('siteB.pipeline.c3d') },
])

const modes = computed(() => [
  {
    kicker: t('siteB.modes.m1k'),
    title: t('siteB.modes.m1t'),
    desc: t('siteB.modes.m1d'),
    items: [t('siteB.modes.m1i1'), t('siteB.modes.m1i2')],
    image: '/media/site-b/shot-quick.jpg',
    alt: t('siteB.modes.m1alt'),
    width: 1700,
    height: 802,
    caption: t('siteB.modes.m1cap'),
  },
  {
    kicker: t('siteB.modes.m2k'),
    title: t('siteB.modes.m2t'),
    desc: t('siteB.modes.m2d'),
    items: [t('siteB.modes.m2i1'), t('siteB.modes.m2i2'), t('siteB.modes.m2i3')],
    image: '/media/site-b/shot-script-band.jpg',
    alt: t('siteB.modes.m2alt'),
    width: 1780,
    height: 790,
    caption: t('siteB.modes.m2cap'),
  },
  {
    kicker: t('siteB.modes.m3k'),
    title: t('siteB.modes.m3t'),
    desc: t('siteB.modes.m3d'),
    items: [t('siteB.modes.m3i1'), t('siteB.modes.m3i2'), t('siteB.modes.m3i3')],
    image: '/media/site-b/shot-script1.jpg',
    alt: t('siteB.modes.m3alt'),
    width: 2238,
    height: 1257,
    caption: t('siteB.modes.m3cap'),
  },
  {
    kicker: t('siteB.modes.m4k'),
    title: t('siteB.modes.m4t'),
    desc: t('siteB.modes.m4d'),
    items: [t('siteB.modes.m4i1'), t('siteB.modes.m4i2'), t('siteB.modes.m4i3')],
    image: '/media/site-b/shot-timeline.jpg',
    alt: t('siteB.modes.m4alt'),
    width: 1680,
    height: 888,
    caption: t('siteB.modes.m4cap'),
  },
])

const baseItems = computed(() => [
  { n: '01', title: t('siteB.modes.b1t'), desc: t('siteB.modes.b1d') },
  { n: '02', title: t('siteB.modes.b2t'), desc: t('siteB.modes.b2d') },
  { n: '03', title: t('siteB.modes.b3t'), desc: t('siteB.modes.b3d') },
  { n: '04', title: t('siteB.modes.b4t'), desc: t('siteB.modes.b4d') },
])

const caps = computed(() => [
  {
    n: t('siteB.caps.c1n'),
    title: t('siteB.caps.c1t'),
    desc: t('siteB.caps.c1d'),
    rows: [
      { dt: t('siteB.caps.c1r1dt'), dd: t('siteB.caps.c1r1dd') },
      { dt: t('siteB.caps.c1r2dt'), dd: t('siteB.caps.c1r2dd') },
    ],
  },
  {
    n: t('siteB.caps.c2n'),
    title: t('siteB.caps.c2t'),
    desc: t('siteB.caps.c2d'),
    rows: [
      { dt: t('siteB.caps.c2r1dt'), dd: t('siteB.caps.c2r1dd') },
      { dt: t('siteB.caps.c2r2dt'), dd: t('siteB.caps.c2r2dd') },
    ],
  },
  {
    n: t('siteB.caps.c3n'),
    title: t('siteB.caps.c3t'),
    desc: t('siteB.caps.c3d'),
    rows: [
      { dt: t('siteB.caps.c3r1dt'), dd: t('siteB.caps.c3r1dd') },
      { dt: t('siteB.caps.c3r2dt'), dd: t('siteB.caps.c3r2dd') },
    ],
  },
])

const audiences = computed(() => [
  { title: t('siteB.audience.a1t'), desc: t('siteB.audience.a1d'), tag: t('siteB.audience.a1tag') },
  { title: t('siteB.audience.a2t'), desc: t('siteB.audience.a2d'), tag: t('siteB.audience.a2tag') },
  { title: t('siteB.audience.a3t'), desc: t('siteB.audience.a3d'), tag: t('siteB.audience.a3tag') },
  { title: t('siteB.audience.a4t'), desc: t('siteB.audience.a4d'), tag: t('siteB.audience.a4tag') },
])

const startSteps = computed(() => [
  { n: 'STEP 01', title: t('siteB.steps.s1t'), desc: t('siteB.steps.s1d') },
  { n: 'STEP 02', title: t('siteB.steps.s2t'), desc: t('siteB.steps.s2d') },
  { n: 'STEP 03', title: t('siteB.steps.s3t'), desc: t('siteB.steps.s3d') },
  { n: 'STEP 04', title: t('siteB.steps.s4t'), desc: t('siteB.steps.s4d') },
])

const faqs = computed(() => [
  { q: t('siteB.faq.q1'), a: t('siteB.faq.a1') },
  { q: t('siteB.faq.q2'), a: t('siteB.faq.a2') },
  { q: t('siteB.faq.q3'), a: t('siteB.faq.a3') },
  { q: t('siteB.faq.q4'), a: t('siteB.faq.a4') },
  { q: t('siteB.faq.q5'), a: t('siteB.faq.a5') },
  { q: t('siteB.faq.q6'), a: t('siteB.faq.a6') },
  { q: t('siteB.faq.q7'), a: t('siteB.faq.a7') },
  { q: t('siteB.faq.q8'), a: t('siteB.faq.a8') },
])

useSEO({
  title: computed(() => t('siteB.seo.title')),
  description: computed(() => t('siteB.seo.description')),
  keywords: computed(() => t('siteB.seo.keywords')),
  ogType: 'website',
  ogSiteName: computed(() => t('siteB.seo.ogSiteName')),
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
    '.tv .sec-head, .tv .why-list, .tv .why-quote, .tv .showcase-frame, .tv .out-grid, .tv .flow, .tv .flow-caps, .tv .mode, .tv .base-row, .tv .bento, .tv .table-wrap, .tv .open-board, .tv .cta-band-inner, .tv .aud, .tv .steps, .tv .faq-grid',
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
  gap: 24px;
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

/* 首屏信任徽标：开源 / 免费，紧贴主 CTA */
.hero-copy .hero-flags {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 26px;
}

.hero-flag {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 8px 15px;
  border: 1px solid var(--rule-strong);
  border-radius: 999px;
  background: rgba(var(--bg-rgb), 0.42);
  backdrop-filter: blur(10px);
  font-size: 14px;
  line-height: 1.4;
  color: var(--muted);
  transition: transform 0.25s var(--ease), border-color 0.25s, background 0.25s, color 0.25s;
}

.hero-flag b {
  color: var(--ink);
  font-weight: 600;
}

.hero-flag svg {
  flex: none;
  width: 14px;
  height: 14px;
  color: var(--accent2);
}

.hero-flag:hover {
  transform: translateY(-2px);
  color: var(--ink);
  border-color: rgba(var(--accent2-rgb), 0.55);
  background: rgba(var(--accent2-rgb), 0.1);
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

.hero-copy .hero-facts {
  display: flex;
  flex-wrap: wrap;
  gap: 0;
  margin-top: 40px;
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

/* ---------- open source & free ---------- */
.open {
  background:
    radial-gradient(70% 55% at 8% 0%, rgba(var(--accent2-rgb), 0.07), transparent 60%),
    var(--bg);
}

.open .sec-head h2 em.em-teal {
  color: var(--accent2);
}

.open-board {
  display: grid;
  grid-template-columns: 1.04fr 0.96fr;
  border: 1px solid var(--rule-strong);
  border-radius: 28px;
  overflow: hidden;
  background: var(--bg2);
  box-shadow: 0 40px 100px rgba(0, 0, 0, 0.32);
}

.open-panel {
  position: relative;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  padding: clamp(34px, 4.2vw, 56px);
}

.open-panel > *:not(.open-ghost) {
  position: relative;
  z-index: 1;
}

.open-panel + .open-panel {
  border-left: 1px solid var(--rule);
}

.open-panel > .kicker {
  font-size: 13px;
  letter-spacing: 0.2em;
}

.open-source {
  background:
    radial-gradient(85% 70% at 100% 0%, rgba(var(--accent2-rgb), 0.13), transparent 62%),
    linear-gradient(160deg, rgba(var(--accent-rgb), 0.09), transparent 55%);
}

/* 免费面板：全页唯一的大面积高饱和色块，作为本段的视觉锚点 */
.open-free {
  --free-ink: var(--on-accent);
  --free-muted: rgba(4, 18, 26, 0.74);
  --free-line: rgba(4, 18, 26, 0.18);
  color: var(--free-ink);
  background:
    radial-gradient(90% 80% at 100% 100%, rgba(255, 255, 255, 0.22), transparent 55%),
    linear-gradient(135deg, var(--accent), var(--accent2));
}

.tv[data-theme='light'] .open-free {
  --free-ink: #ffffff;
  --free-muted: rgba(255, 255, 255, 0.86);
  --free-line: rgba(255, 255, 255, 0.26);
  background:
    radial-gradient(90% 80% at 100% 100%, rgba(255, 255, 255, 0.2), transparent 55%),
    linear-gradient(135deg, #2458e6, #0a8a7a);
}

.open-panel h3 {
  margin-top: 20px;
  font-size: clamp(25px, 2.4vw, 34px);
  line-height: 1.2;
  letter-spacing: -0.02em;
}

.open-panel > p:not(.kicker) {
  margin-top: 16px;
  font-size: 17px;
  line-height: 1.85;
  color: var(--muted);
}

.open-free > p:not(.kicker) {
  color: var(--free-muted);
}

.open-free .kicker,
.open-free h3 {
  color: var(--free-ink);
}

.open-free .kicker::before {
  background: var(--free-ink);
  opacity: 0.65;
}

.open-ghost {
  position: absolute;
  right: -0.04em;
  bottom: -0.24em;
  z-index: 0;
  font-family: var(--font-serif);
  font-weight: 700;
  font-size: clamp(170px, 19vw, 250px);
  line-height: 1;
  color: transparent;
  -webkit-text-stroke: 1px rgba(var(--accent-rgb), 0.26);
  pointer-events: none;
  user-select: none;
}

.open-free .open-ghost {
  -webkit-text-stroke-color: rgba(4, 18, 26, 0.16);
}

.tv[data-theme='light'] .open-free .open-ghost {
  -webkit-text-stroke-color: rgba(255, 255, 255, 0.24);
}

.repo-bar {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 26px;
  padding: 13px 16px;
  border: 1px solid var(--rule);
  border-radius: 12px;
  background: rgba(var(--bg-rgb), 0.72);
  font-family: var(--font-mono);
  font-size: 13px;
  color: var(--ink);
}

.repo-dots {
  display: inline-flex;
  flex: none;
  gap: 5px;
}

.repo-dots i {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--rule-strong);
}

.repo-bar code {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  font-family: inherit;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ink);
}

.repo-license {
  flex: none;
  padding: 2px 9px;
  border: 1px solid rgba(var(--accent2-rgb), 0.45);
  border-radius: 999px;
  font-size: 11px;
  letter-spacing: 0.14em;
  color: var(--accent2);
}

.free-zero {
  display: flex;
  align-items: center;
  gap: 20px;
  margin-top: 26px;
  padding: 18px 22px;
  border: 1px solid var(--free-line);
  border-radius: 16px;
  background: rgba(255, 255, 255, 0.14);
}

.free-zero b {
  flex: none;
  font-family: var(--font-serif);
  font-size: clamp(50px, 5.4vw, 74px);
  line-height: 0.95;
  letter-spacing: -0.04em;
  color: var(--free-ink);
}

.free-zero div {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.free-zero strong {
  font-size: 16px;
  font-weight: 600;
  color: var(--free-ink);
}

.free-zero span {
  font-size: 14px;
  color: var(--free-muted);
}

.open-panel .open-points {
  margin-top: 26px;
  border-top: 1px solid var(--rule);
}

.open-points li {
  display: grid;
  grid-template-columns: 96px minmax(0, 1fr);
  gap: 18px;
  padding: 13px 0;
  border-bottom: 1px solid var(--rule);
  font-size: 16px;
  line-height: 1.6;
  color: var(--muted);
}

.open-points b {
  font-weight: 600;
  color: var(--ink);
}

.open-free .open-points {
  border-top-color: var(--free-line);
}

.open-free .open-points li {
  border-bottom-color: var(--free-line);
  color: var(--free-muted);
}

.open-free .open-points b {
  color: var(--free-ink);
}

.open-foot {
  margin-top: auto;
  padding-top: 30px;
}

.open-link {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 12px 24px;
  border: 1px solid var(--rule-strong);
  border-radius: 999px;
  background: var(--surface-1);
  font-size: 15px;
  font-weight: 600;
  color: var(--ink);
  transition: transform 0.25s var(--ease), border-color 0.25s, background 0.25s;
}

.open-link:hover {
  transform: translateY(-2px);
  border-color: rgba(var(--accent-rgb), 0.6);
  background: rgba(var(--accent-rgb), 0.12);
}

.open-free .open-link {
  border-color: rgba(4, 18, 26, 0.4);
  background: rgba(4, 18, 26, 0.92);
  color: #ffffff;
}

.open-free .open-link:hover {
  border-color: rgba(4, 18, 26, 0.7);
  background: rgba(4, 18, 26, 1);
}

.tv[data-theme='light'] .open-free .open-link {
  border-color: rgba(255, 255, 255, 0.7);
  background: #ffffff;
  color: #0b3a6b;
}

.tv[data-theme='light'] .open-free .open-link:hover {
  background: #f1f6ff;
}

.open-fineprint {
  margin-top: 22px;
  font-size: 13.5px;
  line-height: 1.85;
  color: var(--dim);
}

.open-fineprint a {
  color: var(--muted);
  text-decoration: underline;
  text-underline-offset: 3px;
}

.open-fineprint a:hover {
  color: var(--ink);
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

@media (max-width: 1020px) {
  .nav-links {
    display: none;
  }
}

@media (max-width: 960px) {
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
  .open-board {
    grid-template-columns: 1fr;
  }
  .open-panel + .open-panel {
    border-left: 0;
    border-top: 1px solid var(--rule);
  }
  .open-ghost {
    font-size: 190px;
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
  .open-panel {
    padding: 30px 22px;
  }
  .open-board {
    border-radius: 20px;
  }
  .open-points li {
    grid-template-columns: 1fr;
    gap: 2px;
  }
  .open-ghost {
    font-size: 150px;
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
