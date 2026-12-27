<script lang="ts">
  import { Star } from 'phosphor-svelte';
  import { formatTraitLabel, isNegativeTrait } from '../../utils/qualityFormat';

  export type QualityFormKind = 'review' | 'reply' | 'report' | 'vote' | 'switch';

  let {
    mode,
    traits,
    mentionName = 'участника',
    text = $bindable(''),
    stars = $bindable(0),
    tags = $bindable<string[]>([]),
    pending = false,
    onSubmit,
    onCancel
  }: {
    mode: QualityFormKind;
    traits: string[];
    mentionName?: string;
    text: string;
    stars: number;
    tags: string[];
    pending: boolean;
    onSubmit: () => void;
    onCancel: () => void;
  } = $props();

  let submitDisabled = $derived(
    pending || (mode === 'vote' ? !stars : mode !== 'switch' && !text.trim())
  );

  let submitLabel = $derived(
    mode === 'switch' ? 'Продолжить' : mode === 'report' ? 'Отправить жалобу' : 'Сохранить'
  );

  let headingLabel = $derived(
    mode === 'reply'
      ? `Ответ для ${mentionName}`
      : mode === 'report'
        ? 'Закрытая жалоба'
        : 'Ваш отзыв'
  );

  function toggleTag(tag: string, index: number) {
    if (tags.includes(tag)) {
      tags = tags.filter((item) => item !== tag);
      return;
    }
    const opposite = index < 10 ? traits[index ^ 1] : '';
    tags = [...tags.filter((item) => !opposite || item !== opposite), tag];
  }
</script>

<div class="rounded-[8px] bg-white/[0.03] border border-white/[0.06] p-4 space-y-3">
  {#if mode === 'switch'}
    <p class="text-xs text-white/70 leading-relaxed">
      Проверенные части сохранятся. Голосовать можно только в комнате, подтвердившей хотя бы 80%
      объёма. При 60/40 останутся доступны только отзывы.
    </p>
  {:else if mode === 'vote'}
    <div class="flex items-center gap-0.5">
      {#each [1, 2, 3, 4, 5] as n}
        <button
          type="button"
          data-nav-item
          class="p-1.5 rounded-[6px] hover:bg-white/[0.06] transition-colors duration-150 cursor-pointer {stars >= n
            ? 'text-amber-400'
            : 'text-white/30 hover:text-amber-400/80'}"
          aria-label={`${n} из 5`}
          aria-pressed={stars === n}
          onclick={() => (stars = n)}
        >
          <Star size={20} weight={stars >= n ? 'fill' : 'regular'} />
        </button>
      {/each}
    </div>
    <div class="flex flex-wrap gap-1.5">
      {#each traits as tag, i}
        {@const neg = isNegativeTrait(tag, traits)}
        {@const active = tags.includes(tag)}
        <button
          type="button"
          data-nav-item
          aria-pressed={active}
          onclick={() => toggleTag(tag, i)}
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
          <span>{formatTraitLabel(tag)}</span>
        </button>
      {/each}
    </div>
  {:else}
    <div class="text-xs font-medium text-white/90">{headingLabel}</div>
    <textarea
      aria-label="Текст"
      bind:value={text}
      maxlength="2000"
      rows="3"
      placeholder={mode === 'report'
        ? 'Опишите нарушение и причину обращения'
        : 'Напишите о раздаче'}
      class="w-full px-3 py-2 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] border border-white/[0.06] focus:border-white/20 text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150 resize-y"
    ></textarea>
  {/if}
  <div class="flex items-center gap-2">
    <button
      type="button"
      data-nav-item
      disabled={submitDisabled}
      onclick={onSubmit}
      class="h-8 px-3.5 rounded-[6px] bg-white text-canvas text-xs font-medium hover:bg-white/90 disabled:opacity-45 disabled:cursor-default transition-colors duration-150 cursor-pointer"
    >
      {submitLabel}
    </button>
    <button
      type="button"
      data-nav-item
      onclick={onCancel}
      class="h-8 px-3 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-xs font-medium text-white/75 hover:text-white transition-colors duration-150 cursor-pointer"
    >
      Отмена
    </button>
  </div>
</div>
