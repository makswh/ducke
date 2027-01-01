<script module lang="ts">
  export type DescModalTab = 'about' | 'details' | 'specs' | 'variants' | 'reviews';
</script>

<script lang="ts">
  import { onMount } from 'svelte';
  import {
    X,
    ChatText,
    ThumbsUp,
    ThumbsDown,
    Smiley,
    SteamLogo,
    ArrowSquareOut as ExternalLink,
    ArrowsClockwise as RefreshCw,
    UploadSimple
  } from 'phosphor-svelte';
  import { sound } from '../../../navigation/audio';
  import { getGlyphLabel } from '../../../navigation/controllerGlyphs';
  import { inputStore } from '../../../navigation/inputStore.svelte';
  import { formatTorrentSourceName } from '../../../utils/sourceFormatter';
  import { getDisplayTitle } from '../../../utils/titleUtils';
  import { sanitizeSteamHtml } from '../../../utils/sanitizeHtml';
  import { formatSteamReviewBBCode, formatReviewDate } from '../../../utils/steamReviewFormatter';
  import { computeVariableVirtualRange } from '../../../utils/virtualList';
  import type { GameEntity, GameVariant, GamePageDetails, SteamAnonymizedReview } from '../../../types/game';

  let {
    isOpen = false,
    activeGame = null as GameEntity | null,
    pageDetails = null as GamePageDetails | null,
    activeVariant = null as GameVariant | null,
    activeVariantsList = [] as GameVariant[],
    variantSeeds = {} as Record<number, { seeders: number; leechers: number; loading: boolean }>,
    downloadSourceName = '—',
    targetDownloadPath = '',
    steamReviews = [] as SteamAnonymizedReview[],
    steamReviewsHasMore = false,
    steamReviewsTotal = 0,
    isLoadingReviews = false,
    isLoadingMoreReviews = false,
    reviewLanguage = 'russian' as 'russian' | 'all',
    onClose = (() => {}) as () => void,
    onDownloadVariant = (() => {}) as (variantId: number) => void,
    onLanguageChange = (() => {}) as (lang: 'russian' | 'all') => void,
    onLoadMoreReviews = (() => {}) as () => void,
    onOpenSteamStore = (() => {}) as () => void
  }: {
    isOpen?: boolean;
    activeGame?: GameEntity | null;
    pageDetails?: GamePageDetails | null;
    activeVariant?: GameVariant | null;
    activeVariantsList?: GameVariant[];
    variantSeeds?: Record<number, { seeders: number; leechers: number; loading: boolean }>;
    downloadSourceName?: string;
    targetDownloadPath?: string;
    steamReviews?: SteamAnonymizedReview[];
    steamReviewsHasMore?: boolean;
    steamReviewsTotal?: number;
    isLoadingReviews?: boolean;
    isLoadingMoreReviews?: boolean;
    reviewLanguage?: 'russian' | 'all';
    onClose?: () => void;
    onDownloadVariant?: (variantId: number) => void;
    onLanguageChange?: (lang: 'russian' | 'all') => void;
    onLoadMoreReviews?: () => void;
    onOpenSteamStore?: () => void;
  } = $props();

  let descTab = $state<DescModalTab>('about');
  let descScrollEl = $state<HTMLDivElement | null>(null);
  let reviewsSentinelEl = $state<HTMLDivElement | null>(null);
  let reviewsListEl = $state<HTMLDivElement | null>(null);
  let descScrollTop = $state<number>(0);
  let descViewportHeight = $state<number>(560);
  let reviewHeightCache: Record<number, number> = {};
  let reviewHeightsVersion = $state<number>(0);

  let modalReviewsOffsetTop = $derived.by(() => {
    if (!isOpen || descTab !== 'reviews' || !descScrollEl || !reviewsListEl) return 0;
    return Math.max(0, reviewsListEl.getBoundingClientRect().top - descScrollEl.getBoundingClientRect().top + descScrollEl.scrollTop);
  });

  let modalReviewsVirtual = $derived.by(() => {
    const _v = reviewHeightsVersion;
    void _v;
    return computeVariableVirtualRange(
      steamReviews.length,
      (i) => (reviewHeightCache[i] ?? 150) + 16,
      Math.max(0, descScrollTop - modalReviewsOffsetTop),
      descViewportHeight,
      5
    );
  });
  let visibleModalReviews = $derived(steamReviews.slice(modalReviewsVirtual.startIndex, modalReviewsVirtual.endIndex));

  function measureModalReview(node: HTMLElement, idx: number) {
    const update = () => {
      const h = node.offsetHeight;
      if (h > 0 && reviewHeightCache[idx] !== h) {
        reviewHeightCache[idx] = h;
        requestAnimationFrame(() => (reviewHeightsVersion += 1));
      }
    };
    const ro = new ResizeObserver(update);
    ro.observe(node);
    update();
    return {
      update(nextIdx: number) {
        idx = nextIdx;
        update();
      },
      destroy: () => ro.disconnect()
    };
  }

  $effect(() => {
    if (!isOpen || !descScrollEl) return;
    descViewportHeight = descScrollEl.clientHeight || 560;
    const ro = new ResizeObserver(() => {
      if (descScrollEl) descViewportHeight = descScrollEl.clientHeight || 560;
    });
    ro.observe(descScrollEl);
    return () => ro.disconnect();
  });

  $effect(() => {
    if (!isOpen || descTab !== 'reviews' || !steamReviewsHasMore || !descScrollEl || !reviewsSentinelEl) return;
    if (typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting) && !isLoadingMoreReviews && !isLoadingReviews) {
          onLoadMoreReviews();
        }
      },
      { root: descScrollEl, rootMargin: '300px' }
    );
    observer.observe(reviewsSentinelEl);
    return () => observer.disconnect();
  });

  let availableTabs = $derived.by<DescModalTab[]>(() => {
    const list: DescModalTab[] = ['about', 'details', 'specs'];
    if (activeVariantsList && activeVariantsList.length > 1) list.push('variants');
    if (activeGame?.steamAppId && activeGame.steamAppId > 0) list.push('reviews');
    return list;
  });

  $effect(() => {
    if (isOpen && !availableTabs.includes(descTab)) {
      descTab = 'about';
    }
  });

  export function cycleTab(delta: number) {
    const tabs = availableTabs;
    if (tabs.length <= 1) return;
    const idx = tabs.indexOf(descTab);
    const next = tabs[(idx + delta + tabs.length) % tabs.length];
    sound.playTab();
    descTab = next;
  }

  onMount(() => {
    const onGamepadDir = (e: CustomEvent) => {
      if (!isOpen) return;
      const dir = e.detail?.dir;
      if (dir === 'DOWN') {
        descScrollEl?.scrollBy({ top: 180, behavior: 'smooth' });
      } else if (dir === 'UP') {
        descScrollEl?.scrollBy({ top: -180, behavior: 'smooth' });
      } else if (dir === 'LEFT') {
        cycleTab(-1);
      } else if (dir === 'RIGHT') {
        cycleTab(1);
      }
      e.preventDefault();
    };
    const onSubtabPrev = (e: Event) => {
      if (!isOpen) return;
      cycleTab(-1);
      e.preventDefault();
    };
    const onSubtabNext = (e: Event) => {
      if (!isOpen) return;
      cycleTab(1);
      e.preventDefault();
    };

    window.addEventListener('app:gamepad-dir', onGamepadDir as EventListener);
    window.addEventListener('app:subtab-prev', onSubtabPrev);
    window.addEventListener('app:subtab-next', onSubtabNext);
    return () => {
      window.removeEventListener('app:gamepad-dir', onGamepadDir as EventListener);
      window.removeEventListener('app:subtab-prev', onSubtabPrev);
      window.removeEventListener('app:subtab-next', onSubtabNext);
    };
  });
</script>

{#if isOpen}
  <div
    data-nav-zone="modal"
    class="fixed inset-0 z-50 bg-black/80 flex items-center justify-center p-4 sm:p-8 select-none"
  >
    <div class="bp-modal-panel w-full max-w-5xl h-[88vh] bg-[#0d1117] border border-white/10 rounded-none flex flex-col overflow-hidden">
      <!-- Top Bar -->
      <div class="px-6 sm:px-8 pt-5 pb-4 flex items-center justify-between flex-shrink-0 bg-[#0d1117] border-b border-white/[0.06]">
        <div class="min-w-0 flex-1 pr-4">
          <h2 class="text-base sm:text-xl font-bold text-white tracking-tight leading-snug truncate">
            {getDisplayTitle(activeGame) || 'Об игре'}
          </h2>
          {#if activeGame?.developers?.length || activeGame?.releaseDate}
            <div class="flex items-center gap-2 text-xs text-muted mt-0.5 truncate">
              {#if activeGame?.developers?.length}
                <span>{activeGame.developers.join(', ')}</span>
              {/if}
              {#if activeGame?.developers?.length && activeGame?.releaseDate}
                <span class="text-white/20">•</span>
              {/if}
              {#if activeGame?.releaseDate}
                <span>{activeGame.releaseDate}</span>
              {/if}
            </div>
          {/if}
        </div>

        <button
          data-nav-item
          data-nav-row
          type="button"
          class="px-3.5 h-9 rounded-none bg-white/[0.08] hover:bg-white/[0.14] text-white text-xs font-semibold flex items-center gap-2 cursor-pointer transition-colors"
          onclick={onClose}
        >
          <span>Закрыть</span>
          <span data-row-muted class="px-1.5 h-5 min-w-5 rounded-none bg-white/[0.12] font-mono text-[10px] flex items-center justify-center">{getGlyphLabel('back', inputStore.activeInputKind)}</span>
        </button>
      </div>

      <!-- Tabs Rail -->
      <div class="px-6 sm:px-8 border-b border-white/[0.08] flex items-center justify-between flex-shrink-0 bg-[#0d1117] gap-4">
        <div data-nav-orientation="horizontal" class="flex items-center gap-1 sm:gap-2 flex-1 min-w-0 overflow-x-auto no-scrollbar">
          <span class="hidden sm:inline-flex items-center justify-center px-1.5 h-5 min-w-5 rounded-none bg-white/[0.10] border border-white/10 font-mono text-[10px] font-semibold text-white/85 mr-1">
            {getGlyphLabel('lb', inputStore.activeInputKind)}
          </span>

          {#each [
            { id: 'about', label: 'Об игре' },
            { id: 'details', label: 'Сведения' },
            { id: 'specs', label: 'Системные требования' }
          ] as tabItem}
            <button
              data-nav-item
              type="button"
              class="relative whitespace-nowrap flex-shrink-0 px-3.5 sm:px-5 py-2.5 sm:py-3 text-xs sm:text-sm font-semibold transition-colors cursor-pointer focus:outline-none -mb-px {descTab === tabItem.id ? 'text-white font-bold border-b border-white' : 'text-muted hover:text-white border-b border-transparent'}"
              onclick={() => {
                descTab = tabItem.id as DescModalTab;
                sound.playTab();
              }}
            >
              {tabItem.label}
            </button>
          {/each}

          {#if activeVariantsList && activeVariantsList.length > 1}
            <button
              data-nav-item
              type="button"
              class="relative whitespace-nowrap flex-shrink-0 px-3.5 sm:px-5 py-2.5 sm:py-3 text-xs sm:text-sm font-semibold transition-colors cursor-pointer focus:outline-none -mb-px {descTab === 'variants' ? 'text-white font-bold border-b border-white' : 'text-muted hover:text-white border-b border-transparent'}"
              onclick={() => {
                descTab = 'variants';
                sound.playTab();
              }}
            >
              Все релизы ({activeVariantsList.length})
            </button>
          {/if}

          {#if activeGame?.steamAppId && activeGame.steamAppId > 0}
            <button
              data-nav-item
              type="button"
              class="relative whitespace-nowrap flex-shrink-0 px-3.5 sm:px-5 py-2.5 sm:py-3 text-xs sm:text-sm font-semibold transition-colors cursor-pointer focus:outline-none -mb-px {descTab === 'reviews' ? 'text-white font-bold border-b border-white' : 'text-muted hover:text-white border-b border-transparent'}"
              onclick={() => {
                descTab = 'reviews';
                sound.playTab();
              }}
            >
              Отзывы Steam {#if steamReviewsTotal > 0}<span class="text-xs opacity-75 font-mono">({steamReviewsTotal})</span>{/if}
            </button>
          {/if}

          <span class="hidden sm:inline-flex items-center justify-center px-1.5 h-5 min-w-5 rounded-none bg-white/[0.10] border border-white/10 font-mono text-[10px] font-semibold text-white/85 ml-1">
            {getGlyphLabel('rb', inputStore.activeInputKind)}
          </span>
        </div>

        <div class="hidden xl:flex items-center gap-1.5 text-[11px] text-[#8e95a2] flex-shrink-0">
          <span class="font-mono text-[10px] text-[#94a3b8]">{getGlyphLabel('bumper_lr', inputStore.activeInputKind)}</span>
          <span>вкладки</span>
        </div>
      </div>

      <!-- Body -->
      <div
        bind:this={descScrollEl}
        onscroll={() => {
          if (descScrollEl) descScrollTop = descScrollEl.scrollTop;
        }}
        class="flex-1 overflow-y-auto p-6 sm:p-10 scrollbar-none"
      >
        {#if descTab === 'about'}
          <div class="max-w-4xl mx-auto space-y-6">
            {#if activeGame?.detailedDescription}
              <div class="steam-html-content text-sm sm:text-base text-subtle leading-relaxed">
                {@html activeGame.detailedDescription}
              </div>
            {:else if activeGame?.shortDescription}
              <div class="text-sm sm:text-base text-subtle leading-relaxed">
                {@html activeGame.shortDescription}
              </div>
            {:else}
              <div class="text-sm text-[#64748b]">Описание отсутствует</div>
            {/if}

            {#if activeGame?.genres && activeGame.genres.length > 0}
              <div class="pt-6 border-t border-white/10 space-y-2">
                <span class="text-xs font-bold uppercase tracking-wider text-muted block">Жанры и теги</span>
                <div class="flex items-center gap-2 flex-wrap text-xs">
                  {#each activeGame.genres as genreName}
                    <span class="px-3 py-1 rounded-none bg-white/[0.06] text-white font-medium">{genreName}</span>
                  {/each}
                </div>
              </div>
            {/if}
          </div>
        {:else if descTab === 'details'}
          <div class="max-w-4xl mx-auto space-y-6">
            {#if activeGame?.reviewPercent || activeGame?.reviewScoreDesc}
              {@const isPositive = (activeGame.reviewPercent || 0) >= 70}
              {@const isMixed = (activeGame.reviewPercent || 0) >= 40 && (activeGame.reviewPercent || 0) < 70}
              <div class="p-5 rounded-none bg-panel border border-white/10 flex items-center gap-4">
                <div class="w-14 h-14 rounded-none flex items-center justify-center font-bold text-lg {isPositive ? 'bg-accent/15 text-accent' : isMixed ? 'bg-white/[0.08] text-[#cbd5e1]' : 'bg-rose-500/15 text-rose-400'}">
                  {activeGame.reviewPercent || 0}%
                </div>
                <div class="space-y-1">
                  <div class="text-base font-bold {isPositive ? 'text-accent' : isMixed ? 'text-white' : 'text-rose-400'}">
                    {activeGame.reviewScoreDesc || (isPositive ? 'Положительные' : isMixed ? 'Смешанные' : 'Отрицательные')}
                  </div>
                  {#if activeGame.totalReviews}
                    <div class="text-xs text-muted">
                      {activeGame.totalReviews.toLocaleString('ru-RU')} обзоров игроков в Steam
                    </div>
                  {/if}
                </div>
              </div>
            {:else if activeGame?.metacriticScore}
              <div class="p-5 rounded-none bg-panel border border-white/10 flex items-center gap-4">
                <div class="w-14 h-14 rounded-none bg-emerald-500/15 text-emerald-400 flex items-center justify-center font-black text-lg">
                  {activeGame.metacriticScore}
                </div>
                <div class="space-y-1">
                  <div class="text-base font-bold text-emerald-400">Metacritic Score</div>
                  <div class="text-xs text-muted">Оценка критиков</div>
                </div>
              </div>
            {/if}

            <div class="bg-panel border border-white/10 rounded-none p-6 divide-y divide-white/[0.06] text-sm">
              <div class="pb-3.5 flex items-center justify-between gap-4">
                <span class="text-muted">Разработчик</span>
                <span class="font-bold text-white text-right">{activeGame?.developers?.join(', ') || '—'}</span>
              </div>
              <div class="py-3.5 flex items-center justify-between gap-4">
                <span class="text-muted">Издатель</span>
                <span class="font-bold text-white text-right">{activeGame?.publishers?.join(', ') || '—'}</span>
              </div>
              <div class="py-3.5 flex items-center justify-between gap-4">
                <span class="text-muted">Дата выхода</span>
                <span class="font-bold text-white">{activeGame?.releaseDate || '—'}</span>
              </div>
              <div class="py-3.5 flex items-center justify-between gap-4">
                <span class="text-muted">Поддержка геймпада</span>
                <span class="font-bold {activeGame?.controllerSupport === 'full' ? 'text-accent' : 'text-subtle'}">
                  {activeGame?.controllerSupport === 'full' ? 'Полная поддержка геймпада' : 'Клавиатура / Мышь'}
                </span>
              </div>
              <div class="py-3.5 flex items-center justify-between gap-4">
                <span class="text-muted">Размер</span>
                <span class="font-mono font-bold text-white">{activeVariant?.sizeDisplay || activeGame?.sizeDisplay || '—'}</span>
              </div>
              <div class="py-3.5 flex items-center justify-between gap-4">
                <span class="text-muted">Источник</span>
                <span class="font-bold text-white">{downloadSourceName}</span>
              </div>
              <div class="py-3.5 flex items-center justify-between gap-4">
                <span class="text-muted">Steam AppID</span>
                <span class="font-mono text-subtle">{activeGame?.steamAppId && activeGame.steamAppId > 0 ? activeGame.steamAppId : 'Не привязан'}</span>
              </div>
              <div class="pt-3.5 flex items-center justify-between gap-4">
                <span class="text-muted">Папка загрузки</span>
                <span class="font-mono text-subtle truncate max-w-lg">{pageDetails?.localPath || targetDownloadPath}</span>
              </div>
            </div>
          </div>
        {:else if descTab === 'specs'}
          <div class="max-w-4xl mx-auto space-y-6">
            <span class="text-xs font-bold uppercase tracking-wider text-muted block">Системные требования</span>
            {#if activeGame?.pcRequirements}
              <div class="steam-html-content text-sm sm:text-base text-subtle leading-relaxed bg-panel border border-white/10 rounded-none p-6">
                {@html sanitizeSteamHtml(activeGame.pcRequirements)}
              </div>
            {:else}
              <div class="p-6 rounded-none bg-panel border border-white/10 text-sm text-[#64748b]">
                Информация о системных требованиях отсутствует
              </div>
            {/if}
          </div>
        {:else if descTab === 'variants'}
          <div class="divide-y divide-white/[0.06] max-w-4xl">
            <div class="text-xs text-muted pb-3 font-medium">
              Доступно релизов: {activeVariantsList.length}. Нажмите «Скачать» для выбора сборки.
            </div>
            {#each activeVariantsList as variant (variant.id)}
              {@const isSel = activeVariant?.id === variant.id}
              <div class="w-full flex items-center justify-between px-3 py-3.5 rounded-none {isSel ? 'bg-white/[0.08] text-white' : 'hover:bg-white/[0.04] text-muted'}">
                <div class="min-w-0 flex-1 pr-4">
                  <div class="text-sm font-semibold text-white truncate">{variant.rawName}</div>
                  <div class="text-xs text-[#64748b] font-mono flex items-center gap-2.5 mt-1">
                    <span>Источник: {variant.sourceType === 'torrent' || variant.magnetUri ? (formatTorrentSourceName(variant.torrentSource) || 'Торрент') : 'FTP-сервер'}</span>
                    {#if variant.sourceType === 'torrent' || variant.magnetUri}
                      <span class="text-white/20">•</span>
                      {#if variantSeeds[variant.id]?.loading}
                        <span class="text-[#64748b] animate-pulse">сиды: ...</span>
                      {:else if variantSeeds[variant.id]}
                        {@const s = variantSeeds[variant.id].seeders}
                        <span class="inline-flex items-center gap-0.5 {s > 0 ? 'text-emerald-400 font-semibold' : 'text-[#64748b]'}">
                          <UploadSimple class="w-3.5 h-3.5 stroke-[2.5]" />
                          <span>{s}</span>
                        </span>
                      {/if}
                    {/if}
                  </div>
                </div>

                <div class="flex items-center gap-4 font-mono text-xs flex-shrink-0">
                  <span class="{isSel ? 'text-accent font-bold' : 'text-muted'}">{variant.sizeDisplay}</span>
                  <button
                    data-nav-item
                    data-nav-row
                    type="button"
                    class="px-3.5 h-8 rounded-none bg-white text-[#07080a] font-semibold text-xs hover:bg-white/90 transition-colors cursor-pointer"
                    onclick={() => {
                      onDownloadVariant(variant.id);
                      onClose();
                    }}
                  >
                    Скачать
                  </button>
                </div>
              </div>
            {/each}
          </div>
        {:else if descTab === 'reviews'}
          <div class="max-w-4xl mx-auto space-y-6">
            <div class="flex flex-wrap items-center justify-between gap-4 pb-2">
              <div class="flex items-center gap-2.5">
                <ChatText class="w-5 h-5 text-accent flex-shrink-0" />
                <span class="text-sm font-bold uppercase tracking-wider text-white">Отзывы сообщества Steam</span>
                {#if steamReviewsTotal > 0}
                  <span class="text-xs text-muted">({steamReviewsTotal.toLocaleString('ru-RU')})</span>
                {/if}
              </div>

              <div class="flex items-center gap-3">
                <div class="inline-flex items-center gap-1 text-xs">
                  <button
                    data-nav-item
                    type="button"
                    class="px-3 py-1.5 rounded-none font-medium cursor-pointer transition-colors {reviewLanguage === 'russian' ? 'bg-white/15 text-white font-bold' : 'text-white/50 hover:text-white hover:bg-white/[0.05]'}"
                    onclick={() => onLanguageChange('russian')}
                  >
                    Русские
                  </button>
                  <button
                    data-nav-item
                    type="button"
                    class="px-3 py-1.5 rounded-none font-medium cursor-pointer transition-colors {reviewLanguage === 'all' ? 'bg-white/15 text-white font-bold' : 'text-white/50 hover:text-white hover:bg-white/[0.05]'}"
                    onclick={() => onLanguageChange('all')}
                  >
                    Все языки
                  </button>
                </div>

                <button
                  data-nav-item
                  type="button"
                  class="px-3.5 py-2 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-white text-xs font-semibold flex items-center gap-1.5 transition-colors cursor-pointer"
                  onclick={onOpenSteamStore}
                >
                  <SteamLogo size={14} weight="bold" />
                  <span>В Steam</span>
                  <ExternalLink class="w-3 h-3 text-muted" />
                </button>
              </div>
            </div>

            {#if isLoadingReviews}
              <div class="space-y-4">
                {#each [1, 2, 3] as _}
                  <div class="p-5 rounded-none bg-white/[0.025] space-y-3 animate-pulse">
                    <div class="h-5 w-32 bg-white/10 rounded-none"></div>
                    <div class="h-3.5 w-full bg-white/5 rounded-none"></div>
                    <div class="h-3.5 w-3/4 bg-white/5 rounded-none"></div>
                  </div>
                {/each}
              </div>
            {:else if steamReviews.length === 0}
              <div class="py-10 text-center text-sm text-muted space-y-2">
                <p>Отзывов не найдено{reviewLanguage === 'russian' ? ' на русском языке' : ''}.</p>
                {#if reviewLanguage === 'russian'}
                  <button
                    data-nav-item
                    data-nav-row
                    type="button"
                    class="text-accent hover:text-white underline font-medium cursor-pointer"
                    onclick={() => onLanguageChange('all')}
                  >
                    Показать отзывы на всех языках
                  </button>
                {/if}
              </div>
            {:else}
              <div bind:this={reviewsListEl} class="relative w-full" style="height: {modalReviewsVirtual.totalHeight}px;">
                <div class="space-y-4" style="transform: translateY({modalReviewsVirtual.offsetY}px); will-change: transform;">
                {#each visibleModalReviews as rev, idx (rev.id)}
                  {@const absIdx = modalReviewsVirtual.startIndex + idx}
                  <div use:measureModalReview={absIdx} class="p-5 rounded-none bg-[#11141c] border border-white/[0.06] space-y-3">
                    <div class="flex flex-wrap items-center justify-between gap-2.5">
                      <div class="flex items-center gap-2.5">
                        <span class="inline-flex items-center gap-1.5 text-xs font-semibold {rev.votedUp ? 'text-accent' : 'text-rose-400'}">
                          {#if rev.votedUp}
                            <ThumbsUp class="w-3.5 h-3.5" weight="fill" />
                            <span>Рекомендую</span>
                          {:else}
                            <ThumbsDown class="w-3.5 h-3.5" weight="fill" />
                            <span>Не рекомендую</span>
                          {/if}
                        </span>
                        <span class="text-xs text-white/90 font-medium">{rev.playtimeHours} всего</span>
                        {#if rev.playtimeAtReview}
                          <span class="text-xs text-muted">({rev.playtimeAtReview} на момент отзыва)</span>
                        {/if}
                      </div>
                      <span class="text-xs text-muted">{formatReviewDate(rev.timestampCreated)}</span>
                    </div>

                    <div class="text-[13px] text-subtle leading-relaxed break-words">
                      {@html formatSteamReviewBBCode(rev.review)}
                    </div>

                    {#if rev.votesUp > 0 || rev.votesFunny > 0}
                      <div class="pt-2.5 flex items-center gap-4 text-xs text-muted border-t border-white/[0.04]">
                        {#if rev.votesUp > 0}
                          <span class="inline-flex items-center gap-1.5">
                            <ThumbsUp class="w-3.5 h-3.5" />
                            <span>{rev.votesUp.toLocaleString('ru-RU')} полезно</span>
                          </span>
                        {/if}
                        {#if rev.votesFunny > 0}
                          <span class="inline-flex items-center gap-1.5">
                            <Smiley class="w-3.5 h-3.5" />
                            <span>{rev.votesFunny.toLocaleString('ru-RU')}</span>
                          </span>
                        {/if}
                      </div>
                    {/if}
                  </div>
                {/each}
                </div>
              </div>

              {#if steamReviewsHasMore}
                <div bind:this={reviewsSentinelEl} class="h-10 flex items-center justify-center text-xs text-[#8e95a2] gap-2">
                  {#if isLoadingMoreReviews}
                    <RefreshCw class="w-4 h-4 animate-spin text-accent" />
                    <span>Загрузка отзывов...</span>
                  {/if}
                </div>
              {/if}
            {/if}
          </div>
        {/if}
      </div>
    </div>
  </div>
{/if}
