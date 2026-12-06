<template>
  <div
    class="landing-shell night-page-texture min-h-screen bg-[var(--page-background)] text-[var(--text-primary)]"
    data-handdrawn-scope="home"
  >
    <AppNavbar />
    <HomeProgressDots />

    <!-- ===== 开屏 Hero ===== -->
    <section
      id="hero-immersive-stage"
      ref="heroStageEl"
      :data-hero-motion-paused="heroMotionPaused ? '' : undefined"
      class="relative flex min-h-[100svh] items-center overflow-hidden rounded-none pt-[calc(env(safe-area-inset-top)+5.5rem)] pb-[calc(env(safe-area-inset-bottom)+4.75rem)] [@media(max-height:843px)_and_(max-width:1023px)]:pb-[calc(env(safe-area-inset-bottom)+3.5rem)] lg:min-h-screen lg:pt-20 lg:pb-0"
    >
      <!-- 全屏背景：点阵世界地图 + 网关路由动画 -->
      <HeroWorldMap
        :immersive="immersive"
        @signal-change="signalSnapshot = $event"
      />

      <!-- 深度渐变叠层：聚光网关枢纽(左中)、压暗四周 -->
      <div
        class="pointer-events-none absolute inset-0"
        aria-hidden="true"
        style="background: var(--hero-depth-overlay)"
      />
      <!-- 右侧文字可读性 scrim（桌面端压暗右栏底衬） -->
      <div
        class="pointer-events-none absolute inset-0 hidden lg:block"
        aria-hidden="true"
        style="background: var(--hero-copy-overlay)"
      />
      <!-- 暗角 -->
      <div
        class="pointer-events-none absolute inset-0"
        aria-hidden="true"
        style="box-shadow: var(--hero-vignette)"
      />

      <!-- 左栏：与 Canvas 联动的 ASCII 网关信号账本；左缘对齐导航栏容器 -->
      <div class="site-container pointer-events-none absolute inset-0">
        <div class="relative h-full">
          <HeroSignalConsole
            :snapshot="signalSnapshot"
            :system-phase="phase"
            :motion-paused="heroMotionPaused"
            :class="{ 'is-immersive': immersive }"
          />
        </div>
      </div>

      <!-- 两栏内容（桌面：左图右文网格；移动：上舞台留白 + 下海报式直排；沉浸态整条轨道作地图焦点） -->
      <div
        data-hero-map-immersive-focus
        class="hero-layout-track site-container relative z-10 flex flex-1 flex-col gap-6 self-stretch py-6 max-lg:gap-4 max-lg:py-4 lg:grid lg:grid-cols-[minmax(18rem,0.78fr)_minmax(34rem,1.22fr)] lg:items-center lg:gap-10 lg:py-14 xl:gap-14 xl:py-16"
      >
        <!-- 左：留空（地图与网关枢纽由全屏背景层透出） -->
        <div
          class="order-1 hidden lg:order-none lg:block lg:self-stretch"
          data-hero-map-focus
          aria-hidden="true"
        />
        <!-- 移动舞台：弹性填充把多余高度还给地图，内容自然沉底（各高度观感一致）；
             pan-y 让上滑照常滚动页面，页面在顶部时下滑进入全屏沉浸，横滑由地图转动；
             引导胶囊置顶；矮屏保底舞台条高度 -->
        <div
          class="hero-map-stage order-1 flex items-start justify-center pt-1 [touch-action:pan-y] lg:hidden"
          data-hero-map-focus
          @touchstart="onStageTouchStart"
          @touchmove="onStageTouchMove"
          @touchend="onStageTouchEnd"
          @touchcancel="onStageTouchEnd"
        >
          <button
            ref="stageButton"
            type="button"
            class="hero-stage-hint relative flex items-center gap-1.5 rounded-full after:absolute after:inset-x-0 after:-inset-y-2 border border-[var(--glass-border)] bg-[var(--glass-bg)] px-3 py-1.5 text-[11px] tracking-[0.06em] text-[var(--text-secondary)] shadow-[0_6px_18px_var(--shadow-color)] backdrop-blur-[12px] backdrop-saturate-150 transition-all duration-500 [@media(max-height:700px)_and_(max-width:1023px)]:hidden"
            :class="stageHintClass"
            :inert="immersive"
            data-hero-canvas-boundary
            :aria-expanded="immersive"
            aria-controls="hero-immersive-stage"
            :aria-label="t('hero.stageHint')"
            @click="enterImmersive"
          >
            <svg
              class="animate-bounce text-[var(--accent)]"
              width="13"
              height="13"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.4"
              aria-hidden="true"
            >
              <path d="M6 9l6 6 6-6" />
            </svg>
            <span>{{ t('hero.stageHint') }}</span>
          </button>
        </div>
        <!-- 右：文本与组件（无卡片，直接落在净底上；pan-y 保证竖滑滚动不被横滑转图劫持；沉浸态淡出） -->
        <div
          ref="heroCopy"
          class="order-2 flex w-full justify-center [touch-action:pan-y_pinch-zoom] transition-all duration-300 ease-out lg:order-none lg:w-auto lg:justify-end"
          :class="{
            'pointer-events-none invisible translate-y-10 opacity-0': immersive,
          }"
          data-hero-map-copy
        >
          <HeroContent />
        </div>
      </div>

      <!-- 沉浸模式召回钮（占据 Ticker 原位置） -->
      <Transition
        enter-from-class="translate-y-2 opacity-0"
        enter-active-class="transition-all duration-300"
        leave-to-class="translate-y-2 opacity-0"
        leave-active-class="transition-all duration-200"
      >
        <!-- Placement lives on the wrapper: the day theme gives .hero-stage-hint
             position: relative for its pencil frame, which overrode `absolute`
             and pushed the button out of the viewport. -->
        <div
          v-if="immersive"
          class="absolute bottom-[max(20px,env(safe-area-inset-bottom))] left-1/2 z-[12] flex -translate-x-1/2 lg:hidden"
        >
          <button
            ref="recallButton"
            type="button"
            class="hero-stage-hint inline-flex animate-pulse-slow items-center gap-1.5 rounded-full border border-[var(--glass-border)] bg-[var(--glass-bg)] px-4 py-2.5 text-xs font-semibold tracking-[0.04em] text-[var(--text-primary)] shadow-[0_8px_24px_var(--shadow-color)] backdrop-blur-[16px] backdrop-saturate-150"
            data-hero-canvas-boundary
            :aria-label="t('hero.stageRecall')"
            @click="exitImmersive"
          >
            <svg
              class="text-[var(--accent)]"
              width="14"
              height="14"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.4"
              aria-hidden="true"
            >
              <path d="M18 15l-6-6-6 6" />
            </svg>
            <span>{{ t('hero.stageRecall') }}</span>
          </button>
        </div>
      </Transition>

      <!-- 向下滚动提示 -->
      <div
        class="pointer-events-none absolute bottom-5 left-1/2 hidden -translate-x-1/2 lg:block"
        aria-hidden="true"
      >
        <div
          class="hero-scroll-cue flex h-9 w-5 items-start justify-center rounded-full border border-[var(--border-default)] p-1.5"
        >
          <span
            class="h-2 w-1 animate-bounce rounded-full bg-[var(--accent)]"
          />
        </div>
      </div>
    </section>

    <HomeShowcase />
    <AppFooter />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useDocumentVisibility, useIntersectionObserver } from '@vueuse/core'
import { storeToRefs } from 'pinia'
import { useI18n } from 'vue-i18n'
import AppNavbar from '@/components/layout/AppNavbar.vue'
import AppFooter from '@/components/layout/AppFooter.vue'
import HeroWorldMap from '@/components/home/hero/HeroWorldMap.vue'
import HeroContent from '@/components/home/hero/HeroContent.vue'
import HeroSignalConsole from '@/components/home/hero/HeroSignalConsole.vue'
import HomeProgressDots from '@/components/home/hero/HomeProgressDots.vue'
import HomeShowcase from '@/components/home/showcase/HomeShowcase.vue'
import { useHeroScrollChrome } from '@/composables/useHeroScrollChrome'
import { useImmersiveStage } from '@/composables/useImmersiveStage'
import { useAppStore } from '@/stores'
import {
  INITIAL_SIGNAL_SNAPSHOT,
  type SignalConsoleSnapshot,
} from '@/constants/home/signalConsole'

const { t } = useI18n()
const { phase } = storeToRefs(useAppStore())

const heroStageEl = ref<HTMLElement | null>(null)
const heroVisible = ref(true)
const visibility = useDocumentVisibility()
const heroMotionPaused = computed(
  () => !heroVisible.value || visibility.value === 'hidden'
)
const { stop: stopHeroObserver } = useIntersectionObserver(
  heroStageEl,
  (entries) => {
    heroVisible.value = Boolean(entries.at(-1)?.isIntersecting ?? true)
  },
  { rootMargin: '-1px 0px' }
)
onBeforeUnmount(stopHeroObserver)

const signalSnapshot = ref<SignalConsoleSnapshot>({
  ...INITIAL_SIGNAL_SNAPSHOT,
})

const {
  immersive,
  showHint,
  enter,
  exit,
  onStageTouchStart,
  onStageTouchMove,
  onStageTouchEnd,
} = useImmersiveStage()

const stageButton = ref<HTMLButtonElement | null>(null)
const recallButton = ref<HTMLButtonElement | null>(null)
const heroCopy = ref<HTMLElement | null>(null)

// After its intro the hint stays tabbable as the immersive toggle and shows
// itself on keyboard focus. In immersive mode it is inert because the recall
// button owns the control; inert, unlike visibility, can be lifted and focused
// in the same tick when leaving immersive mode.
const stageHintClass = computed(() =>
  showHint.value
    ? 'translate-y-0 opacity-100'
    : 'pointer-events-none translate-y-1.5 opacity-0 focus-visible:pointer-events-auto focus-visible:translate-y-0 focus-visible:opacity-100'
)

// Whatever ends the mode (button, swipe, or widening past the mobile
// breakpoint), focus held by the toggle that disappears moves to its
// counterpart, or to the restored copy when that counterpart is not rendered
// (short phones and desktop hide the stage hint). Pointer input keeps the
// browser's focus-visible heuristics, so a tap never brings back a ring.
watch(immersive, async (value) => {
  const leaving = value ? stageButton.value : recallButton.value
  if (!leaving || document.activeElement !== leaving) return
  await nextTick()
  const target = value ? recallButton.value : stageButton.value
  target?.focus()
  if (document.activeElement !== target) firstCopyControl()?.focus()
})

function firstCopyControl() {
  return heroCopy.value?.querySelector<HTMLElement>(
    'a[href], button:not([disabled])'
  )
}

// Keyboard and assistive activation (click.detail 0) may not move DOM focus,
// so the toggle takes it first and the watcher hands it on.
function enterImmersive(event: MouseEvent) {
  if (event.detail === 0) stageButton.value?.focus()
  enter()
}

function exitImmersive(event: MouseEvent) {
  if (event.detail === 0) recallButton.value?.focus()
  exit()
}

useHeroScrollChrome()
</script>
