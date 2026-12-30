<script lang="ts">
  import { onMount } from 'svelte';
  import { CaretDown, CaretRight, Check, File, Folder, FolderOpen, Minus, Play } from 'phosphor-svelte';
  import { flattenVisibleTree, type FileTreeNode } from '../../utils/shareFileTree';
  import { isVideoFilePath } from '../../utils/videoStream';

  const ROW_HEIGHT = 30;
  const MAX_HEIGHT = 420;
  const OVERSCAN = 10;

  let {
    tree,
    expanded,
    selectable = false,
    selectedFiles = new Set<string>(),
    onToggleDir = (_id: string) => {},
    onToggleFile = (_relPath: string) => {},
    onToggleDirSelect = (_dirPath: string) => {},
    onPlayFile = undefined as ((relPath: string) => void) | undefined,
    formatBytes
  }: {
    tree: FileTreeNode;
    expanded: Set<string>;
    selectable?: boolean;
    selectedFiles?: Set<string>;
    onToggleDir: (id: string) => void;
    onToggleFile?: (relPath: string) => void;
    onToggleDirSelect?: (dirPath: string) => void;
    onPlayFile?: (relPath: string) => void;
    formatBytes: (bytes: number) => string;
  } = $props();

  let scrollEl = $state<HTMLDivElement | null>(null);
  let scrollTop = $state(0);
  let viewportHeight = $state(MAX_HEIGHT);

  let rows = $derived(flattenVisibleTree(tree, expanded));
  let totalHeight = $derived(rows.length * ROW_HEIGHT);
  let containerHeight = $derived(Math.min(totalHeight, MAX_HEIGHT));

  function dirCheckState(dirPath: string): 'all' | 'some' | 'none' {
    if (!selectable || selectedFiles.size === 0) return 'none';
    const prefix = dirPath + '/';
    let totalInDir = 0;
    let selectedInDir = 0;
    const findNode = (node: FileTreeNode): FileTreeNode | null => {
      if (node.isDir && node.id === dirPath) return node;
      if (!node.children) return null;
      for (const ch of node.children) {
        if (!ch.isDir) continue;
        if (ch.id === dirPath) return ch;
        if (dirPath.startsWith(ch.id + '/')) return findNode(ch);
      }
      return null;
    };
    const target = findNode(tree);
    if (target) {
      totalInDir = target.fileCount;
    }
    for (const p of selectedFiles) {
      if (p.startsWith(prefix)) selectedInDir++;
    }
    if (selectedInDir === 0) return 'none';
    if (totalInDir > 0 && selectedInDir >= totalInDir) return 'all';
    return 'some';
  }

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
        {@const dState = selectable ? dirCheckState(row.path) : 'none'}
        <div
          role="treeitem"
          aria-selected={dState === 'all'}
          aria-expanded={row.isExpanded}
          aria-level={row.depth + 1}
          title={row.path}
          style="transform: translateY({top}px); height: {ROW_HEIGHT}px; padding-left: {padLeft}px; padding-right: 8px;"
          class="absolute left-0 right-0 top-0 w-full flex items-center justify-between gap-2 rounded-none hover:bg-white/[0.04] transition-colors duration-100 text-xs"
        >
          <span class="flex items-center gap-1.5 min-w-0 flex-1">
            {#if selectable}
              <button
                type="button"
                onclick={(e) => {
                  e.stopPropagation();
                  onToggleDirSelect(row.path);
                }}
                aria-label="Выбрать папку {row.name}"
                class="w-3.5 h-3.5 rounded-none border flex items-center justify-center flex-shrink-0 transition-colors cursor-pointer {dState === 'all'
                  ? 'bg-accent border-accent text-accent-fg'
                  : dState === 'some'
                    ? 'bg-accent/25 border-accent text-accent'
                    : 'border-white/25 hover:border-white/50 bg-transparent'}"
              >
                {#if dState === 'all'}
                  <Check size={10} weight="bold" />
                {:else if dState === 'some'}
                  <Minus size={10} weight="bold" />
                {/if}
              </button>
            {/if}
            <button
              type="button"
              onclick={() => onToggleDir(row.id)}
              onkeydown={(e) => handleDirKeydown(e, row.id, row.isExpanded)}
              class="flex items-center gap-1.5 min-w-0 flex-1 text-left cursor-pointer focus:outline-none"
            >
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
            </button>
          </span>
          <span class="font-mono text-[11px] text-white/45 tabular-nums flex-shrink-0">{formatBytes(row.size)}</span>
        </div>
      {:else}
        {@const playable = Boolean(onPlayFile && isVideoFilePath(row.path))}
        {@const checked = selectable && selectedFiles.has(row.path)}
        <div
          role="treeitem"
          aria-selected={checked}
          aria-level={row.depth + 1}
          title={row.path}
          style="transform: translateY({top}px); height: {ROW_HEIGHT}px; padding-left: {padLeft}px; padding-right: 8px;"
          class="group absolute left-0 right-0 top-0 w-full flex items-center justify-between gap-2 rounded-none hover:bg-white/[0.04] transition-colors duration-100 text-xs"
        >
          <span class="flex items-center gap-1.5 min-w-0 flex-1">
            {#if selectable}
              <button
                type="button"
                onclick={() => onToggleFile(row.path)}
                aria-label="Выбрать файл {row.name}"
                class="w-3.5 h-3.5 rounded-none border flex items-center justify-center flex-shrink-0 transition-colors cursor-pointer {checked
                  ? 'bg-accent border-accent text-accent-fg'
                  : 'border-white/25 hover:border-white/50 bg-transparent'}"
              >
                {#if checked}
                  <Check size={10} weight="bold" />
                {/if}
              </button>
            {:else}
              <span class="w-[11px] flex-shrink-0"></span>
            {/if}
            <File size={13} class="{playable ? 'text-accent/80' : 'text-white/35'} flex-shrink-0" />
            {#if selectable}
              <button
                type="button"
                onclick={() => onToggleFile(row.path)}
                class="text-left truncate cursor-pointer {checked ? 'text-white' : 'text-white/65 hover:text-white/90'}"
              >
                {row.name}
              </button>
            {:else}
              <span class="text-white/75 truncate">{row.name}</span>
            {/if}
          </span>
          <span class="flex items-center gap-2 flex-shrink-0">
            {#if playable}
              <button
                type="button"
                onclick={() => onPlayFile?.(row.path)}
                title="Смотреть"
                aria-label="Смотреть {row.name}"
                class="h-5 w-5 rounded-none bg-white/[0.07] hover:bg-accent hover:text-accent-fg text-white/80 flex items-center justify-center transition-colors cursor-pointer"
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
