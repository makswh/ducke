<script lang="ts">
  import {
    SteamLogo,
    ArrowSquareOut as ExternalLink,
    ThumbsUp,
    ThumbsDown,
    Smiley,
    CaretDown as ChevronDown,
    ArrowsClockwise as RefreshCw
  } from 'phosphor-svelte';
  import type { GameEntity, SteamAnonymizedReview } from '../../types/game';
  import { formatSteamReviewBBCode, formatReviewDate } from '../../utils/steamReviewFormatter';
  import { formatReviewsCountRu } from '../../utils/gameDetailHelpers';

  let {
    game,
    steamReviews = [] as SteamAnonymizedReview[],
    steamReviewsTotal = 0,
    steamReviewsHasMore = false,
    isLoadingReviews = false,
    isLoadingMoreReviews = false,
    reviewsError = '',
    reviewLanguage = 'russian' as 'russian' | 'all',
    expandedReviewIds = {} as Record<string, boolean>,
    onLanguageChange = (_lang: 'russian' | 'all') => {},
    onOpenSteamStore = () => {},
    onRetryLoad = () => {},
    onLoadMore = () => {},
    onToggleExpand = (_id: string) => {}
  }: {
    game: GameEntity;
    steamReviews?: SteamAnonymizedReview[];
    steamReviewsTotal?: number;
    steamReviewsHasMore?: boolean;
    isLoadingReviews?: boolean;
    isLoadingMoreReviews?: boolean;
    reviewsError?: string;
    reviewLanguage?: 'russian' | 'all';
    expandedReviewIds?: Record<string, boolean>;
    onLanguageChange?: (lang: 'russian' | 'all') => void;
    onOpenSteamStore?: () => void;
    onRetryLoad?: () => void;
    onLoadMore?: () => void;
    onToggleExpand?: (id: string) => void;
  } = $props();
</script>

<div>
  <!-- Sentiment Telemetry Header -->
  <div class="px-6 sm:px-8 py-5 border-b border-white/[0.06] bg-panel/30 flex flex-wrap items-center justify-between gap-6">
    <div class="flex items-center gap-4">
      {#if game.reviewPercent && game.reviewPercent > 0}
        {@const isPositive = game.reviewPercent >= 70}
        {@const isMixed = game.reviewPercent >= 40 && game.reviewPercent < 70}
        <span class="text-3xl font-bold font-mono tabular-nums {isPositive ? 'text-accent' : isMixed ? 'text-amber-400' : 'text-rose-400'}">
          {game.reviewPercent}%
        </span>
      {/if}
      <div class="space-y-0.5">
        <div class="text-sm font-medium text-white">
          {game.reviewScoreDesc || 'Отзывы игроков Steam'}
        </div>
        {#if (game.totalReviews || steamReviewsTotal) > 0}
          <div class="text-xs font-mono text-white/45 tabular-nums">
            {formatReviewsCountRu(game.totalReviews || steamReviewsTotal)}
          </div>
        {/if}
      </div>
    </div>

    <div class="flex items-center gap-2">
      <div class="inline-flex gap-1 text-xs">
        <button
          type="button"
          class="px-3.5 py-1.5 rounded-none transition-colors duration-150 cursor-pointer text-xs {reviewLanguage === 'russian' ? 'bg-white/[0.12] text-white font-medium' : 'bg-white/[0.04] text-white/55 hover:text-white hover:bg-white/[0.08]'}"
          onclick={() => onLanguageChange('russian')}
        >
          Русские
        </button>
        <button
          type="button"
          class="px-3.5 py-1.5 rounded-none transition-colors duration-150 cursor-pointer text-xs {reviewLanguage === 'all' ? 'bg-white/[0.12] text-white font-medium' : 'bg-white/[0.04] text-white/55 hover:text-white hover:bg-white/[0.08]'}"
          onclick={() => onLanguageChange('all')}
        >
          Все
        </button>
      </div>

      <button
        data-nav-item
        type="button"
        class="hidden sm:inline-flex items-center gap-1.5 text-xs text-white/65 hover:text-white px-3.5 py-1.5 rounded-none bg-white/[0.05] hover:bg-white/[0.11] transition-colors duration-150 cursor-pointer"
        onclick={onOpenSteamStore}
        title="Открыть в Steam"
      >
        <SteamLogo size={13} weight="bold" />
        <span>Открыть в Steam</span>
        <ExternalLink class="w-3 h-3 text-white/40" />
      </button>
    </div>
  </div>

  <!-- Review Ledger Rows -->
  {#if isLoadingReviews}
    <div class="divide-y divide-white/[0.05]">
      {#each [1, 2, 3] as _}
        <div class="px-6 sm:px-8 py-6 flex flex-col md:flex-row gap-4 md:gap-6 animate-pulse">
          <div class="md:w-36 lg:w-40 flex-shrink-0 space-y-2">
            <div class="h-4 w-28 bg-white/[0.07] rounded-none"></div>
            <div class="h-3 w-20 bg-white/[0.05] rounded-none"></div>
          </div>
          <div class="flex-1 space-y-2">
            <div class="h-3 w-full bg-white/[0.04] rounded-none"></div>
            <div class="h-3 w-5/6 bg-white/[0.04] rounded-none"></div>
            <div class="h-3 w-2/3 bg-white/[0.04] rounded-none"></div>
          </div>
        </div>
      {/each}
    </div>
  {:else if reviewsError && steamReviews.length === 0}
    <div class="px-6 py-12 text-center text-xs text-white/45 space-y-2.5">
      <p>Не удалось загрузить отзывы Steam.</p>
      <p class="text-[11px] text-white/35 break-words">{reviewsError}</p>
      <button
        type="button"
        class="px-4 py-1.5 rounded-none bg-white/[0.05] hover:bg-white/[0.11] text-accent hover:text-white cursor-pointer transition-colors duration-150"
        onclick={onRetryLoad}
      >
        Повторить
      </button>
    </div>
  {:else if steamReviews.length === 0}
    <div class="px-6 py-12 text-center text-xs text-white/45 space-y-2">
      <p>Отзывов нет{reviewLanguage === 'russian' ? ' на русском' : ''}.</p>
      {#if reviewLanguage === 'russian'}
        <button
          type="button"
          class="text-accent hover:text-white cursor-pointer transition-colors duration-150"
          onclick={() => onLanguageChange('all')}
        >
          Показать на всех языках
        </button>
      {/if}
    </div>
  {:else}
    <div class="divide-y divide-white/[0.05]">
      {#each steamReviews as rev (rev.id)}
        {@const isExpanded = !!expandedReviewIds[rev.id]}
        {@const isLong = rev.review.length > 340 || rev.review.split('\n').length > 5}

        <div class="px-6 sm:px-8 py-6 hover:bg-white/[0.02] transition-colors duration-150 flex flex-col md:flex-row gap-4 md:gap-6">
          <!-- Left Meta Rail -->
          <div class="md:w-36 lg:w-40 flex-shrink-0 space-y-1.5 text-xs">
            {#if rev.votedUp}
              <div class="inline-flex items-center gap-1.5 text-accent font-medium">
                <ThumbsUp class="w-3.5 h-3.5" weight="fill" />
                <span>Рекомендую</span>
              </div>
            {:else}
              <div class="inline-flex items-center gap-1.5 text-rose-400 font-medium">
                <ThumbsDown class="w-3.5 h-3.5" weight="fill" />
                <span>Не рекомендую</span>
              </div>
            {/if}

            <div class="font-mono text-white/60 tabular-nums">
              {String(rev.playtimeHours ?? '').includes('ч') ? rev.playtimeHours : `${rev.playtimeHours} ч.`}
            </div>
            <div class="font-mono text-[11px] text-white/40 tabular-nums">
              {formatReviewDate(rev.timestampCreated)}
            </div>

            {#if rev.votesUp > 0 || rev.votesFunny > 0}
              <div class="flex flex-wrap items-center gap-3 pt-1 text-[11px] text-white/40 tabular-nums">
                {#if rev.votesUp > 0}
                  <span class="inline-flex items-center gap-1">
                    <ThumbsUp class="w-3 h-3" />
                    <span>{rev.votesUp.toLocaleString('ru-RU')}</span>
                  </span>
                {/if}
                {#if rev.votesFunny > 0}
                  <span class="inline-flex items-center gap-1">
                    <Smiley class="w-3.5 h-3.5" />
                    <span>{rev.votesFunny.toLocaleString('ru-RU')}</span>
                  </span>
                {/if}
              </div>
            {/if}
          </div>

          <!-- Right Prose Column -->
          <div class="flex-1 min-w-0 max-w-[72ch] space-y-2.5">
            <div class="relative">
              <div
                class="text-[13.5px] text-white/80 leading-relaxed break-words font-normal {isLong && !isExpanded ? 'max-h-36 sm:max-h-40 overflow-hidden' : ''}"
                style={isLong && !isExpanded ? '-webkit-mask-image: linear-gradient(to bottom, #000 60%, transparent 100%); mask-image: linear-gradient(to bottom, #000 60%, transparent 100%);' : ''}
              >
                {@html formatSteamReviewBBCode(rev.review)}
              </div>
            </div>

            {#if isLong}
              <button
                type="button"
                class="inline-flex items-center gap-1 text-xs text-accent hover:text-white font-medium transition-colors duration-150 cursor-pointer"
                onclick={() => onToggleExpand(rev.id)}
              >
                <span>{isExpanded ? 'Свернуть' : 'Читать'}</span>
                <ChevronDown class="w-3.5 h-3.5 transition-transform duration-200 {isExpanded ? 'rotate-180' : ''}" />
              </button>
            {/if}
          </div>
        </div>
      {/each}
    </div>

    {#if steamReviewsHasMore}
      <button
        data-nav-item
        type="button"
        disabled={isLoadingMoreReviews}
        class="w-full py-4 rounded-none bg-white/[0.025] hover:bg-white/[0.06] text-xs font-medium text-white/75 hover:text-white transition-colors duration-150 cursor-pointer flex items-center justify-center gap-2 disabled:opacity-50"
        onclick={onLoadMore}
      >
        {#if isLoadingMoreReviews}
          <RefreshCw class="w-3.5 h-3.5 animate-spin text-accent" />
          <span>Загрузка...</span>
        {:else}
          <ChevronDown class="w-3.5 h-3.5" />
          <span>Показать ещё</span>
        {/if}
      </button>
    {/if}
  {/if}
</div>
