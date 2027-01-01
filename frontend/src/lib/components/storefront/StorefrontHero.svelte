<script lang="ts">
  import {
    CaretLeft,
    CaretRight,
    DownloadSimple,
    BookmarkSimple,
    GameController
  } from 'phosphor-svelte';
  import type { GameEntity } from '../../types/game';
  import type { HeroSlideItem } from '../../utils/storefrontRecommendations';
  import { getDisplayTitle } from '../../utils/titleUtils';
  import { sanitizeMediaUrl, formatReleaseYear } from '../../utils/mediaUtils';

  let {
    slides = [] as HeroSlideItem[],
    currentIndex = $bindable(0),
    heroScreensCache = {} as Record<number, string[]>,
    isFavorite = (g: GameEntity) => false,
    onSelectGame = (g: GameEntity) => {},
    onStartDownload = (g: GameEntity) => {},
    onToggleFavorite = (g: GameEntity) => {},
    onNext = () => {},
    onPrev = () => {},
    onHoverChange = (hovered: boolean) => {}
  }: {
    slides?: HeroSlideItem[];
    currentIndex?: number;
    heroScreensCache?: Record<number, string[]>;
    isFavorite?: (g: GameEntity) => boolean;
    onSelectGame?: (g: GameEntity) => void;
    onStartDownload?: (g: GameEntity) => void;
    onToggleFavorite?: (g: GameEntity) => void;
    onNext?: () => void;
    onPrev?: () => void;
    onHoverChange?: (hovered: boolean) => void;
  } = $props();

  let previewIndex = $state<number>(0);

  let activeSlide = $derived(slides[currentIndex] || slides[0] || null);
  let hero = $derived(activeSlide?.game || null);

  let heroScreens = $derived.by<string[]>(() => {
    if (!hero) return [];
    const cached = heroScreensCache[hero.id];
    const raw =
      cached && cached.length > 0
        ? cached
        : Array.isArray(hero.screenshots) && hero.screenshots.length > 0
          ? hero.screenshots
          : [];
    return raw.slice(0, 4).map((u) => sanitizeMediaUrl(u));
  });

  let mainImage = $derived.by<string>(() => {
    if (!hero) return '';
    if (previewIndex > 0 && heroScreens[previewIndex - 1]) {
      return heroScreens[previewIndex - 1];
    }
    return sanitizeMediaUrl(
      heroScreens[0] || hero.backgroundImage || hero.headerImage || ''
    );
  });

  let fav = $derived(hero ? isFavorite(hero) : false);
  let releaseYear = $derived(hero ? formatReleaseYear(hero.releaseDate) : '');

  function selectSlide(idx: number) {
    currentIndex = idx;
    previewIndex = 0;
  }
</script>

{#if activeSlide && hero}
  <section
    aria-label="Главное на Витрине"
    class="w-full border-b border-white/[0.06]"
    onmouseenter={() => onHoverChange(true)}
    onmouseleave={() => {
      onHoverChange(false);
      previewIndex = 0;
    }}
  >
    <!-- Full-bleed flush 12-column SteamOS 3 Cinema Stage -->
    <div class="grid grid-cols-12 gap-0 w-full">
      <!-- Left 8 Columns: Main Visual Stage + Flush Slide Bar -->
      <div class="col-span-12 lg:col-span-8 lg:border-r border-white/[0.06] flex flex-col min-w-0 bg-black">
        <div
          data-surface="dark"
          role="button"
          tabindex="0"
          onclick={() => onSelectGame(hero)}
          onkeydown={(e) => e.key === 'Enter' && onSelectGame(hero)}
          class="relative flex-1 min-h-[260px] sm:min-h-[340px] lg:min-h-[410px] w-full overflow-hidden bg-black cursor-pointer group select-none"
        >
          {#if mainImage}
            <img
              src={mainImage}
              alt={getDisplayTitle(hero)}
              class="absolute inset-0 w-full h-full object-cover object-center"
            />
          {:else}
            <div class="absolute inset-0 flex items-center justify-center text-white/20">
              <GameController size={40} weight="regular" />
            </div>
          {/if}

          <div class="absolute inset-0 bg-gradient-to-t from-black/90 via-black/25 to-black/15 pointer-events-none"></div>

          <!-- Top-left editorial kicker bar -->
          <div class="absolute top-0 left-0 z-10 px-4 py-2 bg-black/80 pointer-events-none flex items-center gap-2 max-w-[85%]">
            <span class="text-[10.5px] font-semibold uppercase tracking-[0.12em] text-white/85 shrink-0">
              {activeSlide.reasonLabel}
            </span>
            {#if activeSlide.compilationTitle}
              <span class="text-[10.5px] text-white/35 hidden sm:inline">·</span>
              <span class="text-[11px] text-white/70 truncate">
                {activeSlide.compilationTitle}
              </span>
            {/if}
          </div>

          {#if slides.length > 1}
            <button
              type="button"
              aria-label="Предыдущая игра"
              onclick={(e) => {
                e.stopPropagation();
                previewIndex = 0;
                onPrev();
              }}
              class="absolute left-0 top-1/2 -translate-y-1/2 w-10 h-14 rounded-none bg-black/75 hover:bg-white hover:text-black text-white opacity-0 group-hover:opacity-100 focus-visible:opacity-100 transition-opacity duration-150 flex items-center justify-center cursor-pointer z-20"
            >
              <CaretLeft size={18} weight="bold" />
            </button>

            <button
              type="button"
              aria-label="Следующая игра"
              onclick={(e) => {
                e.stopPropagation();
                previewIndex = 0;
                onNext();
              }}
              class="absolute right-0 top-1/2 -translate-y-1/2 w-10 h-14 rounded-none bg-black/75 hover:bg-white hover:text-black text-white opacity-0 group-hover:opacity-100 focus-visible:opacity-100 transition-opacity duration-150 flex items-center justify-center cursor-pointer z-20"
            >
              <CaretRight size={18} weight="bold" />
            </button>
          {/if}

          <div class="absolute bottom-5 left-6 right-6 pointer-events-none z-10">
            <h2 class="text-2xl sm:text-3xl font-semibold text-white tracking-tight truncate">
              {getDisplayTitle(hero)}
            </h2>
            {#if (hero.genres && hero.genres.length > 0) || releaseYear}
              <div class="flex items-center gap-2 mt-1 text-xs text-white/70 truncate">
                {#if hero.genres && hero.genres.length > 0}
                  <span>{hero.genres.slice(0, 3).join(' · ')}</span>
                {/if}
                {#if hero.genres?.length && releaseYear}
                  <span>·</span>
                {/if}
                {#if releaseYear}
                  <span>{releaseYear}</span>
                {/if}
              </div>
            {/if}
          </div>
        </div>

        <!-- Flush Bottom Slide Bar -->
        {#if slides.length > 1}
          <div data-surface="dark" class="h-11 bg-[#07080a] border-t border-white/[0.06] flex items-stretch select-none flex-shrink-0">
            <div class="px-4 flex items-center text-[11px] font-mono text-white/55 tabular-nums border-r border-white/[0.06] shrink-0">
              {String(currentIndex + 1).padStart(2, '0')} / {String(slides.length).padStart(2, '0')}
            </div>
            <div class="flex-1 flex items-stretch gap-[2px] px-3 py-[20px]">
              {#each slides as _, idx}
                <button
                  type="button"
                  aria-label="Слайд {idx + 1}"
                  onclick={() => selectSlide(idx)}
                  class="flex-1 h-full rounded-none transition-colors duration-150 cursor-pointer {currentIndex === idx ? 'bg-white' : 'bg-white/20 hover:bg-white/45'}"
                ></button>
              {/each}
            </div>
            <div class="flex items-stretch border-l border-white/[0.06] shrink-0">
              <button
                type="button"
                aria-label="Предыдущая игра"
                onclick={() => {
                  previewIndex = 0;
                  onPrev();
                }}
                class="w-11 h-full rounded-none hover:bg-white hover:text-black text-white/70 flex items-center justify-center transition-colors cursor-pointer"
              >
                <CaretLeft size={14} weight="bold" />
              </button>
              <button
                type="button"
                aria-label="Следующая игра"
                onclick={() => {
                  previewIndex = 0;
                  onNext();
                }}
                class="w-11 h-full rounded-none border-l border-white/[0.06] hover:bg-white hover:text-black text-white/70 flex items-center justify-center transition-colors cursor-pointer"
              >
                <CaretRight size={14} weight="bold" />
              </button>
            </div>
          </div>
        {/if}
      </div>

      <!-- Right 4 Columns: Flush 2x2 Screenshot Matrix + Swiss Dossier + Flush Action Bar -->
      <div class="col-span-12 lg:col-span-4 flex flex-col min-w-0 bg-canvas border-t lg:border-t-0 border-white/[0.06]">
        <!-- Flush 2x2 Screenshot Matrix -->
        <div data-surface="dark" class="grid grid-cols-2 gap-[2px] bg-[#07080a] border-b border-white/[0.06] flex-shrink-0">
          {#if heroScreens.length > 0}
            {#each heroScreens as sUrl, sIdx}
              {@const isSelected = previewIndex === sIdx + 1 || (previewIndex === 0 && sIdx === 0)}
              <button
                type="button"
                onmouseenter={() => (previewIndex = sIdx + 1)}
                onfocus={() => (previewIndex = sIdx + 1)}
                onclick={() => (previewIndex = sIdx + 1)}
                class="relative aspect-[16/9] rounded-none overflow-hidden bg-black transition-opacity duration-150 cursor-pointer {isSelected ? 'opacity-100' : 'opacity-45 hover:opacity-85'}"
              >
                <img src={sUrl} alt="Скриншот {sIdx + 1}" class="w-full h-full object-cover" />
                {#if isSelected}
                  <span class="absolute bottom-0 inset-x-0 h-[2px] bg-accent z-10"></span>
                {/if}
              </button>
            {/each}
          {:else}
            {#each [1, 2, 3, 4] as _}
              <div class="aspect-[16/9] rounded-none bg-panel"></div>
            {/each}
          {/if}
        </div>

        <!-- Info Body -->
        <div class="px-6 py-5 space-y-4 flex-1">
          {#if hero.shortDescription}
            <p class="text-[13px] text-white/75 leading-[1.6] line-clamp-3">
              {hero.shortDescription}
            </p>
          {/if}

          <!-- Clean borderless facts -->
          <dl class="space-y-2 text-xs">
            {#if hero.reviewScoreDesc || hero.reviewPercent}
              <div class="flex items-baseline justify-between gap-3">
                <dt class="text-white/45 flex-shrink-0">Обзоры</dt>
                <dd class="text-right {(hero.reviewPercent || 0) >= 70 ? 'text-accent' : 'text-amber-400'}">
                  {hero.reviewScoreDesc || `${hero.reviewPercent}%`}
                  {#if hero.totalReviews}
                    <span class="text-[11px] font-mono text-white/40 ml-1 tabular-nums">
                      ({hero.totalReviews.toLocaleString('ru-RU')})
                    </span>
                  {/if}
                </dd>
              </div>
            {/if}

            {#if hero.sizeDisplay}
              <div class="flex items-baseline justify-between gap-3">
                <dt class="text-white/45 flex-shrink-0">Размер</dt>
                <dd class="font-mono text-white/80 tabular-nums text-right">{hero.sizeDisplay}</dd>
              </div>
            {/if}

            {#if hero.controllerSupport?.toLowerCase() === 'full'}
              <div class="flex items-baseline justify-between gap-3">
                <dt class="text-white/45 flex-shrink-0">Управление</dt>
                <dd class="text-white/80 flex items-center gap-1.5 whitespace-nowrap">
                  <GameController size={13} weight="regular" class="text-white/55" />
                  <span>Геймпад</span>
                </dd>
              </div>
            {/if}
          </dl>
        </div>

        <!-- Flush Edge-to-Edge Action Bar -->
        <div class="border-t border-white/[0.06] flex items-stretch h-11 mt-auto flex-shrink-0">
          <button
            data-nav-item
            type="button"
            onclick={() => onSelectGame(hero)}
            class="flex-1 px-5 rounded-none bg-white text-canvas hover:bg-white/90 text-[11.5px] font-semibold uppercase tracking-[0.08em] cursor-pointer transition-colors"
          >
            Открыть страницу
          </button>

          <button
            data-nav-item
            type="button"
            onclick={() => onToggleFavorite(hero)}
            title={fav ? 'Убрать из избранного' : 'В избранное'}
            aria-label={fav ? 'Убрать из избранного' : 'В избранное'}
            class="w-11 h-full rounded-none border-l border-white/[0.06] bg-panel/60 hover:bg-white/[0.08] flex items-center justify-center cursor-pointer transition-colors {fav ? 'text-accent' : 'text-white/75 hover:text-white'}"
          >
            <BookmarkSimple size={16} weight={fav ? 'fill' : 'regular'} />
          </button>

          <button
            data-nav-item
            type="button"
            onclick={() => onStartDownload(hero)}
            title="Скачать"
            aria-label="Скачать"
            class="w-11 h-full rounded-none border-l border-white/[0.06] bg-panel/60 hover:bg-white/[0.08] text-white/75 hover:text-white flex items-center justify-center cursor-pointer transition-colors"
          >
            <DownloadSimple size={16} weight="regular" />
          </button>
        </div>
      </div>
    </div>
  </section>
{/if}
