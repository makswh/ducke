<script module lang="ts">
  import type { AnimationItem } from 'lottie-web';

  type StickerRuntime = {
    gunzipSync: typeof import('fflate').gunzipSync;
    strFromU8: typeof import('fflate').strFromU8;
    lottie: typeof import('lottie-web/build/player/lottie_light').default;
  };

  let runtimePromise: Promise<StickerRuntime> | null = null;
  function loadStickerRuntime(): Promise<StickerRuntime> {
    if (!runtimePromise) {
      runtimePromise = Promise.all([
        import('fflate'),
        import('lottie-web/build/player/lottie_light')
      ]).then(([ff, lt]) => ({
        gunzipSync: ff.gunzipSync,
        strFromU8: ff.strFromU8,
        lottie: lt.default
      }));
    }
    return runtimePromise;
  }

  const tgsJsonCache = new Map<string, Promise<string | null>>();

  function fetchTgsJson(url: string): Promise<string | null> {
    let cached = tgsJsonCache.get(url);
    if (!cached) {
      cached = Promise.all([
        loadStickerRuntime(),
        fetch(url).then((res) => {
          if (!res.ok) throw new Error(`HTTP ${res.status}`);
          return res.arrayBuffer();
        })
      ])
        .then(([rt, buf]) => rt.strFromU8(rt.gunzipSync(new Uint8Array(buf))))
        .catch(() => null);
      tgsJsonCache.set(url, cached);
    }
    return cached;
  }
</script>

<script lang="ts">
  import type { RetroSticker } from '../../utils/retroStickers';

  let {
    sticker,
    className = 'w-7 h-7',
    animate = true
  }: {
    sticker: RetroSticker;
    className?: string;
    animate?: boolean;
  } = $props();

  let hostEl: HTMLSpanElement | null = $state(null);
  let animContainerEl: HTMLSpanElement | null = $state(null);
  let animReady = $state(false);
  let isVisible = $state(true);

  $effect(() => {
    const el = hostEl;
    if (!el || !animate || typeof IntersectionObserver === 'undefined') {
      isVisible = true;
      return;
    }
    const io = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.target === el) {
            isVisible = entry.isIntersecting;
          }
        }
      },
      { rootMargin: '120px' }
    );
    io.observe(el);
    return () => io.disconnect();
  });

  $effect(() => {
    const container = animContainerEl;
    const url = sticker.tgsUrl;
    const shouldAnimate = animate && isVisible;

    animReady = false;
    if (!container || !shouldAnimate) return;

    let cancelled = false;
    let anim: AnimationItem | null = null;

    Promise.all([loadStickerRuntime(), fetchTgsJson(url)]).then(([rt, rawJson]) => {
      if (cancelled || !rawJson || !container) return;
      try {
        // Parse a fresh object per instance because lottie-web mutates animationData in place
        const animationData = JSON.parse(rawJson);
        anim = rt.lottie.loadAnimation({
          container,
          renderer: 'svg',
          loop: true,
          autoplay: true,
          animationData,
          rendererSettings: {
            preserveAspectRatio: 'xMidYMid meet',
            progressiveLoad: false
          }
        });
        anim.addEventListener('DOMLoaded', () => {
          if (!cancelled) animReady = true;
        });
      } catch {
        animReady = false;
      }
    });

    return () => {
      cancelled = true;
      animReady = false;
      if (anim) {
        try {
          anim.destroy();
        } catch {}
        anim = null;
      }
      if (container) {
        container.innerHTML = '';
      }
    };
  });
</script>

<span
  bind:this={hostEl}
  class="relative inline-flex items-center justify-center align-middle select-none flex-shrink-0 {className}"
  role="img"
  aria-label={sticker.label}
  title={sticker.label}
>
  <img
    src={sticker.thumbUrl}
    alt={sticker.label}
    loading="lazy"
    decoding="async"
    draggable="false"
    class="w-full h-full object-contain pointer-events-none {animReady ? 'opacity-0' : 'opacity-100'}"
  />
  {#if animate}
    <span
      bind:this={animContainerEl}
      class="absolute inset-0 w-full h-full pointer-events-none [&>svg]:w-full [&>svg]:h-full [&>svg]:block {animReady
        ? 'opacity-100'
        : 'opacity-0'}"
    ></span>
  {/if}
</span>
