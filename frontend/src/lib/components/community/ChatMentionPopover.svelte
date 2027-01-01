<script lang="ts">
  import { peerColorForTheme, peerInitials } from '../../utils/communityFormat';

  export interface MentionCandidate {
    peerId: string;
    nickname: string;
    avatarHash?: string;
    subtitle?: string;
  }

  let {
    candidates,
    activeIndex,
    isLightTheme,
    mediaCache,
    onSelect
  }: {
    candidates: MentionCandidate[];
    activeIndex: number;
    isLightTheme: boolean;
    mediaCache: Record<string, string>;
    onSelect: (cand: MentionCandidate) => void;
  } = $props();
</script>

<div class="absolute left-0 bottom-full mb-2 w-64 rounded-none bg-elevated border border-white/[0.08] p-1 z-30">
  {#each candidates as cand, idx (cand.peerId)}
    {@const activeCand = idx === activeIndex}
    <button
      type="button"
      onclick={() => onSelect(cand)}
      class="w-full px-2 py-1.5 rounded-none flex items-center gap-2 text-left text-xs transition-colors cursor-pointer {activeCand
        ? 'bg-white/[0.10] text-white'
        : 'text-white/75 hover:bg-white/[0.06] hover:text-white'}"
    >
      {#if cand.peerId === '__all__'}
        <span class="w-5 h-5 squircle bg-accent/20 text-accent flex items-center justify-center text-[10px] font-semibold flex-shrink-0">@</span>
      {:else}
        {@const mColor = peerColorForTheme(cand.peerId, isLightTheme)}
        {@const mAvatar = cand.avatarHash ? mediaCache[cand.avatarHash] : ''}
        <span
          class="w-5 h-5 squircle flex items-center justify-center text-[9px] font-semibold flex-shrink-0 overflow-hidden"
          style={mAvatar ? '' : `background-color: ${mColor}20; color: ${mColor}`}
        >
          {#if mAvatar}
            <img src={mAvatar} alt={cand.nickname} class="w-full h-full object-cover" />
          {:else}
            {peerInitials(cand.nickname)}
          {/if}
        </span>
      {/if}
      <span class="min-w-0 flex-1 truncate">
        <span class="font-medium">@{cand.nickname}</span>
        {#if cand.subtitle}
          <span class="block text-[10px] text-white/40 truncate">{cand.subtitle}</span>
        {/if}
      </span>
    </button>
  {/each}
</div>
