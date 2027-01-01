<script lang="ts">
  import { sanitizeSteamHtml } from '../../utils/sanitizeHtml';

  let {
    pcRequirements = ''
  }: {
    pcRequirements?: string;
  } = $props();
</script>

<div class="px-6 sm:px-8 py-7 max-w-[82ch] space-y-4">
  <h3 class="text-[11px] font-semibold uppercase tracking-[0.12em] text-white/45">
    Системные требования
  </h3>
  <div class="steam-html-content text-sm text-white/70 leading-relaxed [&_ul]:my-2.5 [&_ul]:pl-5 [&_li]:mb-1.5 [&_strong]:text-white/95 [&_h2]:text-xs [&_h2]:uppercase [&_h2]:tracking-wider [&_h2]:text-white/85">
    {@html sanitizeSteamHtml(pcRequirements)}
  </div>
</div>
