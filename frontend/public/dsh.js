/* 三视创作下载页：中英切换 + 滚动进场。不依赖任何第三方库。 */
const I18N = {
  zh: {
    brand_name: '三视创作',
    nav_modes: '四个模式', nav_open: '开源免费', nav_download: '下载', nav_faq: '常见问题', nav_home: '返回首页', nav_cta: '免费下载',

    hero_kicker: 'DOWNLOAD · AI 制片厂桌面端',
    hero_h: '把 <span class="grad">AI 制片厂</span><br>装进你的桌面',
    hero_sub: '三视创作是运行在 <b>DeepSeek Harness</b> 之上的 AI 原生影视创作工作台。从一句剧本，到一部可交付的成片——<b>剧本、分镜、生成、配音、剪辑</b>，一个工作台完成。',
    hero_cta1: '前往下载页', hero_cta2: '查看开源仓库',
    flag1_b: '开源 MIT', flag1_s: '代码公开可审计',
    flag2_b: '免费下载', flag2_s: '无订阅 · 按量计费',
    hero_note: '下载入口固定指向 GitHub Releases 最新发布页，不写死版本号；安装包与版本以该页面为准。',
    shot_cap1: '真实工作台界面 · 剧本 → 分镜 → 生成 → 成片',
    shot_path: '三视创作 / 霓虹雨夜 / 第 1 集 / 剧本工作台',
    shot_alt: '三视创作工作台实际界面：剧本、分镜、图片生成、视频生成与预览节点',
    chip_b: '一套项目资源', chip_s: '角色 · 场景 · 道具跨集复用',

    stat1: '家模型服务商', stat2: '步到成片', stat3: '类专业工作流节点', stat4: '配置上手 · 登录即用',

    modes_kicker: 'FOUR MODES / 一套项目资源',
    modes_h: '四个模式，<em class="hl">一套项目资源</em>',
    modes_p: '从一句话出一镜，到一整部短剧的拆分、生成与成片。模式之间不换工具、不搬素材，角色与场景一次沉淀、反复复用。',
    m1_h: '快速创作', m1_p: '一句话出一镜。对话即创作，结果自动登记进素材库；文生图 / 图生视频，最多 8 张参考图。',
    m2_h: '剧本生成', m2_p: '剧集 → 集 → 分段 → 分镜。四步递进抽取角色、道具、场景；@n 引用绑定项目资源，断链可显示、可修复。',
    m3_h: '专业工作流', m3_p: '15 类节点、5 套模板，可编排、可复用、可缓存；节点级缓存命中不重跑，失败只重跑该节点及其下游。',
    m4_h: '时间轴 · 成片', m4_p: '三轨剪辑、字幕与配音在同一张时间轴上；抖音竖版 / YouTube 1080p 预设，选好规格直接导出成片。',

    open_kicker: 'OPEN SOURCE & FREE',
    open_h: '代码<em class="hl">开源</em>，上手<em class="hl-teal">免费</em>',
    open_p: '不是又一个闭源黑盒。三视创作基于 MIT 协议开源的 DeepSeek Harness 构建，核心插件同样开源；安装包免费下载，无订阅、无隐藏费用，按量计费。',
    os_h: '源码公开，可审计',
    os_p: '基于 DeepSeek AI 开源的智能体框架 DeepSeek Harness（MIT）构建，图像 / 视频插件 dsh-image-video 同样以 MIT 开源。可查看、可审计、可本地运行、可二次开发。',
    os_l1_b: 'MIT 协议', os_l1_s: '上游框架与核心插件均为 MIT 开源',
    os_l2_b: '本地优先', os_l2_s: '项目与素材默认保存在本机',
    os_l3_b: '可二次开发', os_l3_s: '代码公开，可审计、可扩展、可自行构建',
    os_link: '查看开源仓库',
    of_h: '三视创作，免费下载即用',
    of_p: '三视创作提供 Windows、macOS、Linux 安装包，全部免费下载。登录即完成模型与密钥配置，不用申请 Key、不用填端点。',
    of_zero_b: '三视创作 · 免费下载', of_zero_s: '无订阅 · 无隐藏费用 · 按量计费',
    of_l1_b: '免费下载', of_l1_s: 'Windows · macOS · Linux，0 元获取',
    of_l2_b: '0 配置', of_l2_s: '登录即用，模型与密钥自动配置',
    of_l3_b: '按量计费', of_l3_s: '用多少付多少，无订阅、无隐藏费用',
    of_link: '前往下载页',
    fineprint: 'DeepSeek Harness 由 DeepSeek AI 开源（<a href="https://github.com/deepseek-ai/deepseek-harness" target="_blank" rel="noopener">上游项目</a>，MIT 协议）；三视创作为其独立的桌面集成版本，与 DeepSeek AI 无隶属、合作或背书关系。当前为开发者预览版，功能持续迭代；生成按所选模型用量计费，价格以实际账单为准。',

    dl_kicker: 'DOWNLOAD / 三视创作桌面端',
    dl_h: '免费下载，<em class="hl-teal">登录即用</em>',
    dl_p: '选择你的系统前往 GitHub Releases 最新发布页。页面自动展示当前最新版本与全部安装包，这里不写死版本号。',
    dl_win_d: 'Windows 10 / 11 桌面安装包，下载后双击安装。',
    dl_mac_d: 'macOS 桌面安装包，下载后打开磁盘映像拖入应用程序。',
    dl_linux_d: 'Ubuntu / Debian / Mint / Deepin / UOS / Fedora 等发行版可用。',
    dl_go: '前往下载页',
    dl_cta_b: '最新版本，都在发布页',
    dl_cta_s: 'GitHub Releases 自动列出最新安装包与更新说明，本页不硬编码下载地址。',
    dl_cta_btn: '打开 Releases 下载页',
    dl_hint: '安装完成后打开三视创作，登录账号即可使用；首次启动会按提示完成模型服务配置。',

    faq_h: '下载与使用，常见问题',
    q1: '开源和免费具体指什么？',
    a1: '底层框架 DeepSeek Harness 由 DeepSeek AI 以 MIT 协议开源，三视创作的图像 / 视频插件 dsh-image-video 同样以 MIT 开源，代码托管在 GitHub，可审计、可本地运行、可二次开发。三视创作桌面端在 Windows / macOS / Linux 免费下载，登录即完成模型配置；无订阅、无隐藏费用，生成按所选模型的用量计费。',
    q2: '支持哪些模型？可以自带密钥吗？',
    a2: '已接入四家服务商：Threevideo（聚合器 · 默认）、万象 wanx（阿里云百炼）、MiniMax（官方平台）、Seedance 2.5（火山引擎 Ark）。覆盖文生图 / 图生图（最多 8 张参考图）、文生视频 / 图生视频（首尾帧驱动）与视频编辑。按家族自动路由，聚合器兜底；支持登录免配置，换模型不需要重做角色与场景资源。',
    q3: '为什么这里没有写死版本号？',
    a3: '本页的下载按钮统一指向 GitHub Releases 的最新发布页，打开后自动展示当前最新版本与安装包。这样每次发版都不需要改页面，也不会出现按钮指向过期安装包的情况。',
    q4: '我的素材会被上传吗？',
    a4: '项目与素材默认保存在本机。只有在你发起生成时，才会把该次任务必要的输入（提示词、参考图等）发送给所选服务商。诊断日志不含提示词与绝对路径。',
    q5: '生成失败会重复扣费吗？',
    a5: '不会。提交超时只按 request_id 反查结果；一旦拿到任务 ID，不再重提同样的任务。可重试错误使用退避重试，鉴权、配额、网络等错误会直接报出，不伪装成一次成功。',
    q6: '三视创作和 DeepSeek 是什么关系？',
    a6: 'DeepSeek Harness 由 DeepSeek AI 开源（MIT 协议）。三视创作是运行在其上的独立桌面集成版本，增加了三视账号登录、模型路由与影视创作工作台，与 DeepSeek AI 无隶属、合作或背书关系。',

    footer_p: '运行在 DeepSeek Harness 之上的 AI 原生影视创作工作台。开源 MIT，免费下载，从一句剧本到一部可交付的成片。',
    f_product: '产品', f_home: '返回首页',
    f_docs: '文档', f_help: '帮助文档', f_readme: '项目说明', f_upstream: '上游 DeepSeek Harness',
    f_dl: '下载与源码', f_releases: 'GitHub Releases（最新版）', f_repo: '开源仓库', f_contact: '联系我们',
    legal: 'DeepSeek Harness 由 DeepSeek AI 开源（MIT 协议）；三视创作为独立桌面集成版本，与 DeepSeek AI 无隶属、合作或背书关系。当前为开发者预览版；生成按所选模型用量计费。'
  },
  en: {
    brand_name: 'Three Video',
    nav_modes: 'Modes', nav_open: 'Open source', nav_download: 'Download', nav_faq: 'FAQ', nav_home: 'Home', nav_cta: 'Free download',

    hero_kicker: 'DOWNLOAD · AI STUDIO FOR DESKTOP',
    hero_h: 'An <span class="grad">AI film studio</span><br>on your desktop',
    hero_sub: 'Three Video is an AI-native film & video workbench built on <b>DeepSeek Harness</b>. From one script to a finished film — <b>script, storyboard, generation, voice-over and editing</b> — in one place.',
    hero_cta1: 'Go to download page', hero_cta2: 'View source',
    flag1_b: 'Open source · MIT', flag1_s: 'auditable code',
    flag2_b: 'Free download', flag2_s: 'no subscription · pay as you go',
    hero_note: 'Download buttons always point to the latest GitHub Releases page — no hard-coded version numbers. Installers and versions are listed there.',
    shot_cap1: 'Live workbench · script → storyboard → final cut',
    shot_path: 'Three Video / Neon Rain / Ep. 01 / Script Studio',
    shot_alt: 'Three Video workbench UI: script, storyboard, image generation, video generation and preview nodes',
    chip_b: 'One shared project library', chip_s: 'characters · scenes · props reused across episodes',

    stat1: 'model providers', stat2: 'steps to a final cut', stat3: 'workflow node types', stat4: 'setup — sign in and go',

    modes_kicker: 'FOUR MODES / ONE PROJECT LIBRARY',
    modes_h: 'Four modes, <em class="hl">one project library</em>',
    modes_p: 'From a single prompt to a one-shot image, or to a full short drama split, generated and finished. No tool switching, no moving assets around — characters and scenes are stored once and reused.',
    m1_h: 'Quick create', m1_p: 'One sentence, one shot. Create in chat and results are registered into the asset library automatically; text-to-image and image-to-video with up to 8 reference images.',
    m2_h: 'Script to shot', m2_p: 'Series → episode → segment → shot. Four progressive passes extract characters, props and scenes; @n references bind project assets, and broken links are visible and fixable.',
    m3_h: 'Node workflow', m3_p: '15 node types and 5 templates, composable, reusable and cacheable. Node-level cache avoids re-runs; failures only retry that node and its downstream.',
    m4_h: 'Timeline · final cut', m4_p: 'Video, audio and subtitle tracks on one timeline; portrait short-video and 1080p presets — export the finished film directly.',

    open_kicker: 'OPEN SOURCE & FREE',
    open_h: '<em class="hl">Open source</em> code, <em class="hl-teal">free</em> to start',
    open_p: 'Not another closed black box. Three Video is built on the MIT-licensed DeepSeek Harness, and its core plugin is open source too. Installers are free to download: no subscription, no hidden fees, pay only for usage.',
    os_h: 'Source in the open, auditable',
    os_p: 'Built on DeepSeek AI open-source agent harness DeepSeek Harness (MIT); the image/video plugin dsh-image-video is MIT-licensed as well. Read it, audit it, run it locally, build on it.',
    os_l1_b: 'MIT license', os_l1_s: 'upstream framework and core plugin are both MIT',
    os_l2_b: 'Local first', os_l2_s: 'projects and assets stay on your machine by default',
    os_l3_b: 'Hackable', os_l3_s: 'open code — audit, extend, build it yourself',
    os_link: 'View source repo',
    of_h: 'Three Video, free to download',
    of_p: 'Three Video ships installers for Windows, macOS and Linux, all free to download. Sign in and model & key setup is done — no keys to apply for, no endpoints to type.',
    of_zero_b: 'Three Video · free download', of_zero_s: 'no subscription · no hidden fees · pay as you go',
    of_l1_b: 'Free download', of_l1_s: 'Windows · macOS · Linux at zero cost',
    of_l2_b: 'Zero setup', of_l2_s: 'sign in — models and keys configured automatically',
    of_l3_b: 'Pay as you go', of_l3_s: 'pay for what you use, no subscription or hidden fees',
    of_link: 'Go to download page',
    fineprint: 'DeepSeek Harness is open-sourced by DeepSeek AI (<a href="https://github.com/deepseek-ai/deepseek-harness" target="_blank" rel="noopener">upstream project</a>, MIT). Three Video is an independent desktop integration, not affiliated with, partnered with or endorsed by DeepSeek AI. Currently a developer preview; generation is billed by the usage of the selected model, prices follow your actual bill.',

    dl_kicker: 'DOWNLOAD / THREE VIDEO DESKTOP',
    dl_h: 'Free download, <em class="hl-teal">sign in and go</em>',
    dl_p: 'Pick your platform to open the latest GitHub Releases page. It always lists the current version and every installer — this page never hard-codes a version.',
    dl_win_d: 'Desktop installer for Windows 10 / 11 — run it after download.',
    dl_mac_d: 'macOS disk image — open it and drag the app into Applications.',
    dl_linux_d: 'Works on Ubuntu / Debian / Mint / Deepin / UOS / Fedora and more.',
    dl_go: 'Go to download page',
    dl_cta_b: 'Latest version lives on the releases page',
    dl_cta_s: 'GitHub Releases always lists the latest installers and release notes; no download URL is hard-coded here.',
    dl_cta_btn: 'Open the Releases page',
    dl_hint: 'After installing, open Three Video and sign in; the first launch walks you through model provider setup.',

    faq_h: 'Download & usage FAQ',
    q1: 'What exactly is open source and free?',
    a1: 'The underlying framework, DeepSeek Harness, is open-sourced by DeepSeek AI under MIT; Three Video image/video plugin dsh-image-video is MIT-licensed as well and hosted on GitHub — auditable, runnable locally, and buildable on. The Three Video desktop app is free to download for Windows / macOS / Linux; signing in completes model setup. No subscription, no hidden fees; generation is billed by the usage of the selected model.',
    q2: 'Which models are supported? Can I bring my own key?',
    a2: 'Four providers are connected: Threevideo (aggregator, default), Wanx (Alibaba Cloud Bailian), MiniMax (official platform) and Seedance 2.5 (Volcengine Ark). Covers text-to-image / image-to-image (up to 8 reference images), text-to-video / image-to-video (first and last frame) and video editing. Routing is automatic by model family with aggregator fallback; sign-in setup is zero-config, and switching models keeps your characters and scenes.',
    q3: 'Why is no version number hard-coded here?',
    a3: 'Every download button points to the latest GitHub Releases page, which shows the current version and installers automatically. Releases no longer require editing this page, and buttons can never point to an outdated installer.',
    q4: 'Will my assets be uploaded?',
    a4: 'Projects and assets are stored locally by default. Only when you start a generation are the necessary inputs for that task (prompt, reference images and so on) sent to the chosen provider. Diagnostic logs contain no prompts or absolute paths.',
    q5: 'Will a failed generation be charged twice?',
    a5: 'No. On submit timeout we look the result up by request_id only; once a task ID is obtained, the same task is never resubmitted. Retryable errors back off and retry; auth, quota and network errors are reported directly instead of pretending to succeed.',
    q6: 'How is Three Video related to DeepSeek?',
    a6: 'DeepSeek Harness is open-sourced by DeepSeek AI under MIT. Three Video is an independent desktop integration on top of it, adding Three Video account sign-in, model routing and the film production workbench. It is not affiliated with, partnered with or endorsed by DeepSeek AI.',

    footer_p: 'An AI-native film & video production workbench built on DeepSeek Harness. Open source MIT, free to download, from one script to a deliverable film.',
    f_product: 'Product', f_home: 'Home',
    f_docs: 'Docs', f_help: 'Help', f_readme: 'Readme', f_upstream: 'Upstream DeepSeek Harness',
    f_dl: 'Download & source', f_releases: 'GitHub Releases (latest)', f_repo: 'Source repo', f_contact: 'Contact us',
    legal: 'DeepSeek Harness is open-sourced by DeepSeek AI (MIT). Three Video is an independent desktop integration, not affiliated with, partnered with or endorsed by DeepSeek AI. Developer preview; generation is billed by model usage.'
  }
};

const langKey = 'dsh-lang';
let lang = 'zh';
try { lang = localStorage.getItem(langKey) || 'zh'; } catch (e) { /* ignore */ }
if (!I18N[lang]) lang = 'zh';

function applyLang() {
  const dict = I18N[lang];
  document.documentElement.lang = lang === 'zh' ? 'zh-CN' : 'en';
  document.querySelectorAll('[data-i18n]').forEach(el => {
    const k = el.getAttribute('data-i18n');
    if (dict[k] != null) el.innerHTML = dict[k];
  });
  document.querySelectorAll('[data-i18n-alt]').forEach(el => {
    const v = dict[el.getAttribute('data-i18n-alt')];
    if (v != null) el.setAttribute('alt', v);
  });
  // 英文副标题与按钮文案变长，空格微调交给 CSS；同步更新 lang 便于字体/断行微调。
  const zhBtn = document.getElementById('lang-zh');
  const enBtn = document.getElementById('lang-en');
  if (zhBtn) zhBtn.classList.toggle('active', lang === 'zh');
  if (enBtn) enBtn.classList.toggle('active', lang === 'en');
  try { localStorage.setItem(langKey, lang); } catch (e) { /* ignore */ }
}

const zhBtn = document.getElementById('lang-zh');
const enBtn = document.getElementById('lang-en');
if (zhBtn) zhBtn.addEventListener('click', () => { lang = 'zh'; applyLang(); });
if (enBtn) enBtn.addEventListener('click', () => { lang = 'en'; applyLang(); });

document.body.classList.add('anim');
const io = 'IntersectionObserver' in window ? new IntersectionObserver(entries => {
  entries.forEach(entry => {
    if (entry.isIntersecting) {
      entry.target.classList.add('in');
      io.unobserve(entry.target);
    }
  });
}, { threshold: 0.12 }) : null;
document.querySelectorAll('.reveal').forEach(el => {
  if (io) io.observe(el); else el.classList.add('in');
});

const yearEl = document.getElementById('year');
if (yearEl) yearEl.textContent = String(new Date().getFullYear());

applyLang();

// 与主站 HomeViewB 保持同一个站点 Logo：后台「通用设置」里配置了 site_logo 时以它为准，
// 未配置或请求失败时保留页面内置的 /media/site-b/logo.svg。
(function syncSiteLogo() {
  if (typeof fetch !== 'function') return;
  fetch('/api/v1/settings/public', { credentials: 'omit' })
    .then(r => (r.ok ? r.json() : null))
    .then(payload => {
      const logo = payload && payload.data && payload.data.site_logo;
      if (!logo || typeof logo !== 'string') return;
      document.querySelectorAll('.brand-logo').forEach(img => { img.src = logo; });
      const icon = document.querySelector('link[rel="icon"]');
      if (icon) icon.href = logo;
    })
    .catch(() => {});
})();
