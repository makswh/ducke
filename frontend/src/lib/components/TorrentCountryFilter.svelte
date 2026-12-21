<script lang="ts">
  import { onMount } from 'svelte';
  import { Globe, MagnifyingGlass, Check, X, ArrowClockwise } from 'phosphor-svelte';
  import { sound } from '../navigation/audio';
  import * as AppAPI from '../../../wailsjs/go/main/App';

  interface CountryInfo {
    code: string;
    nameRu: string;
    nameEn: string;
    popular: boolean;
  }

  interface GeoIPStatusInfo {
    loaded: boolean;
    ipv4Ranges: number;
    ipv6Ranges: number;
    countryCount: number;
    updatedAt: number;
    source: string;
    isCustomUpdated: boolean;
    isActive: boolean;
    allowedCountries: string[];
    blockedCount: number;
    allowedCount: number;
  }

  let {
    allowedCountries = $bindable<string[]>([]),
    isBigPicture = false,
    onChanged = () => {}
  }: {
    allowedCountries?: string[];
    isBigPicture?: boolean;
    onChanged?: () => void;
  } = $props();

  let countries = $state<CountryInfo[]>([]);
  let geoStatus = $state<GeoIPStatusInfo | null>(null);
  let searchQuery = $state<string>('');
  let isUpdatingDb = $state<boolean>(false);
  let updateFeedback = $state<{ type: 'success' | 'error'; text: string } | null>(null);

  function getAppAPI(): any {
    if (typeof window !== 'undefined' && (window as any)?.go?.main?.App) {
      return (window as any).go.main.App;
    }
    return AppAPI;
  }

  async function loadGeoData() {
    const api = getAppAPI();
    try {
      if (typeof api?.GetAvailableCountries === 'function') {
        const list = await api.GetAvailableCountries();
        if (Array.isArray(list)) {
          countries = list;
        }
      }
    } catch (e) {
      console.warn('[TorrentCountryFilter] Failed to load countries:', e);
    }

    try {
      if (typeof api?.GetGeoIPStatus === 'function') {
        const status = await api.GetGeoIPStatus();
        if (status) {
          geoStatus = status;
        }
      }
    } catch (e) {
      console.warn('[TorrentCountryFilter] Failed to load GeoIP status:', e);
    }
  }

  onMount(() => {
    loadGeoData();
  });

  let selectedSet = $derived.by(() => {
    const set = new Set<string>();
    if (Array.isArray(allowedCountries)) {
      for (const code of allowedCountries) {
        if (typeof code === 'string' && code.trim()) {
          set.add(code.trim().toUpperCase());
        }
      }
    }
    return set;
  });

  let countryNameByCode = $derived.by(() => {
    const map = new Map<string, string>();
    for (const c of countries) {
      map.set(c.code, c.nameRu || c.code);
    }
    return map;
  });

  let popularCountries = $derived.by(() => {
    return countries.filter((c) => c.popular);
  });

  let filteredCountries = $derived.by(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return countries;
    return countries.filter((c) => {
      return (
        c.code.toLowerCase().includes(q) ||
        c.nameRu.toLowerCase().includes(q) ||
        c.nameEn.toLowerCase().includes(q)
      );
    });
  });

  function toggleCountry(code: string) {
    if (isBigPicture) sound.playSelect();
    const norm = code.trim().toUpperCase();
    const next = new Set(selectedSet);
    if (next.has(norm)) {
      next.delete(norm);
    } else {
      next.add(norm);
    }
    allowedCountries = Array.from(next).sort();
    onChanged();
    setTimeout(loadGeoData, 150);
  }

  function clearAll() {
    if (isBigPicture) sound.playSelect();
    allowedCountries = [];
    onChanged();
    setTimeout(loadGeoData, 150);
  }

  async function handleUpdateGeoDB() {
    if (isUpdatingDb) return;
    if (isBigPicture) sound.playSelect();
    isUpdatingDb = true;
    updateFeedback = null;
    try {
      const api = getAppAPI();
      if (typeof api?.UpdateGeoIPDatabase !== 'function') {
        throw new Error('Функция обновления GeoIP недоступна');
      }
      const status = await api.UpdateGeoIPDatabase();
      if (status) {
        geoStatus = status;
      }
      await loadGeoData();
      updateFeedback = {
        type: 'success',
        text: `База GeoIP обновлена (${(status?.ipv4Ranges || 0).toLocaleString('ru-RU')} IPv4 / ${(status?.ipv6Ranges || 0).toLocaleString('ru-RU')} IPv6)`
      };
    } catch (e: any) {
      updateFeedback = {
        type: 'error',
        text: e?.message || 'Не удалось обновить базу GeoIP'
      };
    } finally {
      isUpdatingDb = false;
    }
  }

  function formatDateUnix(ts: number): string {
    if (!ts || ts <= 0) return 'встроенная';
    try {
      return new Date(ts * 1000).toLocaleDateString('ru-RU', {
        day: '2-digit',
        month: '2-digit',
        year: 'numeric'
      });
    } catch {
      return 'встроенная';
    }
  }
</script>

<div class="space-y-4 {isBigPicture ? 'pt-4' : ''}">
  <!-- Header Row -->
  <div class="flex flex-wrap items-start justify-between gap-3">
    <div class="space-y-0.5 min-w-0">
      <div class="flex items-center gap-2">
        <Globe class="w-4 h-4 text-[#66c0f4] shrink-0" />
        <span class="{isBigPicture ? 'text-sm font-semibold text-white' : 'text-[13.5px] text-white font-medium'}">
          Страны для торрент-загрузки
        </span>
      </div>
      <p class="text-[11.5px] text-white/40 leading-relaxed">
        Пусто — все страны. Если выбраны страны, трафик идёт строго с IP выбранных стран (остальные и неизвестные IP блокируются).
      </p>
    </div>

    <div class="flex items-center gap-2 shrink-0">
      {#if selectedSet.size === 0}
        <span class="px-2.5 py-1 rounded-[6px] bg-white/[0.05] text-[11px] font-mono text-white/55">
          Все страны
        </span>
      {:else}
        <span class="px-2.5 py-1 rounded-[6px] bg-[#66c0f4]/15 text-[11px] font-mono font-medium text-[#66c0f4] tabular-nums">
          Выбрано: {selectedSet.size}
        </span>
        <button
          data-nav-item
          type="button"
          onclick={clearAll}
          class="h-7 px-2.5 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-[11px] font-medium text-white/75 hover:text-white transition-colors duration-150 cursor-pointer"
        >
          Сбросить
        </button>
      {/if}
    </div>
  </div>

  <!-- Selected Country Chips -->
  {#if selectedSet.size > 0}
    <div class="flex flex-wrap items-center gap-1.5">
      {#each Array.from(selectedSet).sort() as code (code)}
        <button
          data-nav-item
          type="button"
          onclick={() => toggleCountry(code)}
          title="Убрать страну {code}"
          class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-[6px] bg-[#66c0f4]/15 hover:bg-[#66c0f4]/25 text-xs text-white transition-colors duration-150 cursor-pointer"
        >
          <span class="font-mono font-semibold text-[#66c0f4]">{code}</span>
          <span class="text-white/85">{countryNameByCode.get(code) || code}</span>
          <X class="w-3 h-3 text-white/50 hover:text-white" />
        </button>
      {/each}
    </div>
  {/if}

  <!-- Search Input -->
  <div class="relative">
    <MagnifyingGlass class="w-3.5 h-3.5 text-white/35 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
    <input
      data-nav-item
      type="text"
      bind:value={searchQuery}
      placeholder="Поиск страны по названию или коду (RU, KZ, DE)..."
      class="w-full bg-white/[0.04] hover:bg-white/[0.06] focus:bg-white/[0.08] rounded-[6px] pl-8 pr-8 py-2 text-xs text-white placeholder:text-white/30 focus:outline-none transition-colors duration-150"
    />
    {#if searchQuery}
      <button
        type="button"
        aria-label="Очистить поиск"
        onclick={() => (searchQuery = '')}
        class="absolute right-2.5 top-1/2 -translate-y-1/2 text-white/40 hover:text-white p-0.5 cursor-pointer"
      >
        <X class="w-3.5 h-3.5" />
      </button>
    {/if}
  </div>

  <!-- Quick-Select Popular Countries (when search is empty) -->
  {#if !searchQuery.trim() && popularCountries.length > 0}
    <div class="space-y-1.5">
      <div class="text-[10.5px] font-medium uppercase tracking-wider text-white/35">Популярные</div>
      <div class="flex flex-wrap gap-1.5">
        {#each popularCountries as c (c.code)}
          {@const active = selectedSet.has(c.code)}
          <button
            data-nav-item
            type="button"
            onclick={() => toggleCountry(c.code)}
            class="h-7 px-2.5 rounded-[6px] text-[11px] transition-colors duration-150 cursor-pointer flex items-center gap-1.5 {active ? 'bg-[#66c0f4]/20 text-white font-medium' : 'bg-white/[0.04] hover:bg-white/[0.08] text-white/60 hover:text-white'}"
          >
            <span class="font-mono {active ? 'text-[#66c0f4]' : 'text-white/45'}">{c.code}</span>
            <span>{c.nameRu}</span>
          </button>
        {/each}
      </div>
    </div>
  {/if}

  <!-- Scrollable Multi-Select List -->
  <div class="-mx-2.5 overflow-y-auto custom-scrollbar {isBigPicture ? 'max-h-72' : 'max-h-56'} space-y-0.5">
    {#if filteredCountries.length === 0}
      <div class="px-2.5 py-4 text-xs text-white/35">
        Страны не найдены
      </div>
    {:else}
      {#each filteredCountries as c (c.code)}
        {@const checked = selectedSet.has(c.code)}
        <button
          data-nav-item
          type="button"
          onclick={() => toggleCountry(c.code)}
          class="w-full flex items-center justify-between px-2.5 py-2 rounded-[6px] text-left text-xs transition-colors duration-150 cursor-pointer {checked ? 'bg-[#66c0f4]/10 text-white' : 'text-white/75 hover:bg-white/[0.04] hover:text-white'}"
        >
          <div class="flex items-center gap-2.5 min-w-0">
            <span class="w-4 h-4 rounded-[4px] flex items-center justify-center shrink-0 transition-colors duration-150 {checked ? 'bg-[#66c0f4] text-[#07080a]' : 'bg-white/[0.08] text-transparent'}">
              <Check class="w-3 h-3" weight="bold" />
            </span>
            <span class="font-mono text-[11px] font-medium w-7 shrink-0 {checked ? 'text-[#66c0f4]' : 'text-white/45'}">{c.code}</span>
            <span class="truncate {checked ? 'font-medium text-white' : ''}">{c.nameRu}</span>
          </div>
          <span class="text-[11px] text-white/30 truncate ml-3 hidden sm:inline">{c.nameEn}</span>
        </button>
      {/each}
    {/if}
  </div>

  <!-- GeoIP Database Status & Manual Update Footer -->
  <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2 pt-0.5 text-[11px]">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-white/35 tabular-nums">
      {#if geoStatus?.loaded}
        <span>GeoIP: {geoStatus.ipv4Ranges.toLocaleString('ru-RU')} IPv4 · {geoStatus.ipv6Ranges.toLocaleString('ru-RU')} IPv6</span>
        <span>Дата: {formatDateUnix(geoStatus.updatedAt)}</span>
        {#if geoStatus.isActive}
          <span class="text-white/55">Заблокировано IP: {geoStatus.blockedCount.toLocaleString('ru-RU')}</span>
        {/if}
      {:else}
        <span class="text-amber-300/90">GeoIP база не загружена (при включении фильтра все IP будут заблокированы)</span>
      {/if}
    </div>

    <button
      data-nav-item
      type="button"
      disabled={isUpdatingDb}
      onclick={handleUpdateGeoDB}
      class="h-7 px-3 rounded-[6px] bg-white/[0.05] hover:bg-white/[0.10] text-[11px] font-medium text-white/75 hover:text-white transition-colors duration-150 cursor-pointer flex items-center gap-1.5 self-start sm:self-auto disabled:opacity-50"
    >
      <ArrowClockwise class="w-3.5 h-3.5 {isUpdatingDb ? 'animate-spin text-[#66c0f4]' : ''}" />
      <span>{isUpdatingDb ? 'Обновление...' : 'Обновить базу GeoIP'}</span>
    </button>
  </div>

  {#if updateFeedback}
    <div class="px-3.5 py-2 rounded-[8px] text-xs flex items-center justify-between gap-3 {updateFeedback.type === 'success' ? 'bg-emerald-500/10 text-emerald-300' : 'bg-rose-500/10 text-rose-300'}">
      <span>{updateFeedback.text}</span>
      <button type="button" onclick={() => (updateFeedback = null)} class="text-white/50 hover:text-white p-0.5 cursor-pointer">
        <X class="w-3.5 h-3.5" />
      </button>
    </div>
  {/if}

  <p class="text-[11px] text-white/35 leading-relaxed">
    Фильтр блокирует пиров, DHT, WebSeed и неизвестные/локальные IP до передачи данных. Короткие запросы к трекерам остаются для получения списка пиров.
  </p>
</div>
