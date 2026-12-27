<script lang="ts">
  import { untrack } from 'svelte';
  import {
    ArrowBendDownRight,
    CaretDown,
    CaretRight,
    Flag,
    Hash,
    PencilSimple,
    Star,
    UserCircle
  } from 'phosphor-svelte';
  import { communityStore as store } from '../../stores/community.svelte';
  import {
    formatRating,
    formatTraitLabel,
    isNegativeTrait,
    quality,
    qualityAction,
    type Item,
    type Snapshot
  } from '../../utils/quality';
  import type { ShareDTO } from '../../types/community';
  import ShareQualityEditor, { type QualityFormKind } from './ShareQualityEditor.svelte';

  let { share, onSource }: { share: ShareDTO; onSource?: (s: ShareDTO) => void } = $props();

  let view = $state<Snapshot>();
  let version = $state('');
  let chosen = $derived(version || share.manifestHash);
  let score = $derived(view?.Versions.find((v) => v.Hash === chosen));
  let author = $derived(view?.Authors[share.ownerPeerId]);
  let items = $derived(view?.Items.filter((v) => v.Hash === chosen) ?? []);
  let reviews = $derived(items.filter((i) => i.Kind === 'review'));

  let showAlternatives = $state(false);
  let showVoters = $state(false);
  let openReplies = $state<Record<string, boolean>>({});

  let votesByActor = $derived.by(() => {
    const map = new Map<string, Item>();
    for (const item of items) {
      if (item.Kind === 'vote' && !item.Hidden && !map.has(item.Actor)) {
        map.set(item.Actor, item);
      }
    }
    return map;
  });

  let visibleVoters = $derived(items.filter((i) => i.Kind === 'vote' && !i.Hidden));

  let repliesByReview = $derived.by(() => {
    const map = new Map<string, Item[]>();
    for (const item of items) {
      if (item.Kind !== 'reply') continue;
      let list = map.get(item.Target);
      if (!list) {
        list = [];
        map.set(item.Target, list);
      }
      list.push(item);
    }
    for (const list of map.values()) {
      list.reverse();
    }
    return map;
  });

  let actorNames = $derived.by(() => {
    const map = new Map<string, string>();
    for (const item of items) {
      if (item.Name && !map.has(item.Actor)) {
        map.set(item.Actor, item.Name);
      }
    }
    return map;
  });

  let trait = $state('');
  let rowLimit = $state(10);
  let filteredReviews = $derived(
    trait
      ? reviews.filter((r) => votesByActor.get(r.Actor)?.Traits?.includes(trait))
      : reviews
  );

  let text = $state('');
  let reply = $state('');
  let mention = $state('');
  let notice = $state('');
  let form = $state<QualityFormKind | ''>('');
  let stars = $state(0);
  let tags = $state<string[]>([]);
  let pending = $state(false);

  let alternatives = $derived(
    store.publications.filter(
      (s) => s.manifestHash === share.manifestHash && s.shareId !== share.shareId
    )
  );
  let sources = $state<Record<string, string>>({});
  let request = 0;

  const roomTitle = (id: string) => store.rooms.find((r) => r.roomId === id)?.title || id.slice(0, 8);

  function versionLabel(v: { Hash: string; Version: string; Count: number; Stars: number }): string {
    const prefix = v.Hash === share.manifestHash ? 'Текущая версия' : 'История';
    const ver = v.Version || v.Hash.slice(0, 8);
    const rating = v.Count ? `${v.Stars.toFixed(1)} ★` : 'Нет оценок';
    return `${prefix} · ${ver} · ${rating}`;
  }

  async function load() {
    const id = ++request;
    try {
      const result = await quality(share.roomId, share.shareId, chosen);
      if (id === request) view = result;
    } catch (e) {
      if (id === request) notice = String(e);
    }
  }

  $effect(() => {
    store.qualityRevision;
    chosen;
    untrack(() => void load());
  });

  $effect(() => {
    store.qualityRevision;
    const list = alternatives;
    let live = true;
    const nextSources: Record<string, string> = {};
    if (list.length === 0) {
      sources = {};
      return () => {
        live = false;
      };
    }
    const uniqueRoomIds = [...new Set(list.map((s) => s.roomId))];
    Promise.all(
      uniqueRoomIds.map((roomId) =>
        quality(roomId)
          .then((snapshot) => [roomId, snapshot] as const)
          .catch(() => null)
      )
    ).then((entries) => {
      if (!live) return;
      const byRoom = new Map<string, Snapshot>();
      for (const entry of entries) {
        if (entry) byRoom.set(entry[0], entry[1]);
      }
      for (const s of list) {
        const q = byRoom.get(s.roomId)?.Scores[s.shareId];
        if (!q) continue;
        const ratingText = q.Count ? `★ ${q.Stars.toFixed(1)} (${q.Count})` : 'Нет оценок';
        nextSources[s.shareId] = `${ratingText} · в сети ${q.Online}`;
      }
      sources = nextSources;
    });
    return () => {
      live = false;
    };
  });

  function begin(next: QualityFormKind, target = '', name = '') {
    form = next;
    reply = target;
    mention = name;
    notice = '';
    text = next === 'review' ? (reviews.find((i) => i.Actor === view?.Me)?.Text ?? '') : '';
    if (next === 'vote') {
      const old = view ? votesByActor.get(view.Me) : undefined;
      stars = old?.Stars ?? 0;
      tags = old?.Traits?.slice() ?? [];
    }
  }

  async function submit() {
    if (pending || !form) return;
    pending = true;
    try {
      await qualityAction(share.roomId, form, {
        Share: share.shareId,
        Hash: chosen,
        Target: reply,
        Text: text,
        Mention: mention,
        Stars: stars,
        Traits: tags
      });
      notice =
        form === 'report'
          ? 'Жалоба сохранена. Статус доступен в разделе «Обращения».'
          : form === 'switch'
            ? 'Смена источника запрошена'
            : 'Сохранено';
      form = '';
      await load();
    } catch (e) {
      notice = String(e);
    } finally {
      pending = false;
    }
  }
</script>

<section class="share-quality space-y-3.5 text-xs text-white/70 tabular-nums" aria-label="Оценки сообщества">
  <header class="flex flex-wrap items-center justify-between gap-3">
    <h4 class="text-[11px] font-medium uppercase tracking-wider text-white/45">
      Оценки сообщества
    </h4>
    <span class="inline-flex items-center gap-1 min-w-0 max-w-full text-[11.5px] text-white/45" title={roomTitle(share.roomId)}>
      <Hash size={12} class="shrink-0" />
      <span class="truncate">{roomTitle(share.roomId)}</span>
    </span>
  </header>

  {#if alternatives.length}
    {#if view?.ActiveRoom === share.roomId && !view?.Scores[share.shareId]?.Online}
      <p class="px-3 py-2 rounded-[6px] bg-white/[0.03] border border-white/[0.06] text-xs text-white/70">
        Нет доступных источников. Выберите другую комнату, чтобы продолжить загрузку.
      </p>
    {/if}
    <div class="rounded-[8px] bg-white/[0.025] border border-white/[0.06] overflow-hidden">
      <button
        type="button"
        data-nav-item
        aria-expanded={showAlternatives}
        onclick={() => (showAlternatives = !showAlternatives)}
        class="w-full px-3 py-2 flex items-center gap-1.5 text-[11.5px] text-white/65 hover:text-white hover:bg-white/[0.03] transition-colors duration-150 cursor-pointer text-left"
      >
        {#if showAlternatives}
          <CaretDown size={11} class="shrink-0" />
        {:else}
          <CaretRight size={11} class="shrink-0" />
        {/if}
        <span>Выбрать другую публикацию · {alternatives.length}</span>
      </button>
      {#if showAlternatives}
        <div class="px-2 pb-2 pt-1 space-y-1 border-t border-white/[0.06]">
          {#each alternatives as s}
            <button
              type="button"
              data-nav-item
              onclick={() => onSource?.(s)}
              class="w-full px-2.5 py-2 rounded-[6px] bg-white/[0.03] hover:bg-white/[0.07] text-left text-[11.5px] text-white/80 hover:text-white transition-colors duration-150 cursor-pointer"
            >
              {roomTitle(s.roomId)} · {s.ownerNickname} · {sources[s.shareId] ?? '…'}
            </button>
          {/each}
        </div>
      {/if}
    </div>
  {/if}

  {#if view && score}
    {#if view.ActiveRoom && view.ActiveRoom !== share.roomId && chosen === share.manifestHash}
      <button
        type="button"
        data-nav-item
        onclick={() => begin('switch')}
        class="h-8 px-3 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] border border-white/[0.06] text-xs font-medium text-white/85 hover:text-white transition-colors duration-150 cursor-pointer"
      >
        Продолжить загрузку из этой комнаты
      </button>
    {/if}

    {#if view.Versions.length > 1}
      <div class="relative inline-flex items-center h-8 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] border border-white/[0.06] text-[11.5px] text-white/80 transition-colors duration-150 cursor-pointer max-w-full">
        <span class="truncate pr-1.5">{versionLabel(score)}</span>
        <CaretDown size={11} class="text-white/45 shrink-0 pointer-events-none" />
        <select
          data-nav-item
          aria-label="История версий"
          value={chosen}
          onchange={(e) => {
            version = e.currentTarget.value;
            form = '';
            trait = '';
            rowLimit = 10;
          }}
          class="absolute inset-0 opacity-0 w-full h-full cursor-pointer"
        >
          {#each view.Versions as v}
            <option value={v.Hash} class="bg-panel text-white">{versionLabel(v)}</option>
          {/each}
        </select>
      </div>
    {/if}

    <!-- Overview card -->
    <div class="rounded-[8px] bg-white/[0.03] border border-white/[0.06] p-4 space-y-3">
      {#if score.Count}
        <div class="stats-grid">
          <div class="flex flex-col items-start gap-1">
            <div class="flex items-center gap-1.5 text-[26px] font-semibold text-white leading-none">
              <Star size={20} weight="fill" class="text-amber-400 shrink-0" />
              <span>{formatRating(score.Stars, 1)}</span>
              <span class="text-xs font-normal text-white/45 self-end pb-0.5">из 5</span>
            </div>
            <span class="text-[11.5px] text-white/50">
              Голосов {score.Count} · Отзывов {score.Reviews}
            </span>
          </div>
          <div class="grid gap-1">
            {#each [5, 4, 3, 2, 1] as n}
              {@const count = score.Distribution[n - 1]}
              <div class="grid grid-cols-[1ch_1fr_minmax(2ch,auto)] items-center gap-2 text-[11px] text-white/55 text-right">
                <span>{n}</span>
                <div
                  class="h-1.5 bg-white/[0.08] rounded-full overflow-hidden"
                  role="meter"
                  aria-label={`Оценка ${n} из 5`}
                  aria-valuemin={0}
                  aria-valuemax={score.Count}
                  aria-valuenow={count}
                >
                  <div class="h-full bg-amber-400 rounded-full" style:width={`${(100 * count) / score.Count}%`}></div>
                </div>
                <span>{count}</span>
              </div>
            {/each}
          </div>
        </div>
      {:else}
        <div class="flex flex-wrap items-center gap-2.5">
          <span class="inline-flex items-center gap-0.5 text-white/25" aria-hidden="true">
            {#each [1, 2, 3, 4, 5] as _}
              <Star size={15} />
            {/each}
          </span>
          <span class="text-xs font-medium text-white/80">Пока нет оценок</span>
          {#if score.Reviews}
            <span class="text-[11.5px] text-white/50 ml-auto">Отзывов {score.Reviews}</span>
          {/if}
        </div>
      {/if}

      <div class="pt-3 border-t border-white/[0.06] flex flex-wrap items-center gap-x-3 gap-y-1 text-[11.5px]">
        <span class="inline-flex items-center gap-1.5 min-w-0 text-white/60">
          <UserCircle size={15} class="text-white/45 shrink-0" />
          <span>Автор</span>
          <strong class="font-medium text-white/90 truncate">{share.ownerNickname || share.ownerPeerId.slice(0, 8)}</strong>
        </span>
        {#if author?.Count}
          <span class="inline-flex items-center gap-1 text-white/85">
            <Star size={12} weight="fill" class="text-amber-400 shrink-0" />
            <span>{formatRating(author.Stars, 2)}</span>
          </span>
          <span class="text-white/45 ml-auto">{author.Status} · Оценок {author.Count} · Участников {author.People}</span>
        {:else}
          <span class="text-white/45 ml-auto">Репутация пока не сформирована</span>
        {/if}
      </div>
    </div>

    {#if score.Traits && Object.keys(score.Traits).length}
      <div class="flex flex-wrap gap-1.5">
        {#each Object.entries(score.Traits).sort((a, b) => b[1] - a[1]) as [tag, count]}
          {@const neg = isNegativeTrait(tag, view.Traits)}
          {@const active = trait === tag}
          <button
            type="button"
            data-nav-item
            aria-pressed={active}
            onclick={() => (trait = active ? '' : tag)}
            class="h-7 px-2.5 rounded-[6px] text-[11.5px] inline-flex items-center gap-1.5 border transition-colors duration-150 cursor-pointer {active
              ? neg
                ? 'bg-white/[0.09] border-rose-400/70 text-white font-medium'
                : 'bg-white/[0.09] border-emerald-400/70 text-white font-medium'
              : 'bg-white/[0.04] hover:bg-white/[0.08] border-white/[0.06] text-white/70 hover:text-white'}"
          >
            <span
              class="w-1.5 h-1.5 rounded-full shrink-0 {neg ? 'bg-rose-400' : 'bg-emerald-400'}"
              aria-hidden="true"
            ></span>
            <span>{formatTraitLabel(tag)} · {count}</span>
          </button>
        {/each}
      </div>
    {/if}

    <div class="flex flex-wrap items-center gap-2">
      {#if !share.isOwner && view.Rights.OK}
        <button
          type="button"
          data-nav-item
          onclick={() => begin('vote')}
          class="h-8 px-3 rounded-[6px] bg-white text-canvas text-xs font-medium hover:bg-white/90 inline-flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
        >
          <Star size={14} weight="bold" />
          <span>{votesByActor.has(view.Me) ? 'Изменить оценку' : 'Оценить'}</span>
        </button>
      {/if}
      <button
        type="button"
        data-nav-item
        onclick={() => begin('review')}
        class="h-8 px-3 rounded-[6px] inline-flex items-center gap-1.5 text-xs font-medium transition-colors duration-150 cursor-pointer {share.isOwner || !view.Rights.OK
          ? 'bg-white text-canvas hover:bg-white/90'
          : 'bg-white/[0.05] hover:bg-white/[0.10] border border-white/[0.06] text-white/80 hover:text-white'}"
      >
        <PencilSimple size={14} />
        <span>{reviews.some((r) => r.Actor === view?.Me) ? 'Изменить отзыв' : 'Написать отзыв'}</span>
      </button>
      <button
        type="button"
        data-nav-item
        onclick={() => begin('report')}
        class="h-8 px-2.5 rounded-[6px] text-xs text-white/45 hover:text-rose-300 hover:bg-rose-500/10 inline-flex items-center gap-1.5 ml-auto transition-colors duration-150 cursor-pointer"
      >
        <Flag size={13} />
        <span>Пожаловаться</span>
      </button>
    </div>

    {#if !share.isOwner && !view.Rights.OK}
      <p class="text-[11.5px] text-white/45">
        {view.Rights.Complete
          ? `Подтверждено ${view.Rights.Percent.toFixed(1)}% передачи. Для оценки нужно 80%.`
          : 'Для оценки скачайте эту версию полностью. Оставить отзыв можно уже сейчас.'}
      </p>
    {/if}

    {#if form}
      <ShareQualityEditor
        mode={form}
        traits={view.Traits}
        mentionName={actorNames.get(mention) ?? 'участника'}
        bind:text
        bind:stars
        bind:tags
        {pending}
        onSubmit={submit}
        onCancel={() => (form = '')}
      />
    {/if}

    {#if score.Count}
      <div class="rounded-[8px] bg-white/[0.025] border border-white/[0.06] overflow-hidden">
        <button
          type="button"
          data-nav-item
          aria-expanded={showVoters}
          onclick={() => (showVoters = !showVoters)}
          class="w-full px-3 py-2 flex items-center gap-1.5 text-[11.5px] text-white/60 hover:text-white hover:bg-white/[0.03] transition-colors duration-150 cursor-pointer text-left"
        >
          {#if showVoters}
            <CaretDown size={11} class="shrink-0" />
          {:else}
            <CaretRight size={11} class="shrink-0" />
          {/if}
          <span>Голоса участников · {visibleVoters.length}</span>
        </button>
        {#if showVoters}
          <div class="px-3 pb-2.5 pt-1.5 space-y-1.5 border-t border-white/[0.06]">
            {#each visibleVoters as v (v.Key)}
              <div class="flex flex-wrap items-center justify-between gap-2 text-[11.5px]">
                <span class="inline-flex items-center gap-1.5 text-white/80">
                  <span>{v.Name}</span>
                  <span class="inline-flex items-center gap-0.5 text-white/90 font-medium">
                    <Star size={11} weight="fill" class="text-amber-400" />
                    <span>{v.Stars}</span>
                  </span>
                </span>
                {#if v.Actor !== view.Me}
                  <button
                    type="button"
                    data-nav-item
                    onclick={() => begin('report', v.Key)}
                    class="text-[11px] text-white/45 hover:text-rose-300 transition-colors duration-150 cursor-pointer"
                  >
                    Сообщить о накрутке
                  </button>
                {/if}
              </div>
            {/each}
          </div>
        {/if}
      </div>
    {/if}

    {#if trait}
      <button
        type="button"
        data-nav-item
        onclick={() => (trait = '')}
        class="h-7 px-2.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-[11.5px] text-white/80 hover:text-white transition-colors duration-150 cursor-pointer"
      >
        Сбросить фильтр · {formatTraitLabel(trait)} ×
      </button>
    {/if}

    <div class="space-y-2.5">
      {#each filteredReviews.slice(0, rowLimit) as r (r.Key)}
        {@const rating = votesByActor.get(r.Actor)}
        {@const replies = repliesByReview.get(r.Key) ?? []}
        {@const repliesExpanded = !!openReplies[r.Key]}
        <article class="rounded-[8px] bg-white/[0.025] border border-white/[0.06] p-3.5 space-y-2">
          <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
            <strong class="font-medium text-white/90">{r.Name}</strong>
            {#if r.Actor === share.ownerPeerId}
              <span class="px-1.5 py-0.5 rounded-[4px] bg-white/[0.06] text-[10.5px] text-white/60">
                Автор раздачи
              </span>
            {/if}
            {#if rating}
              <span class="inline-flex items-center gap-1 text-[11.5px]">
                <Star size={11} weight="fill" class="text-amber-400 shrink-0" />
                <span class="text-white/85 font-medium">{rating.Stars}</span>
                <span class="text-white/45">· Скачивание подтверждено</span>
              </span>
            {/if}
            <span class="text-[11px] text-white/40 ml-auto">
              {new Date(r.Time * 1000).toLocaleDateString('ru')}{r.Rev > 1 ? ' · изменено' : ''}
            </span>
          </div>

          <p class="text-white/75 leading-relaxed whitespace-pre-wrap break-words">
            {r.Hidden ? 'Текст скрыт модератором' : r.Text}
          </p>

          {#if rating?.Traits?.length}
            <div class="text-[11px] text-white/45">
              {rating.Traits.map(formatTraitLabel).join(' · ')}
            </div>
          {/if}

          <div class="flex flex-wrap items-center gap-3 pt-0.5">
            <button
              type="button"
              data-nav-item
              onclick={() => begin('reply', r.Key, r.Actor)}
              class="text-[11.5px] text-white/50 hover:text-white transition-colors duration-150 cursor-pointer"
            >
              Ответить
            </button>
            {#if r.Actor !== view.Me}
              <button
                type="button"
                data-nav-item
                onclick={() => begin('report', r.Key)}
                class="text-[11.5px] text-white/45 hover:text-rose-300 transition-colors duration-150 cursor-pointer"
              >
                Жалоба на отзыв
              </button>
              {#if rating}
                <button
                  type="button"
                  data-nav-item
                  onclick={() => begin('report', rating.Key)}
                  class="text-[11.5px] text-white/45 hover:text-rose-300 transition-colors duration-150 cursor-pointer"
                >
                  Сообщить о накрутке
                </button>
              {/if}
            {/if}
          </div>

          {#if replies.length}
            <div class="pt-1.5 border-t border-white/[0.06]">
              <button
                type="button"
                data-nav-item
                aria-expanded={repliesExpanded}
                onclick={() => (openReplies[r.Key] = !repliesExpanded)}
                class="inline-flex items-center gap-1 text-[11.5px] text-white/50 hover:text-white transition-colors duration-150 cursor-pointer"
              >
                {#if repliesExpanded}
                  <CaretDown size={11} class="shrink-0" />
                {:else}
                  <CaretRight size={11} class="shrink-0" />
                {/if}
                <span>Ответы · {replies.length}</span>
              </button>

              {#if repliesExpanded}
                <div class="mt-2.5 pl-3 border-l-2 border-white/[0.08] space-y-2.5">
                  {#each replies as a (a.Key)}
                    <div class="space-y-1">
                      <div class="flex flex-wrap items-center gap-1.5 text-[11.5px]">
                        <strong class="font-medium text-white/85">{a.Name}</strong>
                        {#if a.Actor === share.ownerPeerId}
                          <span class="text-white/45">· Автор раздачи</span>
                        {/if}
                        <span class="inline-flex items-center gap-1 text-white/40">
                          <ArrowBendDownRight size={11} class="shrink-0" />
                          <span>@{actorNames.get(a.Mention) ?? 'участник'}</span>
                        </span>
                      </div>
                      <p class="text-white/75 leading-relaxed whitespace-pre-wrap break-words">
                        {a.Hidden ? 'Ответ скрыт' : a.Text}
                      </p>
                      <div class="flex items-center gap-3">
                        <button
                          type="button"
                          data-nav-item
                          onclick={() => begin('reply', r.Key, a.Actor)}
                          class="text-[11px] text-white/45 hover:text-white transition-colors duration-150 cursor-pointer"
                        >
                          Ответить
                        </button>
                        {#if a.Actor !== view.Me}
                          <button
                            type="button"
                            data-nav-item
                            onclick={() => begin('report', a.Key)}
                            class="text-[11px] text-white/45 hover:text-rose-300 transition-colors duration-150 cursor-pointer"
                          >
                            Пожаловаться
                          </button>
                        {/if}
                      </div>
                    </div>
                  {/each}
                </div>
              {/if}
            </div>
          {/if}
        </article>
      {/each}
    </div>

    {#if filteredReviews.length > rowLimit}
      <button
        type="button"
        data-nav-item
        onclick={() => (rowLimit += 10)}
        class="h-8 px-3.5 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.08] border border-white/[0.06] text-xs text-white/75 hover:text-white transition-colors duration-150 cursor-pointer"
      >
        Ещё отзывы
      </button>
    {/if}
  {/if}

  {#if notice}
    <p role="status" class="text-[11.5px] text-white/55">{notice}</p>
  {/if}
</section>

<style>
  .share-quality {
    container-type: inline-size;
  }
  .stats-grid {
    display: grid;
    grid-template-columns: minmax(126px, 2fr) 3fr;
    align-items: center;
    gap: 20px;
  }
  @container (max-width: 340px) {
    .stats-grid {
      grid-template-columns: 1fr;
      gap: 12px;
    }
  }
</style>
