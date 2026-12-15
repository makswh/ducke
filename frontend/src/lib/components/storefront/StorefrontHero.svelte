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
    class="space-y-3"
    onmouseenter={() => onHoverChange(true)}
    onmouseleave={() => {
      onHoverChange(false);
      previewIndex = 0;
    }}
  >
    <!-- Header line -->
    <div class="flex items-center justify-between gap-4">
      <div class="flex items-center gap-2 min-w-0">
        <span class="text-[11px] font-medium text-white/50 uppercase tracking-wider shrink-0">
          {activeSlide.reasonLabel}
        </span>
        {#if activeSlide.compilationTitle}
          <span class="text-[11px] text-white/25 hidden sm:inline">·</span>
          <span class="text-[12px] text-white/65 truncate max-w-[320px] sm:max-w-[480px]">
            {activeSlide.compilationTitle}
          </span>
        {/if}
      </div>

      {#if slides.length > 1}
        <div class="flex items-center gap-1.5">
          {#each slides as _, idx}
            <button
              type="button"
              aria-label="Слайд {idx + 1}"
              onclick={() => selectSlide(idx)}
              class="h-[3px] rounded-full transition-all duration-150 cursor-pointer {currentIndex === idx ? 'w-5 bg-white/90' : 'w-2 bg-white/20 hover:bg-white/40'}"
            ></button>
          {/each}
        </div>
      {/if}
    </div>

    <!-- Open 2-column layout (NO outer box, NO borders, NO shadows) -->
    <div class="grid grid-cols-12 gap-5 lg:gap-7 items-stretch">
      <!-- Left Main Stage -->
      <div
        role="button"
        tabindex="0"
        onclick={() => onSelectGame(hero)}
        onkeydown={(e) => e.key === 'Enter' && onSelectGame(hero)}
        class="col-span-12 lg:col-span-8 relative min-h-[260px] sm:min-h-[340px] lg:min-h-[400px] rounded-[10px] overflow-hidden bg-black/50 cursor-pointer group flex items-center justify-center select-none"
      >
        {#if mainImage}
          <img
            src={mainImage}
            alt={getDisplayTitle(hero)}
            class="w-full h-full object-cover object-center brightness-[0.94] group-hover:brightness-100 transition-[filter] duration-150"
          />
        {:else}
          <div class="w-full h-full flex items-center justify-center text-white/20">
            <GameController size={40} weight="regular" />
          </div>
        {/if}

        <div class="absolute inset-0 bg-gradient-to-t from-black/85 via-black/15 to-transparent pointer-events-none"></div>

        {#if slides.length > 1}
          <button
            type="button"
            aria-label="Предыдущая игра"
            onclick={(e) => {
              e.stopPropagation();
              previewIndex = 0;
              onPrev();
            }}
            class="absolute left-3 top-1/2 -translate-y-1/2 w-9 h-9 rounded-full bg-black/55 hover:bg-black/80 text-white/80 hover:text-white opacity-0 group-hover:opacity-100 focus-visible:opacity-100 transition-opacity duration-150 flex items-center justify-center cursor-pointer z-20"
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
            class="absolute right-3 top-1/2 -translate-y-1/2 w-9 h-9 rounded-full bg-black/55 hover:bg-black/80 text-white/80 hover:text-white opacity-0 group-hover:opacity-100 focus-visible:opacity-100 transition-opacity duration-150 flex items-center justify-center cursor-pointer z-20"
          >
            <CaretRight size={18} weight="bold" />
          </button>
        {/if}

        <div class="absolute bottom-5 left-5 right-5 pointer-events-none z-10">
          <h2 class="text-xl sm:text-2xl lg:text-[28px] font-medium text-white tracking-tight truncate">
            {getDisplayTitle(hero)}
          </h2>
          {#if (hero.genres && hero.genres.length > 0) || releaseYear}
            <div class="flex items-center gap-2 mt-1 text-[12.5px] text-white/65 truncate">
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

      <!-- Right Open Column (no container box, no borders) -->
      <div class="col-span-12 lg:col-span-4 flex flex-col justify-between py-0.5 gap-4">
        <div class="space-y-4">
          {#if hero.shortDescription}
            <p class="text-[13px] text-white/70 leading-relaxed line-clamp-3">
              {hero.shortDescription}
            </p>
          {/if}

          <!-- 2x2 Screenshot Strip -->
          <div class="space-y-1.5">
            <div class="flex items-center justify-between">
              <span class="text-[11px] text-white/40 uppercase tracking-wider">Скриншоты</span>
              {#if heroScreens.length > 0}
                <span class="text-[11px] font-mono text-white/35 tabular-nums">
                  {previewIndex === 0 ? 1 : previewIndex} / {heroScreens.length}
                </span>
              {/if}
            </div>
            <div class="grid grid-cols-2 gap-2">
              {#if heroScreens.length > 0}
                {#each heroScreens as sUrl, sIdx}
                  <button
                    type="button"
                    onmouseenter={() => (previewIndex = sIdx + 1)}
                    onfocus={() => (previewIndex = sIdx + 1)}
                    onclick={() => (previewIndex = sIdx + 1)}
                    class="relative aspect-[16/9] rounded-[6px] overflow-hidden bg-white/[0.03] transition-opacity duration-150 cursor-pointer {previewIndex === sIdx + 1 || (previewIndex === 0 && sIdx === 0) ? 'opacity-100' : 'opacity-50 hover:opacity-85'}"
                  >
                    <img src={sUrl} alt="Скриншот {sIdx + 1}" class="w-full h-full object-cover" />
                  </button>
                {/each}
              {:else}
                {#each [1, 2, 3, 4] as _}
                  <div class="aspect-[16/9] rounded-[6px] bg-white/[0.03]"></div>
                {/each}
              {/if}
            </div>
          </div>

          <!-- Clean borderless facts -->
          <div class="space-y-1.5 text-[12px] pt-1">
            {#if hero.reviewScoreDesc || hero.reviewPercent}
              <div class="flex items-center justify-between gap-2">
                <span class="text-white/45">Обзоры</span>
                <span class="{(hero.reviewPercent || 0) >= 70 ? 'text-[#66c0f4]' : 'text-amber-400'}">
                  {hero.reviewScoreDesc || `${hero.reviewPercent}%`}
                  {#if hero.totalReviews}
                    <span class="text-[11px] font-mono text-white/40 ml-1 tabular-nums">
                      ({hero.totalReviews.toLocaleString('ru-RU')})
                    </span>
                  {/if}
                </span>
              </div>
            {/if}

            {#if hero.sizeDisplay}
              <div class="flex items-center justify-between gap-2">
                <span class="text-white/45">Размер</span>
                <span class="font-mono text-white/75 tabular-nums">{hero.sizeDisplay}</span>
              </div>
            {/if}

            {#if hero.controllerSupport?.toLowerCase() === 'full'}
              <div class="flex items-center justify-between gap-2">
                <span class="text-white/45">Управление</span>
                <span class="text-white/75 flex items-center gap-1.5">
                  <GameController size={13} weight="regular" class="text-white/55" />
                  <span>Геймпад</span>
                </span>
              </div>
            {/if}
          </div>
        </div>

        <!-- Flat borderless action buttons -->
        <div class="flex items-center gap-2 pt-1">
          <button
            type="button"
            onclick={() => onSelectGame(hero)}
            class="flex-1 h-10 px-5 rounded-[6px] bg-white text-[#07080a] font-medium text-[12.5px] hover:bg-white/90 transition-colors cursor-pointer"
          >
            Открыть страницу
          </button>

          <button
            type="button"
            onclick={() => onToggleFavorite(hero)}
            title={fav ? 'Убрать из избранного' : 'В избранное'}
            aria-label={fav ? 'Убрать из избранного' : 'В избранное'}
            class="h-10 w-10 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] transition-colors cursor-pointer flex items-center justify-center {fav ? 'text-[#66c0f4]' : 'text-white/80 hover:text-white'}"
          >
            <BookmarkSimple size={16} weight={fav ? 'fill' : 'regular'} />
          </button>

          <button
            type="button"
            onclick={() => onStartDownload(hero)}
            title="Скачать"
            aria-label="Скачать"
            class="h-10 w-10 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-white/80 hover:text-white transition-colors cursor-pointer flex items-center justify-center"
          >
            <DownloadSimple size={16} weight="regular" />
          </button>
        </div>
      </div>
    </div>
  </section>
{/if}
