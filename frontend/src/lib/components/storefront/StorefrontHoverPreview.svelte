<script lang="ts">
  import { onDestroy } from 'svelte';
  import { GameController } from 'phosphor-svelte';
  import type { GameEntity } from '../../types/game';
  import { GetGameDetails } from '../../../../bindings/gamevault/app';
  import { storefrontStore } from '../../stores/storefront.svelte';
  import { getDisplayTitle } from '../../utils/titleUtils';
  import {
    formatReleaseYear,
    formatSteamRatingText,
    getRatingColor,
    sanitizeMediaUrl
  } from '../../utils/mediaUtils';

  let {
    game = null as GameEntity | null,
    anchorRect = null as DOMRect | null,
    visible = false,
    reason = ''
  }: {
    game?: GameEntity | null;
    anchorRect?: DOMRect | null;
    visible?: boolean;
    reason?: string;
  } = $props();

  const PREVIEW_WIDTH = 312;
  const EST_PREVIEW_HEIGHT = 335;
  const GAP = 12;

  let loadedDetails = $state<Partial<GameEntity> | null>(null);
  let activeScreenIdx = $state<number>(0);
  let screenTimer: ReturnType<typeof setInterval> | null = null;
  let fetchSeq = 0;

  let effectiveGame = $derived.by<GameEntity | null>(() => {
    if (!game) return null;
    if (loadedDetails) return { ...game, ...loadedDetails };
    const cached = storefrontStore.getCachedGameDetails(game.id);
    return cached ? { ...game, ...cached } : game;
  });

  let screenshots = $derived.by<string[]>(() => {
    if (!effectiveGame) return [];
    const raw = Array.isArray(effectiveGame.screenshots) ? effectiveGame.screenshots : [];
    const clean = raw
      .filter((s) => typeof s === 'string' && s.trim() !== '')
      .slice(0, 4)
      .map((s) => sanitizeMediaUrl(s));
    if (clean.length > 0) return clean;
    const fallback = sanitizeMediaUrl(
      effectiveGame.headerImage || effectiveGame.backgroundImage || effectiveGame.capsuleImage || ''
    );
    return fallback ? [fallback] : [];
  });

  let position = $derived.by(() => {
    if (!anchorRect || typeof window === 'undefined') {
      return { left: -9999, top: -9999, show: false };
    }
    if (window.innerWidth < 900) {
      return { left: -9999, top: -9999, show: false };
    }

    const vw = window.innerWidth;
    const vh = window.innerHeight;

    let left = anchorRect.right + GAP;
    if (left + PREVIEW_WIDTH > vw - 16) {
      left = anchorRect.left - PREVIEW_WIDTH - GAP;
    }
    if (left < 16) {
      left = Math.max(16, Math.min(vw - PREVIEW_WIDTH - 16, anchorRect.left));
    }

    let top = anchorRect.top;
    if (top + EST_PREVIEW_HEIGHT > vh - 16) {
      top = vh - EST_PREVIEW_HEIGHT - 16;
    }
    if (top < 16) top = 16;

    return { left: Math.round(left), top: Math.round(top), show: true };
  });

  function stopScreenCycle() {
    if (screenTimer) {
      clearInterval(screenTimer);
      screenTimer = null;
    }
  }

  $effect(() => {
    const cur = game;
    const isVis = visible;

    stopScreenCycle();
    activeScreenIdx = 0;

    if (!isVis || !cur || !cur.id) {
      loadedDetails = null;
      return;
    }

    const cached = storefrontStore.getCachedGameDetails(cur.id);
    if (cached) {
      loadedDetails = cached;
    } else {
      loadedDetails = null;
      const hasScreens = Array.isArray(cur.screenshots) && cur.screenshots.length > 0;
      if (!hasScreens || !cur.shortDescription) {
        const seq = ++fetchSeq;
        GetGameDetails(cur.id)
          .then((det) => {
            if (!det) return;
            const partial: Partial<GameEntity> = {
              screenshots: Array.isArray(det.screenshots) ? det.screenshots : [],
              shortDescription: det.shortDescription || cur.shortDescription,
              genres: Array.isArray(det.genres) && det.genres.length > 0 ? det.genres : cur.genres,
              tags: Array.isArray(det.tags) && det.tags.length > 0 ? det.tags : cur.tags,
              controllerSupport: det.controllerSupport || cur.controllerSupport
            };
            storefrontStore.cacheGameDetails(cur.id, partial);
            if (seq === fetchSeq && game?.id === cur.id) {
              loadedDetails = partial;
            }
          })
          .catch(() => {});
      }
    }
  });

  $effect(() => {
    stopScreenCycle();
    if (!visible || screenshots.length <= 1) return;
    screenTimer = setInterval(() => {
      activeScreenIdx = (activeScreenIdx + 1) % screenshots.length;
    }, 1600);
    return () => stopScreenCycle();
  });

  onDestroy(() => {
    stopScreenCycle();
  });
</script>

{#if visible && effectiveGame && position.show}
  {@const title = getDisplayTitle(effectiveGame)}
  {@const year = formatReleaseYear(effectiveGame.releaseDate)}
  {@const ratingText = formatSteamRatingText(effectiveGame)}
  {@const ratingColor = getRatingColor(effectiveGame)}
  {@const tagsLine = (
    Array.isArray(effectiveGame.tags) && effectiveGame.tags.length > 0
      ? effectiveGame.tags
      : (effectiveGame.genres || [])
  ).slice(0, 4)}
  {@const isGamepad = effectiveGame.controllerSupport?.toLowerCase() === 'full'}

  <div
    aria-hidden="true"
    style="left: {position.left}px; top: {position.top}px; width: {PREVIEW_WIDTH}px;"
    class="fixed z-50 rounded-none border border-white/[0.1] bg-elevated pointer-events-none select-none overflow-hidden transition-opacity duration-150"
  >
    <!-- 16:9 Cycling Screenshots Viewport -->
    <div class="relative w-full aspect-[16/9] bg-panel overflow-hidden">
      {#each screenshots as src, idx (src)}
        <img
          {src}
          alt=""
          class="absolute inset-0 w-full h-full object-cover transition-opacity duration-300 {idx === activeScreenIdx ? 'opacity-100' : 'opacity-0'}"
        />
      {/each}

      {#if screenshots.length === 0}
        <div class="w-full h-full flex items-center justify-center text-white/20">
          <GameController size={28} weight="regular" />
        </div>
      {/if}

      <div class="absolute inset-x-0 bottom-0 h-10 bg-gradient-to-t from-elevated to-transparent"></div>

      {#if screenshots.length > 1}
        <div class="absolute bottom-2 left-3 right-3 flex items-center gap-1">
          {#each screenshots as _, idx}
            <span
              class="h-[2px] flex-1 rounded-none transition-colors duration-200 {idx === activeScreenIdx ? 'bg-white/90' : 'bg-white/20'}"
            ></span>
          {/each}
        </div>
      {/if}
    </div>

    <!-- Clean Info Body -->
    <div class="px-3.5 pt-2.5 pb-3.5 space-y-2">
      <div class="flex items-baseline justify-between gap-2">
        <h4 class="text-[14px] font-medium text-white leading-snug truncate">{title}</h4>
        {#if year}
          <span class="text-[11px] font-mono text-white/40 shrink-0 tabular-nums">{year}</span>
        {/if}
      </div>

      <!-- Factual metadata line -->
      <div class="flex items-center justify-between gap-2 text-[11px]">
        <div class="flex items-center gap-1.5 min-w-0 truncate">
          {#if ratingText}
            <span class="{ratingColor} truncate">{ratingText}</span>
            {#if effectiveGame.reviewPercent}
              <span class="text-white/40 font-mono tabular-nums">({effectiveGame.reviewPercent}%)</span>
            {/if}
          {:else if effectiveGame.genres && effectiveGame.genres.length > 0}
            <span class="text-white/55 truncate">{effectiveGame.genres[0]}</span>
          {/if}
        </div>

        <div class="flex items-center gap-2 shrink-0 text-white/45 font-mono tabular-nums">
          {#if isGamepad}
            <GameController size={13} weight="regular" class="text-white/55" />
          {/if}
          {#if effectiveGame.sizeDisplay}
            <span>{effectiveGame.sizeDisplay}</span>
          {/if}
        </div>
      </div>

      {#if reason}
        <div class="text-[11px] text-accent truncate">{reason}</div>
      {/if}

      {#if effectiveGame.shortDescription}
        <p class="text-[11.5px] text-white/60 leading-relaxed line-clamp-2">
          {effectiveGame.shortDescription}
        </p>
      {/if}

      {#if tagsLine.length > 0}
        <div class="text-[11px] text-white/40 truncate pt-0.5">
          {tagsLine.join(' · ')}
        </div>
      {/if}
    </div>
  </div>
{/if}
