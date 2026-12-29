<script lang="ts">
  import { onMount } from 'svelte';
  import { CaretDown, CaretRight, File, Folder, FolderOpen, Play } from 'phosphor-svelte';
  import { flattenVisibleTree, type FileTreeNode } from '../../utils/shareFileTree';
  import { isVideoFilePath } from '../../utils/videoStream';

  const ROW_HEIGHT = 30;
  const MAX_HEIGHT = 420;
  const OVERSCAN = 10;

  let {
    tree,
    expanded,
    onToggleDir = (_id: string) => {},
    onPlayFile = undefined as ((relPath: string) => void) | undefined,
    formatBytes
  }: {
    tree: FileTreeNode;
    expanded: Set<string>;
    onToggleDir: (id: string) => void;
    onPlayFile?: (relPath: string) => void;
    formatBytes: (bytes: number) => string;
  } = $props();

  let scrollEl = $state<HTMLDivElement | null>(null);
  let scrollTop = $state(0);
  let viewportHeight = $state(MAX_HEIGHT);

  let rows = $derived(flattenVisibleTree(tree, expanded));
  let totalHeight = $derived(rows.length * ROW_HEIGHT);
  let containerHeight = $derived(Math.min(totalHeight, MAX_HEIGHT));

  $effect(() => {
    const maxScroll = Math.max(0, totalHeight - viewportHeight);
    if (scrollTop > maxScroll) {
      scrollTop = maxScroll;
      if (scrollEl) scrollEl.scrollTop = maxScroll;
    }
  });

  let startIndex = $derived(Math.max(0, Math.floor(scrollTop / ROW_HEIGHT) - OVERSCAN));
  let endIndex = $derived(
    Math.min(rows.length, Math.ceil((scrollTop + Math.max(viewportHeight, containerHeight)) / ROW_HEIGHT) + OVERSCAN)
  );
  let visibleRows = $derived(rows.slice(startIndex, endIndex));

  function handleScroll(e: Event) {
    scrollTop = (e.currentTarget as HTMLDivElement).scrollTop;
  }

  function handleDirKeydown(e: KeyboardEvent, id: string, isExpanded: boolean) {
    if (e.key === 'ArrowRight' && !isExpanded) {
      e.preventDefault();
      onToggleDir(id);
    } else if (e.key === 'ArrowLeft' && isExpanded) {
      e.preventDefault();
      onToggleDir(id);
    }
  }

  onMount(() => {
    if (!scrollEl || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver((entries) => {
      const h = entries[0]?.contentRect.height;
      if (h && h > 0) viewportHeight = h;
    });
    ro.observe(scrollEl);
    return () => ro.disconnect();
  });
</script>

<div
  bind:this={scrollEl}
  onscroll={handleScroll}
  role="tree"
  class="w-full overflow-y-auto custom-scrollbar -mx-2 px-0"
  style="height: {containerHeight}px;"
>
  <div class="relative w-full" style="height: {totalHeight}px;">
    {#each visibleRows as row, i (row.id)}
      {@const top = (startIndex + i) * ROW_HEIGHT}
      {@const padLeft = 8 + row.depth * 16}
      {#if row.isDir}
        <button
          type="button"
          role="treeitem"
          aria-selected="false"
          aria-expanded={row.isExpanded}
          aria-level={row.depth + 1}
          onclick={() => onToggleDir(row.id)}
          onkeydown={(e) => handleDirKeydown(e, row.id, row.isExpanded)}
          title={row.path}
          style="transform: translateY({top}px); height: {ROW_HEIGHT}px; padding-left: {padLeft}px; padding-right: 8px;"
          class="absolute left-0 right-0 top-0 w-full flex items-center justify-between gap-2 rounded-[5px] hover:bg-white/[0.04] transition-colors duration-100 cursor-pointer text-left text-xs focus:outline-none focus-visible:bg-white/[0.07]"
        >
          <span class="flex items-center gap-1.5 min-w-0">
            <span class="w-[11px] flex items-center justify-center text-white/40 flex-shrink-0">
              {#if row.isExpanded}
                <CaretDown size={11} weight="bold" />
              {:else}
                <CaretRight size={11} weight="bold" />
              {/if}
            </span>
            <span class="text-accent/85 flex-shrink-0">
              {#if row.isExpanded}
                <FolderOpen size={14} weight="fill" />
              {:else}
                <Folder size={14} weight="fill" />
              {/if}
            </span>
            <span class="text-white/90 font-medium truncate">{row.name}</span>
            <span class="text-[10.5px] font-mono text-white/30 tabular-nums flex-shrink-0">{row.fileCount}</span>
          </span>
          <span class="font-mono text-[11px] text-white/45 tabular-nums flex-shrink-0">{formatBytes(row.size)}</span>
        </button>
      {:else}
        {@const playable = Boolean(onPlayFile && isVideoFilePath(row.path))}
        <div
          role="treeitem"
          aria-selected="false"
          aria-level={row.depth + 1}
          title={row.path}
          style="transform: translateY({top}px); height: {ROW_HEIGHT}px; padding-left: {padLeft}px; padding-right: 8px;"
          class="group absolute left-0 right-0 top-0 w-full flex items-center justify-between gap-2 rounded-[5px] hover:bg-white/[0.04] transition-colors duration-100 text-xs"
        >
          <span class="flex items-center gap-1.5 min-w-0">
            <span class="w-[11px] flex-shrink-0"></span>
            <File size={13} class="{playable ? 'text-accent/80' : 'text-white/35'} flex-shrink-0" />
            <span class="text-white/75 truncate">{row.name}</span>
          </span>
          <span class="flex items-center gap-2 flex-shrink-0">
            {#if playable}
              <button
                type="button"
                onclick={() => onPlayFile?.(row.path)}
                title="Смотреть"
                aria-label="Смотреть {row.name}"
                class="h-5 w-5 rounded-[4px] bg-white/[0.07] hover:bg-accent hover:text-accent-fg text-white/80 flex items-center justify-center transition-colors cursor-pointer"
              >
                <Play size={10} weight="fill" />
              </button>
            {/if}
            <span class="font-mono text-[11px] text-white/40 tabular-nums">{formatBytes(row.size)}</span>
          </span>
        </div>
      {/if}
    {/each}
  </div>
</div>
