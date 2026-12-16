<template>
  <!-- Custom Home Content: Full Page Mode -->
  <div v-if="hasHomeContent" class="min-h-screen">
    <!-- iframe mode -->
    <iframe
      v-if="isHomeContentUrl"
      :src="homeContent.trim()"
      class="h-screen w-full border-0"
      allowfullscreen
    ></iframe>
    <!-- HTML mode - SECURITY: homeContent is admin-only setting, XSS risk is acceptable -->
    <div v-else v-html="homeContent"></div>
  </div>

  <!-- Compact Home Page -->
  <div
    v-else-if="compactHomeEnabled"
    data-testid="compact-home"
    class="flex min-h-screen flex-col bg-gray-50 text-gray-900 dark:bg-dark-950 dark:text-white"
  >
    <header class="border-b border-gray-200 px-4 py-4 sm:px-6 dark:border-dark-800">
      <nav class="mx-auto flex max-w-5xl flex-wrap items-center justify-between gap-3 sm:gap-4">
        <div class="flex min-w-0 flex-1 items-center gap-3">
          <img
            :src="siteLogo || '/logo.svg'"
            alt="Logo"
            class="h-9 w-9 shrink-0 rounded-lg object-contain"
          />
          <span class="min-w-0 truncate text-base font-semibold">{{ siteName }}</span>
        </div>
        <div class="flex max-w-full shrink-0 flex-wrap items-center justify-end gap-2">
          <LocaleSwitcher />
          <a
            v-if="docUrl"
            :href="docUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-gray-500 hover:bg-gray-100 dark:text-dark-400 dark:hover:bg-dark-800"
            :title="t('home.viewDocs')"
          >
            <Icon name="book" size="md" />
          </a>
          <router-link
            v-if="showModelPlazaEntry"
            to="/model-plaza"
            class="flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-2.5 text-sm font-medium text-gray-500 hover:bg-gray-100 hover:text-gray-700 dark:text-dark-400 dark:hover:bg-dark-800 dark:hover:text-white"
            :title="t('nav.modelPlaza')"
          >
            <Icon name="grid" size="md" />
            <span class="hidden sm:inline">{{ t('nav.modelPlaza') }}</span>
          </router-link>
          <button
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-gray-500 hover:bg-gray-100 dark:text-dark-400 dark:hover:bg-dark-800"
            :title="isDark ? t('home.switchToLight') : t('home.switchToDark')"
            @click="toggleTheme"
          >
            <Icon v-if="isDark" name="sun" size="md" />
            <Icon v-else name="moon" size="md" />
          </button>
          <router-link
            :to="isAuthenticated ? dashboardPath : '/login'"
            class="inline-flex min-h-10 shrink-0 items-center justify-center rounded-lg bg-gray-900 px-4 py-2 text-sm font-medium text-white hover:bg-gray-800 dark:bg-white dark:text-gray-900 dark:hover:bg-gray-200"
          >
            {{ isAuthenticated ? t('home.dashboard') : t('home.login') }}
          </router-link>
        </div>
      </nav>
    </header>

    <main class="flex min-w-0 flex-1 items-center justify-center px-4 py-16 sm:px-6">
      <div class="min-w-0 max-w-2xl text-center">
        <img
          :src="siteLogo || '/logo.svg'"
          alt="Logo"
          class="mx-auto mb-6 h-20 w-20 rounded-2xl object-contain"
        />
        <h1 class="[overflow-wrap:anywhere] text-3xl font-bold md:text-4xl">{{ siteName }}</h1>
        <p class="mt-4 whitespace-pre-wrap [overflow-wrap:anywhere] text-base text-gray-600 dark:text-dark-300">{{ siteSubtitle }}</p>
        <router-link
          :to="isAuthenticated ? dashboardPath : '/login'"
          class="mt-8 inline-flex min-h-10 items-center justify-center rounded-lg bg-primary-600 px-5 py-2.5 text-sm font-medium text-white hover:bg-primary-700"
        >
          {{ isAuthenticated ? t('home.goToDashboard') : t('home.login') }}
        </router-link>
      </div>
    </main>

    <footer class="min-w-0 border-t border-gray-200 px-4 py-5 text-center text-sm text-gray-500 [overflow-wrap:anywhere] sm:px-6 dark:border-dark-800 dark:text-dark-400">
      &copy; {{ currentYear }} {{ siteName }}
    </footer>
  </div>

  <div v-else class="home-showcase life-page" @keydown.esc="selected = -1">
    <div class="life-wrap">
      <div class="life-hero">
      <LifeStage :dark="isDark" :paused="paused" :active="selected" @select="select" />
      <span v-if="flash && !paused" :key="flash" class="life-flash" aria-hidden="true" />
      <header class="life-head">
        <router-link to="/home" class="life-brand" :aria-label="siteName">
          <img :src="siteLogo || '/logo.svg'" alt="" />
          <span>{{ siteName }}</span>
        </router-link>
        <nav class="life-links" :aria-label="t('home.redesign.primaryNav')">
          <router-link to="/home">{{ t('digitalLife.home') }}</router-link>
          <router-link v-if="showModelPlazaEntry" to="/model-plaza">{{ t('nav.modelPlaza') }}</router-link>
          <a v-if="docUrl" :href="docUrl" target="_blank" rel="noopener noreferrer">{{ t('digitalLife.docs') }}</a>
          <router-link v-if="showChannels" to="/available-channels">{{ t('nav.availableChannels') }}</router-link>
        </nav>
        <LifeToolbar v-model:paused="paused" motion :dark="isDark" @theme="changeTheme">
          <router-link class="life-button" :to="destination">
            {{ isAuthenticated ? t('home.dashboard') : t('home.login') }}
            <Icon name="arrowRight" size="sm" class="hidden sm:block" />
          </router-link>
        </LifeToolbar>
      </header>
      <main class="life-copy">
        <div class="life-wave">DIGITAL LIFE</div>
        <h1>
          <span>{{ t('digitalLife.intro') }}</span>
          <span><em>{{ t('digitalLife.life') }}</em>{{ t('digitalLife.awake') }}</span>
        </h1>
        <p>{{ t('digitalLife.first') }}<br />{{ t('digitalLife.second') }}</p>
        <div class="life-ctas">
          <router-link class="life-button life-enter" :to="destination">
            {{ isAuthenticated ? t('home.goToDashboard') : t('digitalLife.start') }}
            <Icon name="arrowRight" size="sm" />
          </router-link>
          <router-link v-if="showModelPlazaEntry" to="/model-plaza" class="life-button">
            {{ t('digitalLife.discover') }} <Icon name="grid" size="sm" />
          </router-link>
          <a v-else-if="docUrl" :href="docUrl" target="_blank" rel="noopener noreferrer" class="life-button">
            {{ t('digitalLife.docs') }} <Icon name="book" size="sm" />
          </a>
        </div>
      </main>
      </div>
      <section class="life-directory" :aria-label="t('digitalLife.models')">
        <div v-if="selection" class="life-insight" role="status">
          <strong>{{ selection.name }}</strong>
          <span>{{ t('digitalLife.' + selection.id + 'Info') }}</span>
          <button type="button" :aria-label="t('digitalLife.close')" @click="selected = -1"><Icon name="x" /></button>
        </div>
        <div v-else class="life-caption">{{ t('digitalLife.models') }} <i></i> AI MODELS</div>
        <div class="life-providers">
          <button v-for="(model, i) in lifeModels" :key="model.id" :aria-label="model.name"
            type="button" :aria-pressed="selected === i" @click="select(i)">
            <PlatformIcon :platform="model.id" size="lg" />
            <span>{{ model.name }}<small>{{ t('digitalLife.' + model.id) }}</small></span>
          </button>
        </div>
      </section>
      <footer class="life-foot">
        <p>&copy; {{ currentYear }} {{ siteName }}</p>
        <div class="flex flex-wrap items-center gap-4">
          <LocaleSwitcher class="md:hidden" />
          <router-link v-if="showChannels" class="md:hidden" to="/available-channels">{{ t('nav.availableChannels') }}</router-link>
          <a v-if="docUrl" :href="docUrl" target="_blank" rel="noopener noreferrer">{{ t('home.docs') }}</a>
          <router-link :to="destination">{{ isAuthenticated ? t('home.dashboard') : t('home.login') }}</router-link>
        </div>
      </footer>
    </div>
  </div>
</template>

<script setup lang="ts">
import LifeStage from '@/components/digitalLife/LifeStage.vue'
import LifeToolbar from '@/components/digitalLife/LifeToolbar.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import { lifeModels, useLifeTheme } from '@/components/digitalLife/useLifeTheme'
import '@/components/digitalLife/life.css'
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore, useAppStore } from '@/stores'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import Icon from '@/components/icons/Icon.vue'
import { sanitizeUrl } from '@/utils/url'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'

const { t } = useI18n()

const authStore = useAuthStore()
const appStore = useAppStore()

// Site settings - directly from appStore (already initialized from injected config)
const siteName = computed(() => appStore.cachedPublicSettings?.site_name || appStore.siteName || 'Sub2API')
const siteLogo = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.site_logo || appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const siteSubtitle = computed(() => appStore.cachedPublicSettings?.site_subtitle || 'AI API Gateway Platform')
const docUrl = computed(() => sanitizeUrl(appStore.cachedPublicSettings?.doc_url || appStore.docUrl || ''))
const homeContent = computed(() => appStore.cachedPublicSettings?.home_content || '')
// 后台模式对访客只展示内置首页，不加载站点自定义 HTML 或 iframe。
const landingOnly = computed(() => appStore.backendModeEnabled && !authStore.isAdmin)
const hasHomeContent = computed(() => !landingOnly.value && homeContent.value.trim().length > 0)
const compactHomeEnabled = computed(() => !landingOnly.value && appStore.cachedPublicSettings?.compact_home_enabled === true)
const modelPlazaEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.modelPlaza))

// Check if homeContent is a URL (for iframe display)
const isHomeContentUrl = computed(() => {
  const content = homeContent.value.trim()
  return content.startsWith('http://') || content.startsWith('https://')
})

const { isDark, paused, toggleTheme } = useLifeTheme()
const flash = ref(0)
const selected = ref(-1)
const selection = computed(() => lifeModels[selected.value])
const showChannels = computed(() =>
  !landingOnly.value && !authStore.isSimpleMode && isFeatureFlagEnabled(FeatureFlags.availableChannels)
)
function select(index: number) {
  selected.value = selected.value === index ? -1 : index
}
function changeTheme() {
  flash.value++
  toggleTheme()
}

// Auth state
const isAuthenticated = computed(() => authStore.isAuthenticated)
const modelPlazaRequiresAuth = computed(
  () => appStore.cachedPublicSettings?.model_plaza_require_auth === true,
)
const showModelPlazaEntry = computed(
  () => !landingOnly.value && modelPlazaEnabled.value && (isAuthenticated.value || !modelPlazaRequiresAuth.value),
)
const isAdmin = computed(() => authStore.isAdmin)
const dashboardPath = computed(() => {
  if (isAdmin.value) return '/admin/dashboard'
  if (authStore.isObserver) return '/admin/accounts'
  return landingOnly.value ? '/login' : '/dashboard'
})
const destination = computed(() => isAuthenticated.value ? dashboardPath.value : '/login')
const currentYear = new Date().getFullYear()

// Initialize theme
function initTheme() {
  const savedTheme = localStorage.getItem('theme')
  const shouldUseDark =
    savedTheme === 'dark' ||
    (!savedTheme && window.matchMedia('(prefers-color-scheme: dark)').matches)

  isDark.value = shouldUseDark
  document.documentElement.classList.toggle('dark', shouldUseDark)
}

onMounted(() => {
  initTheme()

  // Check auth state
  authStore.checkAuth()

  // Ensure public settings are loaded (will use cache if already loaded from injected config)
  if (!appStore.publicSettingsLoaded) {
    appStore.fetchPublicSettings()
  }
})
</script>

<style scoped>
.home-showcase {
  --home-edge: clamp(16px, 5.75vw, 10rem);
  background: radial-gradient(ellipse at 69% 37%, #6dbff81f, transparent 65%), var(--life-bg);
}
.life-hero {
  position: relative;
  flex: 1;
  display: flex;
  flex-direction: column;
  margin-inline: calc(-1 * var(--home-edge));
  padding-inline: var(--home-edge);
}
.life-links { display:flex; align-items:center; gap:clamp(20px,4vw,84px); color:var(--life-sub); font-size:clamp(14px,1vw,19px) }
.life-links a:hover,.life-links a.router-link-active { color:var(--life-text); position:relative; font-weight:700 }
.life-links a.router-link-active::after { content:''; position:absolute; bottom:-14px; left:20%; right:20%; height:2px; background:var(--life-tint) }
.life-copy,.life-directory { position:relative; margin-inline:1% }
@media (min-width:761px) {
  .home-showcase .life-head { padding-block:clamp(12px,2.15vh,36px) }
  .home-showcase .life-foot { padding-block:clamp(10px,1.4vh,16px) }
  .home-showcase .life-directory { pointer-events:none }
  .life-directory :is(button,.life-insight) { pointer-events:auto }
  .home-showcase .life-copy { padding-block:clamp(28px,5vh,90px) clamp(20px,3.5vh,63px) }
  .home-showcase h1 { margin-block:clamp(20px,3.5vh,50px); font-size:clamp(36px,min(4.62vw,8.35vh),100px) }
  .home-showcase .life-ctas { margin-top:clamp(24px,4vh,60px) }
  .home-showcase .life-providers { padding-block:clamp(18px,3.2vh,46px) }
}
.life-copy { width:48%; flex:1; padding:clamp(56px,6vw,112px) 0 clamp(35px,4vw,80px); display:flex; flex-direction:column; justify-content:center }
h1 { margin:clamp(22px,2.8vw,56px) 0; font-size:clamp(36px,4.62vw,88px); line-height:1.36; font-weight:800; letter-spacing:-.03em; overflow-wrap:anywhere }
h1 span { display:block }
h1 em { font-style:normal; background:var(--life-gradient); background-clip:text; color:transparent }
.life-copy p { color:var(--life-sub); line-height:1.95; font-size:clamp(15px,1.28vw,24px) }
.life-ctas { display:flex; flex-wrap:wrap; gap:14px; margin-top:clamp(30px,3.4vw,64px) }
.life-ctas .life-button { min-height:clamp(48px,3.8vw,72px) }
.life-caption,.life-insight { display:flex; gap:18px; color:var(--life-sub); align-items:center; min-height:42px; font-size:14px; margin-bottom:9px }
.life-caption { font-weight:600; letter-spacing:.12em; font-size:12px }
.life-caption i { background:var(--life-edge); height:1px; width:70px }
.life-insight { background:var(--life-glass); border-radius:18px; padding:6px 14px; width:fit-content; max-width:100% }
.life-insight strong { color:var(--life-tint) }
.life-insight button { padding:5px }
.life-providers { display:flex; justify-content:space-between; gap:12px; border-top:1px solid var(--life-edge); padding-block:clamp(24px,2.3vw,56px) }
.life-providers button { display:flex; text-align:left; align-items:center; gap:clamp(6px,1vw,20px); font-size:clamp(16px,1.45vw,28px); font-weight:700; line-height:1.4; letter-spacing:-.03em }
.life-providers button:is(:hover,[aria-pressed=true]) { color:var(--life-tint) }
.life-providers small { display:block; color:var(--life-sub); font-size:clamp(12px,.92vw,17px); font-weight:400; margin-top:6px }
.life-providers :deep(svg) { width:clamp(24px,2.2vw,48px); height:auto }
@media (max-width:1050px) {
  .life-links { display:none }
  .life-copy { width:50% }
  .life-ctas a { padding:0 16px }
  .life-providers small { display:none }
}
@media (max-width:760px) {
  .life-hero { display:contents }
  .life-copy { width:auto; flex:none; margin:calc(113vw - 70px) 0 0; padding:0 0 20px }
  .life-head { border:none }
  h1 { font-size:9.1vw; margin:20px 0 }
  .life-copy p { font-size:clamp(13px,3.52vw,19px); line-height:1.85 }
  .life-ctas { margin-top:28px; gap:10px }
  .life-ctas a { flex:1; padding:0 8px; gap:6px; font-size:clamp(14px,3.75vw,18px) }
  .life-caption,.life-providers span { display:none }
  .life-providers { gap:2px; padding-block:14px }
  .life-providers button { min-width:36px; justify-content:center; min-height:44px }
  .life-insight { font-size:13px; gap:10px }
}
</style>
