<script lang="ts">
  import {
    AppWindow,
    BookOpen,
    FilmStrip,
    FolderSimple,
    GameController,
    MusicNotes,
    PuzzlePiece
  } from 'phosphor-svelte';
  import { normalizeShareCategory } from '../../utils/communityCatalog';

  let {
    category = 'other',
    steamAppId = 0,
    size = 14,
    weight = 'regular' as 'thin' | 'light' | 'regular' | 'bold' | 'fill' | 'duotone',
    class: className = ''
  }: {
    category?: string;
    steamAppId?: number;
    size?: number;
    weight?: 'thin' | 'light' | 'regular' | 'bold' | 'fill' | 'duotone';
    class?: string;
  } = $props();

  let resolved = $derived(normalizeShareCategory(category, steamAppId));
</script>

{#if resolved === 'game'}
  <GameController {size} {weight} class={className} />
{:else if resolved === 'software'}
  <AppWindow {size} {weight} class={className} />
{:else if resolved === 'video'}
  <FilmStrip {size} {weight} class={className} />
{:else if resolved === 'music'}
  <MusicNotes {size} {weight} class={className} />
{:else if resolved === 'books'}
  <BookOpen {size} {weight} class={className} />
{:else if resolved === 'mods'}
  <PuzzlePiece {size} {weight} class={className} />
{:else}
  <FolderSimple {size} {weight} class={className} />
{/if}
