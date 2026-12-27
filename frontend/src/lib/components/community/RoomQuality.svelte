<script lang="ts">
  import { CaretDown, CaretRight, Star } from 'phosphor-svelte';
  import { communityStore as store } from '../../stores/community.svelte';
  import {
    isVoteTarget,
    QUALITY_MEASURE_LABELS,
    QUALITY_NOTICE_LABELS,
    qualityAction,
    type Item,
    type Snapshot
  } from '../../utils/quality';

  let { data, room }: { data: Snapshot; room: string } = $props();

  let casesOpen = $state(true);
  let settingsOpen = $state(false);
  let selected = $state('');
  let reason = $state('');
  let status = $state('');
  let busy = $state(false);

  let cases = $derived(
    data.Items.filter((i) => i.Kind === 'report' || i.Kind === 'appeal' || i.Kind === 'audit')
  );

  const findRelated = (kind: string, target: string) =>
    data.Items.find((i) => i.Kind === kind && i.Target === target);

  function isIndependentModerator(id: string, item: Item, ownerPeerId?: string): boolean {
    return id !== ownerPeerId && id !== item.First && id !== item.Actor && id !== item.Subject;
  }

  function hasIndependentModerator(item: Item, ownerPeerId?: string): boolean {
    const candidates = [store.activeRoom?.ownerPeerId ?? '', ...(store.activeRoom?.moderators ?? [])];
    return candidates.some((id) => Boolean(id) && isIndependentModerator(id, item, ownerPeerId));
  }

  function caseTitle(item: Item, shareTitle: string): string {
    const prefix =
      item.Kind === 'audit'
        ? QUALITY_MEASURE_LABELS[item.Action]
        : item.Kind === 'appeal'
          ? 'Апелляция'
          : 'Жалоба';
    return `${prefix} · ${shareTitle} · ${item.Hash.slice(0, 8)}`;
  }

  function caseStatusLabel(item: Item, available: boolean): string {
    if (findRelated('taking', item.Key)) return 'На рассмотрении';
    if (!available) return 'Ожидает независимого модератора';
    if (findRelated('ack', item.Key)) return 'Получена';
    return 'Ожидает получения';
  }

  function acceptActionLabel(item: Item): string {
    if (item.Kind === 'audit') return 'Отправить апелляцию';
    if (item.Kind === 'appeal') return 'Отменить меру';
    if (isVoteTarget(item.Target)) return 'Подтвердить накрутку и исключить голос';
    if (item.Target) return 'Скрыть текст';
    return 'Подтвердить жалобу';
  }

  async function send(kind: string, fields: Record<string, unknown>) {
    busy = true;
    try {
      await qualityAction(room, kind, fields);
      store.qualityRevision++;
      status = 'Сохранено';
      selected = '';
      reason = '';
    } catch (e) {
      status = String(e);
    } finally {
      busy = false;
    }
  }

  function decide(item: Item, kind: string, action = '') {
    return send(kind, {
      Share: item.Share,
      Hash: item.Hash,
      Target: kind === 'appeal' ? item.Target : item.Key,
      Text: kind === 'taking' ? '' : reason,
      Action: action
    });
  }

  function toggleNotificationKind(kind: string) {
    const current = data.Muted ?? [];
    const enabled = !current.includes(kind);
    const next = enabled ? [...current, kind] : current.filter((k) => k !== kind);
    void send('prefs', { Traits: next });
  }

  function handlePolicySubmit(event: SubmitEvent & { currentTarget: HTMLFormElement }) {
    event.preventDefault();
    const formData = new FormData(event.currentTarget);
    const extra = String(formData.get('extra') ?? '')
      .split('\n')
      .map((line) => line.trim())
      .filter(Boolean);
    void send('policy', {
      Policy: {
        Formed: Number(formData.get('formed')),
        Trusted: Number(formData.get('trusted')),
        Minimum: Number(formData.get('minimum')),
        Extra: extra
      }
    });
  }
</script>

<div class="space-y-2.5 text-xs text-white/70">
  <!-- Moderation Cases & Audit Log -->
  <div class="rounded-[8px] bg-white/[0.03] border border-white/[0.06] overflow-hidden">
    <button
      type="button"
      data-nav-item
      aria-expanded={casesOpen}
      onclick={() => (casesOpen = !casesOpen)}
      class="w-full px-3.5 py-2.5 flex items-center justify-between gap-2 hover:bg-white/[0.03] transition-colors duration-150 cursor-pointer text-left"
    >
      <span class="inline-flex items-center gap-2 font-medium text-white/85">
        {#if casesOpen}
          <CaretDown size={12} class="text-white/50 shrink-0" />
        {:else}
          <CaretRight size={12} class="text-white/45 shrink-0" />
        {/if}
        <span>Обращения и журнал</span>
        <span class="font-mono tabular-nums text-[11px] text-white/45">{cases.length}</span>
      </span>
      {#if store.activeRoom?.title}
        <span class="text-[11px] text-white/40 truncate">{store.activeRoom.title}</span>
      {/if}
    </button>

    {#if casesOpen}
      <div class="px-3.5 pb-3.5 pt-1 space-y-2.5 border-t border-white/[0.06]">
        {#each cases as c (c.Key)}
          {@const s = store.roomShares.find((item) => item.shareId === c.Share)}
          {@const result = findRelated('result', c.Key)}
          {@const isAudit = c.Kind === 'audit'}
          {@const available = hasIndependentModerator(c, s?.ownerPeerId)}
          <article class="rounded-[8px] bg-white/[0.025] border border-white/[0.06] p-3.5 space-y-2">
            <div class="flex flex-wrap items-baseline justify-between gap-2">
              <strong class="font-medium text-white/90">{caseTitle(c, s?.title ?? c.Share)}</strong>
              <span class="text-[11px] text-white/45 tabular-nums">
                {new Date(c.Time * 1000).toLocaleString('ru')} · {c.Name}
              </span>
            </div>
            <p class="text-white/75 whitespace-pre-wrap leading-relaxed">{c.Text}</p>
            {#if c.Evidence}
              <p class="text-[11.5px] text-white/50 whitespace-pre-wrap">
                Предмет обращения · {c.Evidence}
              </p>
            {/if}
            {#if !isAudit}
              {#if result}
                <p class="text-[11.5px] text-white/60 whitespace-pre-wrap">
                  {result.Action === 'accept' ? 'Удовлетворена' : 'Отклонена'} · {result.Text}
                </p>
              {:else}
                <div class="flex flex-wrap items-center justify-between gap-2 pt-0.5">
                  <span class="text-[11px] text-white/45">{caseStatusLabel(c, available)}</span>
                  {#if data.Moderator && isIndependentModerator(data.Me, c, s?.ownerPeerId)}
                    <div class="flex items-center gap-1.5">
                      {#if !findRelated('taking', c.Key)}
                        <button
                          type="button"
                          data-nav-item
                          disabled={busy}
                          onclick={() => decide(c, 'taking')}
                          class="h-7 px-2.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-[11.5px] text-white/80 hover:text-white disabled:opacity-45 transition-colors duration-150 cursor-pointer"
                        >
                          Взять в работу
                        </button>
                      {/if}
                      <button
                        type="button"
                        data-nav-item
                        onclick={() => {
                          selected = c.Key;
                          reason = '';
                        }}
                        class="h-7 px-2.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-[11.5px] text-white/80 hover:text-white transition-colors duration-150 cursor-pointer"
                      >
                        Рассмотреть
                      </button>
                    </div>
                  {/if}
                </div>
              {/if}
            {:else if c.Subject === data.Me && c.Action !== 'restore' && !findRelated('appeal', c.Target)}
              <button
                type="button"
                data-nav-item
                onclick={() => {
                  selected = c.Key;
                  reason = '';
                }}
                class="h-7 px-2.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-[11.5px] text-white/80 hover:text-white transition-colors duration-150 cursor-pointer"
              >
                Обжаловать один раз
              </button>
            {/if}

            {#if selected === c.Key && !result}
              <div class="pt-2 space-y-2 border-t border-white/[0.06]">
                <textarea
                  bind:value={reason}
                  aria-label="Обоснование"
                  placeholder="Укажите обоснование"
                  maxlength="2000"
                  rows="2"
                  class="w-full px-3 py-2 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] border border-white/[0.06] focus:border-white/20 text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150 resize-y"
                ></textarea>
                <div class="flex flex-wrap items-center gap-1.5">
                  <button
                    type="button"
                    data-nav-item
                    disabled={busy || !reason.trim()}
                    onclick={() => decide(c, isAudit ? 'appeal' : 'result', isAudit ? '' : 'accept')}
                    class="h-8 px-3 rounded-[6px] bg-white text-canvas text-xs font-medium hover:bg-white/90 disabled:opacity-45 disabled:cursor-default transition-colors duration-150 cursor-pointer"
                  >
                    {acceptActionLabel(c)}
                  </button>
                  {#if !isAudit}
                    <button
                      type="button"
                      data-nav-item
                      disabled={busy || !reason.trim()}
                      onclick={() => decide(c, 'result', 'reject')}
                      class="h-8 px-3 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-xs text-white/80 hover:text-white disabled:opacity-45 disabled:cursor-default transition-colors duration-150 cursor-pointer"
                    >
                      Отклонить
                    </button>
                  {/if}
                  <button
                    type="button"
                    data-nav-item
                    onclick={() => (selected = '')}
                    class="h-8 px-3 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.09] text-xs text-white/60 hover:text-white transition-colors duration-150 cursor-pointer"
                  >
                    Отмена
                  </button>
                </div>
              </div>
            {/if}
          </article>
        {:else}
          <div class="py-2 text-[11.5px] text-white/40">Обращений пока нет</div>
        {/each}
      </div>
    {/if}
  </div>

  <!-- Author Reputation & Room Settings -->
  <div class="rounded-[8px] bg-white/[0.03] border border-white/[0.06] overflow-hidden">
    <button
      type="button"
      data-nav-item
      aria-expanded={settingsOpen}
      onclick={() => (settingsOpen = !settingsOpen)}
      class="w-full px-3.5 py-2.5 flex items-center gap-2 hover:bg-white/[0.03] transition-colors duration-150 cursor-pointer text-left font-medium text-white/85"
    >
      {#if settingsOpen}
        <CaretDown size={12} class="text-white/50 shrink-0" />
      {:else}
        <CaretRight size={12} class="text-white/45 shrink-0" />
      {/if}
      <span>Репутация авторов и настройки комнаты</span>
    </button>

    {#if settingsOpen}
      <div class="px-3.5 pb-3.5 pt-2.5 space-y-4 border-t border-white/[0.06]">
        {#if Object.keys(data.Authors).length > 0}
          <div class="space-y-1.5">
            <div class="text-[11px] font-medium uppercase tracking-wider text-white/45">
              Авторы комнаты
            </div>
            <div class="space-y-1">
              {#each Object.entries(data.Authors) as [id, a]}
                <div class="flex flex-wrap items-center gap-2 text-[11.5px] text-white/65 tabular-nums">
                  <span class="text-white/85 font-medium">
                    {store.roomShares.find((s) => s.ownerPeerId === id)?.ownerNickname || id.slice(0, 10)}
                  </span>
                  {#if a.Count}
                    <span class="inline-flex items-center gap-1 text-white/80">
                      <Star size={11} weight="fill" class="text-amber-400" />
                      <span>{a.Stars.toFixed(2)}</span>
                    </span>
                    <span class="text-white/45">· {a.Count} оценок · {a.People} участников</span>
                  {/if}
                  <span class="text-white/45">· {a.Status}</span>
                </div>
              {/each}
            </div>
          </div>
        {/if}

        <div class="space-y-2 pt-3 border-t border-white/[0.06]">
          <div class="text-[11px] font-medium uppercase tracking-wider text-white/45">
            Уведомления
          </div>
          <div class="flex flex-wrap gap-1.5">
            {#each Object.entries(QUALITY_NOTICE_LABELS) as [kind, label]}
              {@const enabled = !data.Muted?.includes(kind)}
              <button
                type="button"
                data-nav-item
                disabled={busy}
                aria-pressed={enabled}
                onclick={() => toggleNotificationKind(kind)}
                class="h-7 px-2.5 rounded-[6px] text-[11.5px] border transition-colors duration-150 cursor-pointer disabled:opacity-45 {enabled
                  ? 'bg-white/[0.09] border-white/15 text-white font-medium'
                  : 'bg-white/[0.03] border-white/[0.06] text-white/40 hover:text-white/70 hover:bg-white/[0.06]'}"
              >
                {label}
              </button>
            {/each}
          </div>
        </div>

        {#if data.Owner}
          <form class="space-y-3 pt-3 border-t border-white/[0.06]" onsubmit={handlePolicySubmit}>
            <div class="text-[11px] font-medium uppercase tracking-wider text-white/45">
              Пороги репутации
            </div>
            <div class="flex flex-wrap items-center gap-3 text-[11.5px] text-white/65">
              <label class="inline-flex items-center gap-1.5">
                <span>Сформирована от</span>
                <input
                  type="number"
                  name="formed"
                  value={data.Policy.Formed}
                  min="1"
                  required
                  class="w-16 h-8 px-2 rounded-[6px] bg-white/[0.04] border border-white/[0.06] focus:border-white/20 text-xs font-mono tabular-nums text-white focus:outline-none"
                />
                <span>участников</span>
              </label>
              <label class="inline-flex items-center gap-1.5">
                <span>Проверенный от</span>
                <input
                  type="number"
                  name="trusted"
                  value={data.Policy.Trusted}
                  min="1"
                  required
                  class="w-16 h-8 px-2 rounded-[6px] bg-white/[0.04] border border-white/[0.06] focus:border-white/20 text-xs font-mono tabular-nums text-white focus:outline-none"
                />
                <span>участников</span>
              </label>
              <label class="inline-flex items-center gap-1.5">
                <span>и</span>
                <input
                  type="number"
                  name="minimum"
                  value={data.Policy.Minimum}
                  min="1"
                  max="5"
                  step="0.1"
                  required
                  class="w-16 h-8 px-2 rounded-[6px] bg-white/[0.04] border border-white/[0.06] focus:border-white/20 text-xs font-mono tabular-nums text-white focus:outline-none"
                />
                <Star size={12} weight="fill" class="text-amber-400" />
              </label>
            </div>
            <textarea
              name="extra"
              aria-label="Дополнительные характеристики"
              value={data.Policy.Extra?.join('\n') ?? ''}
              rows="3"
              placeholder="Дополнительные характеристики, по одной в строке"
              class="w-full px-3 py-2 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] border border-white/[0.06] focus:border-white/20 text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150 resize-y"
            ></textarea>
            <button
              type="submit"
              data-nav-item
              disabled={busy}
              class="h-8 px-3.5 rounded-[6px] bg-white text-canvas text-xs font-medium hover:bg-white/90 disabled:opacity-45 disabled:cursor-default transition-colors duration-150 cursor-pointer"
            >
              Сохранить настройки комнаты
            </button>
          </form>
        {/if}
      </div>
    {/if}
  </div>

  {#if status}
    <div role="status" class="text-[11.5px] text-white/55 px-1">{status}</div>
  {/if}
</div>
