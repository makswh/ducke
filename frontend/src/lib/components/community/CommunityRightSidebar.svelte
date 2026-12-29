<script lang="ts">
  import { untrack } from 'svelte';
  import {
    MagnifyingGlass,
    X,
    CaretDown,
    CaretRight,
    ChatCircleText,
    Copy,
    Check,
    Shield,
    Prohibit,
    FolderSimple,
    ArrowsLeftRight,
    LockSimple,
    Tag,
    ArrowUp,
    ArrowDown
  } from 'phosphor-svelte';
  import * as AppAPI from '../../../../bindings/gamevault/app';
  import { communityStore } from '../../stores/community.svelte';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import { themeStore } from '../../stores/theme.svelte';
  import CategoryIcon from './CategoryIcon.svelte';
  import {
    peerColorForTheme,
    peerInitials,
    formatBytes,
    formatShareDate,
    formatShareFullDate,
    pluralizeRu
  } from '../../utils/communityFormat';
  import type {
    RoomSummary,
    RoomMember,
    ShareDTO,
    UploadSessionDTO,
    IndexTaskDTO
  } from '../../types/community';

  let {
    mode = 'room' as 'room' | 'dm',
    room = null as RoomSummary | null,
    dmPeerId = '',
    members = [] as RoomMember[],
    shares = [] as ShareDTO[],
    uploads = [] as UploadSessionDTO[],
    indexTasks = [] as IndexTaskDTO[],
    selectedShareId = null as string | null,
    onOpenDM = (_peerId: string) => {},
    onOpenShareById = (_shareId: string) => {},
    onSelectShare = undefined as ((share: ShareDTO) => void) | undefined,
    onOpenRoomTab = (_tab: 'shares' | 'members' | 'activity') => {},
    onRefreshMembers = () => {},
    onToast = (_msg: string) => {}
  }: {
    mode?: 'room' | 'dm';
    room?: RoomSummary | null;
    dmPeerId?: string;
    members?: RoomMember[];
    shares?: ShareDTO[];
    uploads?: UploadSessionDTO[];
    indexTasks?: IndexTaskDTO[];
    selectedShareId?: string | null;
    onOpenDM?: (peerId: string) => void;
    onOpenShareById?: (shareId: string) => void;
    onSelectShare?: (share: ShareDTO) => void;
    onOpenRoomTab?: (tab: 'shares' | 'members' | 'activity') => void;
    onRefreshMembers?: () => void;
    onToast?: (msg: string) => void;
  } = $props();

  const DM_VIEW_KEY = 'ducke_community_dm_shares_view';
  const DM_SORT_KEY = 'ducke_community_dm_shares_sort';
  const DM_SORT_DIR_KEY = 'ducke_community_dm_shares_dir';

  type DmViewMode = 'all' | 'tags';
  type DmSortBy = 'date' | 'size' | 'name';
  type DmSortDir = 'asc' | 'desc';

  function readPref<T extends string>(key: string, allowed: readonly T[], fallback: T): T {
    if (typeof window === 'undefined') return fallback;
    try {
      const raw = window.localStorage.getItem(key);
      if (raw && (allowed as readonly string[]).includes(raw)) return raw as T;
    } catch {}
    return fallback;
  }

  function writePref(key: string, value: string) {
    if (typeof window === 'undefined') return;
    try {
      window.localStorage.setItem(key, value);
    } catch {}
  }

  interface DmTagGroup {
    key: string;
    label: string;
    shares: ShareDTO[];
    untagged: boolean;
  }

  interface MemberEntry {
    member: RoomMember;
    sharedBytes: number;
    seededShares: ShareDTO[];
    hasActiveUpload: boolean;
  }

  let searchQuery = $state('');
  let searchOpen = $state(false);
  let seedersOnly = $state(false);
  let expandedPeerId = $state<string | null>(null);
  let offlineToggled = $state<boolean | null>(null);
  let copiedId = $state<string | null>(null);
  let confirmBanPeerId = $state<string | null>(null);
  let actionError = $state('');
  let copyTimer: ReturnType<typeof setTimeout> | null = null;
  let banConfirmTimer: ReturnType<typeof setTimeout> | null = null;

  let dmSearchQuery = $state('');
  let dmViewMode = $state<DmViewMode>(readPref(DM_VIEW_KEY, ['all', 'tags'] as const, 'all'));
  let dmSortBy = $state<DmSortBy>(readPref(DM_SORT_KEY, ['date', 'size', 'name'] as const, 'date'));
  let dmSortDir = $state<DmSortDir>(readPref(DM_SORT_DIR_KEY, ['asc', 'desc'] as const, 'desc'));
  let dmTagToggleState = $state<Record<string, boolean>>({});

  let isLight = $derived(themeStore.resolvedTheme === 'light');

  $effect(() => {
    const _rid = room?.roomId || '';
    const _dm = dmPeerId;
    expandedPeerId = null;
    confirmBanPeerId = null;
    actionError = '';
    offlineToggled = null;
    dmSearchQuery = '';
    dmTagToggleState = {};
    void _rid;
    void _dm;
  });

  function setDmViewMode(next: DmViewMode) {
    dmViewMode = next;
    writePref(DM_VIEW_KEY, next);
  }

  function setDmSort(field: DmSortBy) {
    if (dmSortBy === field) {
      dmSortDir = dmSortDir === 'asc' ? 'desc' : 'asc';
    } else {
      dmSortBy = field;
      dmSortDir = field === 'name' ? 'asc' : 'desc';
    }
    writePref(DM_SORT_KEY, dmSortBy);
    writePref(DM_SORT_DIR_KEY, dmSortDir);
  }

  function handleSelectShare(sh: ShareDTO) {
    if (onSelectShare) {
      onSelectShare(sh);
    } else {
      onOpenShareById(sh.shareId);
    }
  }

  function connFullLabel(ct: string): string {
    switch (ct) {
      case 'direct-lan':
        return 'LAN';
      case 'direct-stun':
        return 'Direct P2P';
      case 'relay-turn':
        return 'TURN Relay';
      case 'self':
        return 'Вы';
      case 'offline':
        return 'Офлайн';
      default:
        return 'Подключение…';
    }
  }

  function roleLabel(role: string): string {
    if (role === 'owner') return 'Владелец';
    if (role === 'moderator') return 'Модератор';
    return '';
  }

  function formatSpeed(bps: number): string {
    if (!bps || bps <= 0) return '0 Б/с';
    return `${formatBytes(bps)}/с`;
  }

  let activeUploads = $derived(uploads.filter((u) => u.active));
  let activeIndexing = $derived(indexTasks.filter((t) => t.status === 'indexing'));
  let activeRoomDownloads = $derived(
    room ? downloadsStore.getP2PDownloadsForRoom(room.roomId) : []
  );
  let activeUploadSpeed = $derived(
    activeUploads.reduce((sum, u) => sum + (u.speedBps || 0), 0)
  );
  let activeDownloadSpeed = $derived(
    activeRoomDownloads.reduce(
      (sum, d) => sum + (d.status === 'downloading' ? d.speedBytesPerSec || 0 : 0),
      0
    )
  );
  let activeUploadPeerSet = $derived(new Set(activeUploads.map((u) => u.peerId)));

  let memberEntries = $derived.by<MemberEntry[]>(() => {
    return members.map((member) => {
      const seen = new Set<string>();
      const seededShares: ShareDTO[] = [];
      let sharedBytes = 0;
      for (const share of shares) {
        const key = share.manifestHash || share.shareId;
        if (seen.has(key)) continue;
        const isSeeding =
          (share.seederPeerIds || []).includes(member.peerId) ||
          (member.isSelf && share.isSeeding);
        if (isSeeding) {
          seen.add(key);
          seededShares.push(share);
          sharedBytes += share.totalBytes || 0;
        }
      }
      return {
        member,
        sharedBytes,
        seededShares,
        hasActiveUpload: activeUploadPeerSet.has(member.peerId)
      };
    });
  });

  let seedersCount = $derived(memberEntries.filter((e) => e.sharedBytes > 0).length);
  let showSearchInput = $derived(searchOpen || searchQuery.length > 0 || members.length > 10);

  let filteredEntries = $derived.by<MemberEntry[]>(() => {
    const q = searchQuery.trim().toLowerCase();
    return memberEntries.filter((entry) => {
      if (seedersOnly && entry.sharedBytes <= 0) return false;
      if (!q) return true;
      return (
        (entry.member.nickname || '').toLowerCase().includes(q) ||
        (entry.member.peerId || '').toLowerCase().includes(q)
      );
    });
  });

  const ROLE_ORDER: Record<string, number> = { owner: 0, moderator: 1, member: 2 };

  function sortEntries(list: MemberEntry[]): MemberEntry[] {
    return [...list].sort(
      (a, b) =>
        (ROLE_ORDER[a.member.role] ?? 2) - (ROLE_ORDER[b.member.role] ?? 2) ||
        (b.sharedBytes || 0) - (a.sharedBytes || 0) ||
        (a.member.nickname || '').localeCompare(b.member.nickname || '', 'ru')
    );
  }

  let onlineGroup = $derived(
    sortEntries(filteredEntries.filter((e) => e.member.online !== false))
  );
  let offlineGroup = $derived(
    sortEntries(filteredEntries.filter((e) => e.member.online === false))
  );

  let isOfflineCollapsed = $derived(
    searchQuery.trim().length > 0
      ? false
      : offlineToggled !== null
        ? offlineToggled
        : offlineGroup.length > 5
  );

  function shareTime(s: ShareDTO): number {
    return s.createdAt || s.updatedAt || 0;
  }

  function sortShareList(list: ShareDTO[]): ShareDTO[] {
    const dir = dmSortDir === 'asc' ? 1 : -1;
    return [...list].sort((a, b) => {
      if (dmSortBy === 'name') {
        return (a.title || '').localeCompare(b.title || '', 'ru', { sensitivity: 'base' }) * dir;
      }
      if (dmSortBy === 'size') {
        const diff = ((a.totalBytes || 0) - (b.totalBytes || 0)) * dir;
        if (diff !== 0) return diff;
        return (a.title || '').localeCompare(b.title || '', 'ru', { sensitivity: 'base' });
      }
      const diff = (shareTime(a) - shareTime(b)) * dir;
      if (diff !== 0) return diff;
      return (a.title || '').localeCompare(b.title || '', 'ru', { sensitivity: 'base' });
    });
  }

  let dmMember = $derived(dmPeerId ? members.find((m) => m.peerId === dmPeerId) ?? null : null);
  let dmNickname = $derived(dmPeerId ? communityStore.peerNickname(dmPeerId) : '');
  let dmAvatarHash = $derived(dmPeerId ? communityStore.peerAvatarHash(dmPeerId) : '');
  let dmShares = $derived.by<ShareDTO[]>(() => {
    if (!dmPeerId) return [];
    const seen = new Set<string>();
    const out: ShareDTO[] = [];
    for (const s of shares) {
      if (!((s.seederPeerIds || []).includes(dmPeerId) || s.ownerPeerId === dmPeerId)) continue;
      const key = s.manifestHash || s.shareId;
      if (seen.has(key)) continue;
      seen.add(key);
      out.push(s);
    }
    return out;
  });
  let dmTotalBytes = $derived(dmShares.reduce((sum, s) => sum + (s.totalBytes || 0), 0));
  let filteredDmShares = $derived.by<ShareDTO[]>(() => {
    const q = dmSearchQuery.trim().toLowerCase();
    if (!q) return dmShares;
    return dmShares.filter((s) => {
      if ((s.title || '').toLowerCase().includes(q)) return true;
      if ((s.version || '').toLowerCase().includes(q)) return true;
      if ((s.description || '').toLowerCase().includes(q)) return true;
      if ((s.tags || []).some((t) => (t || '').toLowerCase().includes(q))) return true;
      return false;
    });
  });
  let sortedDmShares = $derived(sortShareList(filteredDmShares));
  let dmTagGroups = $derived.by<DmTagGroup[]>(() => {
    const map = new Map<string, { label: string; shares: ShareDTO[]; untagged: boolean }>();
    for (const s of filteredDmShares) {
      const seenTags = new Set<string>();
      const validTags: { key: string; label: string }[] = [];
      for (const raw of s.tags || []) {
        const trimmed = (raw || '').trim();
        if (!trimmed) continue;
        const k = trimmed.toLowerCase();
        if (seenTags.has(k)) continue;
        seenTags.add(k);
        validTags.push({ key: k, label: trimmed });
      }
      if (validTags.length === 0) {
        const bucket = map.get('__untagged__');
        if (bucket) {
          bucket.shares.push(s);
        } else {
          map.set('__untagged__', { label: 'Без тегов', shares: [s], untagged: true });
        }
        continue;
      }
      for (const tag of validTags) {
        const bucket = map.get(tag.key);
        if (bucket) {
          bucket.shares.push(s);
        } else {
          map.set(tag.key, { label: tag.label, shares: [s], untagged: false });
        }
      }
    }
    return Array.from(map.entries())
      .map(([key, val]) => ({
        key,
        label: val.label,
        untagged: val.untagged,
        shares: sortShareList(val.shares)
      }))
      .sort((a, b) => {
        if (a.untagged !== b.untagged) return a.untagged ? 1 : -1;
        const countDiff = b.shares.length - a.shares.length;
        if (countDiff !== 0) return countDiff;
        return a.label.localeCompare(b.label, 'ru', { sensitivity: 'base' });
      });
  });

  function isTagExpanded(key: string): boolean {
    if (dmSearchQuery.trim().length > 0) return true;
    if (key in dmTagToggleState) return dmTagToggleState[key];
    return false;
  }

  function toggleTagGroup(key: string) {
    dmTagToggleState = {
      ...dmTagToggleState,
      [key]: !isTagExpanded(key)
    };
  }

  let allTagsExpanded = $derived(
    dmTagGroups.length > 0 && dmTagGroups.every((g) => isTagExpanded(g.key))
  );

  function toggleAllTags() {
    const nextVal = !allTagsExpanded;
    const next: Record<string, boolean> = {};
    for (const g of dmTagGroups) {
      next[g.key] = nextVal;
    }
    dmTagToggleState = next;
  }

  $effect(() => {
    const hash = dmAvatarHash;
    const list = members;
    untrack(() => {
      if (hash && !communityStore.mediaCache[hash]) {
        communityStore.loadMedia(hash);
      }
      for (const m of list) {
        if (m.avatarHash && !communityStore.mediaCache[m.avatarHash]) {
          communityStore.loadMedia(m.avatarHash);
        }
      }
    });
  });

  function copyPeerId(id: string, e?: MouseEvent) {
    e?.stopPropagation();
    if (!id) return;
    navigator.clipboard?.writeText(id).catch(() => {});
    copiedId = id;
    onToast('PeerID скопирован');
    if (copyTimer) clearTimeout(copyTimer);
    copyTimer = setTimeout(() => {
      if (copiedId === id) copiedId = null;
    }, 1500);
  }

  async function toggleModerator(member: RoomMember) {
    if (!room) return;
    actionError = '';
    try {
      await AppAPI.SetRoomModerator(room.roomId, member.peerId, member.role !== 'moderator');
      onRefreshMembers();
    } catch (e: any) {
      actionError = e?.message || String(e);
    }
  }

  async function banMember(member: RoomMember) {
    if (!room) return;
    if (confirmBanPeerId !== member.peerId) {
      confirmBanPeerId = member.peerId;
      if (banConfirmTimer) clearTimeout(banConfirmTimer);
      banConfirmTimer = setTimeout(() => {
        if (confirmBanPeerId === member.peerId) confirmBanPeerId = null;
      }, 3500);
      return;
    }
    confirmBanPeerId = null;
    actionError = '';
    try {
      await AppAPI.BanRoomPeer(room.roomId, member.peerId);
      expandedPeerId = null;
      onToast(`${member.nickname} забанен`);
      onRefreshMembers();
    } catch (e: any) {
      actionError = e?.message || String(e);
    }
  }
</script>

{#snippet memberRow(entry: MemberEntry)}
  {@const m = entry.member}
  {@const color = peerColorForTheme(m.peerId, isLight)}
  {@const avatarUrl = m.avatarHash ? communityStore.mediaCache[m.avatarHash] : ''}
  {@const isOnline = m.online !== false}
  {@const isExpanded = expandedPeerId === m.peerId}
  {@const rLabel = roleLabel(m.role)}
  <div class="rounded-[6px] transition-colors {isExpanded ? 'bg-white/[0.03]' : ''}">
    <div class="group relative">
      <button
        type="button"
        onclick={() => {
          actionError = '';
          expandedPeerId = isExpanded ? null : m.peerId;
        }}
        class="w-full h-9 px-2 rounded-[6px] flex items-center gap-2 text-left transition-colors duration-150 cursor-pointer {isExpanded
          ? 'text-white'
          : 'hover:bg-white/[0.04]'}"
      >
        <div
          class="w-[26px] h-[26px] rounded-full flex-shrink-0 relative flex items-center justify-center {isOnline ? '' : 'opacity-55'}"
          style={avatarUrl ? '' : `background-color: ${color}20; color: ${color}`}
        >
          {#if avatarUrl}
            <img src={avatarUrl} alt={m.nickname} class="w-full h-full rounded-full object-cover" />
          {:else}
            <span class="text-[9.5px] font-semibold">{peerInitials(m.nickname)}</span>
          {/if}
          <span
            class="absolute -bottom-0.5 -right-0.5 w-2 h-2 rounded-full ring-2 ring-canvas {isOnline
              ? 'bg-accent'
              : 'bg-white/20'}"
          ></span>
        </div>

        <div class="min-w-0 flex-1 flex items-center gap-1">
          <span class="text-[12.5px] font-medium truncate {isOnline ? 'text-white/90' : 'text-white/45'}">
            {m.nickname}
          </span>
          {#if rLabel}
            <Shield
              size={11}
              weight={m.role === 'owner' ? 'fill' : 'regular'}
              class="text-white/35 flex-shrink-0"
              aria-label={rLabel}
            />
          {/if}
          {#if entry.hasActiveUpload}
            <span class="w-1.5 h-1.5 rounded-full bg-accent flex-shrink-0" title="Отдача"></span>
          {/if}
        </div>

        {#if entry.sharedBytes > 0}
          <span
            class="flex-shrink-0 text-[10.5px] font-mono tabular-nums text-white/45 transition-opacity {!m.isSelf ? 'group-hover:opacity-0' : ''}"
          >
            {formatBytes(entry.sharedBytes)}
          </span>
        {/if}
      </button>

      {#if !m.isSelf}
        <button
          type="button"
          onclick={(e) => {
            e.stopPropagation();
            onOpenDM(m.peerId);
          }}
          title="Написать"
          aria-label="Написать {m.nickname}"
          class="absolute right-1.5 top-1/2 -translate-y-1/2 w-6 h-6 rounded-[5px] flex items-center justify-center text-white/45 hover:text-accent hover:bg-white/[0.08] opacity-0 group-hover:opacity-100 focus-visible:opacity-100 transition-opacity cursor-pointer"
        >
          <ChatCircleText size={13} />
        </button>
      {/if}
    </div>

    {#if isExpanded}
      <div class="px-2.5 pb-2.5 pt-1 space-y-2 text-[11px]">
        <div class="flex items-center justify-between gap-2 text-white/45 font-mono text-[10.5px]">
          <span class="truncate">
            {rLabel ? `${rLabel} · ` : ''}{connFullLabel(m.connType)}
          </span>
          <button
            type="button"
            onclick={(e) => copyPeerId(m.peerId, e)}
            class="flex items-center gap-1 text-white/40 hover:text-white transition-colors cursor-pointer flex-shrink-0"
            title="Копировать PeerID"
          >
            <span>{m.peerId.slice(0, 8)}…</span>
            {#if copiedId === m.peerId}
              <Check size={10} weight="bold" class="text-accent" />
            {:else}
              <Copy size={10} />
            {/if}
          </button>
        </div>

        {#if entry.seededShares.length > 0}
          <div class="space-y-0.5">
            {#each entry.seededShares.slice(0, 3) as sh (sh.shareId)}
              <button
                type="button"
                onclick={() => handleSelectShare(sh)}
                class="w-full px-1.5 py-1 rounded-[5px] hover:bg-white/[0.06] flex items-center gap-1.5 text-left transition-colors cursor-pointer"
              >
                <CategoryIcon category={sh.category} steamAppId={sh.steamAppId} size={12} class="text-accent flex-shrink-0" />
                <span class="text-white/80 truncate flex-1">{sh.title}</span>
                <span class="text-[10px] font-mono text-white/35 tabular-nums flex-shrink-0">
                  {formatBytes(sh.totalBytes)}
                </span>
              </button>
            {/each}
            {#if entry.seededShares.length > 3}
              <button
                type="button"
                onclick={() => onOpenRoomTab('shares')}
                class="px-1.5 py-0.5 text-[10.5px] text-white/40 hover:text-white cursor-pointer"
              >
                +{entry.seededShares.length - 3}
              </button>
            {/if}
          </div>
        {/if}

        {#if actionError}
          <div class="text-[10.5px] text-rose-300">{actionError}</div>
        {/if}

        {#if !m.isSelf}
          <div class="flex items-center gap-1 pt-0.5">
            <button
              type="button"
              onclick={() => onOpenDM(m.peerId)}
              class="flex-1 h-6 px-2 rounded-[5px] bg-white/[0.06] hover:bg-white/[0.11] text-[11px] text-white/85 hover:text-white flex items-center justify-center gap-1 transition-colors cursor-pointer"
            >
              <ChatCircleText size={12} />
              <span>Написать</span>
            </button>
            {#if room?.isOwner && m.role !== 'owner'}
              <button
                type="button"
                onclick={() => toggleModerator(m)}
                title={m.role === 'moderator' ? 'Снять модератора' : 'Назначить модератором'}
                aria-label={m.role === 'moderator' ? 'Снять модератора' : 'Назначить модератором'}
                class="h-6 w-6 rounded-[5px] bg-white/[0.06] hover:bg-white/[0.11] text-white/55 hover:text-white flex items-center justify-center transition-colors cursor-pointer"
              >
                <Shield size={12} weight={m.role === 'moderator' ? 'fill' : 'regular'} />
              </button>
            {/if}
            {#if room?.isModerator && m.role !== 'owner' && (room?.isOwner || m.role !== 'moderator')}
              {@const confirmingBan = confirmBanPeerId === m.peerId}
              <button
                type="button"
                onclick={() => banMember(m)}
                title={confirmingBan ? 'Нажмите ещё раз для бана' : 'Забанить'}
                aria-label="Забанить участника"
                class="h-6 rounded-[5px] flex items-center justify-center gap-1 transition-colors cursor-pointer {confirmingBan
                  ? 'px-2 bg-rose-500/20 text-rose-300 text-[10.5px] font-medium'
                  : 'w-6 bg-white/[0.06] hover:bg-rose-500/15 text-white/55 hover:text-rose-300'}"
              >
                <Prohibit size={12} />
                {#if confirmingBan}
                  <span>Бан?</span>
                {/if}
              </button>
            {/if}
          </div>
        {/if}
      </div>
    {/if}
  </div>
{/snippet}

{#snippet dmShareRow(sh: ShareDTO)}
  {@const isSelected = selectedShareId === sh.shareId}
  {@const ts = shareTime(sh)}
  {@const shortDate = formatShareDate(ts)}
  {@const fullDate = formatShareFullDate(ts)}
  <button
    type="button"
    onclick={() => handleSelectShare(sh)}
    title={`${sh.title} · ${formatBytes(sh.totalBytes)}${fullDate ? ` · ${fullDate}` : ''}`}
    class="w-full px-2 py-1.5 rounded-[6px] text-left transition-colors duration-150 cursor-pointer group {isSelected
      ? 'bg-accent/12 text-white'
      : 'hover:bg-white/[0.05]'}"
  >
    <div class="flex items-center gap-2 min-w-0">
      <CategoryIcon
        category={sh.category}
        steamAppId={sh.steamAppId}
        size={13}
        weight={isSelected ? 'fill' : 'regular'}
        class="flex-shrink-0 {isSelected ? 'text-accent' : 'text-accent/80 group-hover:text-accent'}"
      />
      <span
        class="text-[12.5px] font-medium truncate flex-1 transition-colors {isSelected
          ? 'text-white'
          : 'text-white/85 group-hover:text-accent'}"
      >
        {sh.title}
      </span>
      <span
        class="text-[10.5px] font-mono tabular-nums flex-shrink-0 {dmSortBy === 'size'
          ? 'text-white/75'
          : 'text-white/45'}"
      >
        {formatBytes(sh.totalBytes)}
      </span>
      <CaretRight
        size={10}
        weight="bold"
        class="flex-shrink-0 text-white/40 opacity-0 group-hover:opacity-60 transition-opacity"
      />
    </div>
    {#if shortDate || sh.version || sh.fileCount > 0}
      <div class="pl-[21px] mt-0.5 flex items-center gap-1.5 text-[10.5px] text-white/35 min-w-0">
        {#if shortDate}
          <span class="flex-shrink-0 {dmSortBy === 'date' ? 'text-white/65' : ''}">{shortDate}</span>
        {/if}
        {#if sh.version}
          {#if shortDate}<span class="text-white/20">·</span>{/if}
          <span class="font-mono truncate">{sh.version}</span>
        {:else if sh.fileCount > 0}
          {#if shortDate}<span class="text-white/20">·</span>{/if}
          <span class="font-mono tabular-nums flex-shrink-0">{sh.fileCount} ф.</span>
        {/if}
      </div>
    {/if}
  </button>
{/snippet}

<aside
  class="{mode === 'dm'
    ? 'w-[264px] lg:w-[288px]'
    : 'w-[240px] lg:w-[256px]'} flex-shrink-0 bg-canvas theme-sidebar-surface-right border-l border-white/[0.06] hidden md:flex flex-col select-none"
>
  {#if mode === 'dm' && dmPeerId}
    {@const dmColor = peerColorForTheme(dmPeerId, isLight)}
    {@const dmAvatarUrl = dmAvatarHash ? communityStore.mediaCache[dmAvatarHash] : ''}
    {@const dmOnline = dmMember ? dmMember.online !== false : false}
    {@const dmStatusLabel = dmOnline
      ? dmMember?.connType && dmMember.connType !== 'self'
        ? connFullLabel(dmMember.connType)
        : 'В сети'
      : 'Офлайн'}
    <div class="px-3.5 pt-3 pb-2.5 border-b border-white/[0.06] space-y-2 flex-shrink-0">
      <div class="flex items-center gap-2.5 min-w-0">
        <div
          class="w-9 h-9 rounded-full flex-shrink-0 relative flex items-center justify-center"
          style={dmAvatarUrl ? '' : `background-color: ${dmColor}20; color: ${dmColor}`}
        >
          {#if dmAvatarUrl}
            <img src={dmAvatarUrl} alt={dmNickname} class="w-full h-full rounded-full object-cover" />
          {:else}
            <span class="text-[11px] font-semibold">{peerInitials(dmNickname)}</span>
          {/if}
          <span
            class="absolute bottom-0 right-0 w-2.5 h-2.5 rounded-full ring-2 ring-canvas {dmOnline
              ? 'bg-accent'
              : 'bg-white/25'}"
          ></span>
        </div>
        <div class="min-w-0 flex-1">
          <div class="text-[13.5px] font-semibold text-white truncate">{dmNickname}</div>
          <div class="flex items-center gap-1.5 text-[10.5px] text-white/45 min-w-0">
            <span class="truncate">{dmStatusLabel}</span>
            <span class="text-white/20">·</span>
            <button
              type="button"
              onclick={(e) => copyPeerId(dmPeerId, e)}
              title={dmPeerId}
              class="inline-flex items-center gap-1 font-mono text-white/40 hover:text-white transition-colors cursor-pointer flex-shrink-0"
            >
              <span>{dmPeerId.slice(0, 10)}…</span>
              {#if copiedId === dmPeerId}
                <Check size={10} weight="bold" class="text-accent" />
              {:else}
                <Copy size={10} />
              {/if}
            </button>
          </div>
        </div>
      </div>

      {#if dmShares.length > 0}
        <div class="flex items-center justify-between gap-2 text-[11px] font-mono tabular-nums">
          <span class="text-white/45 truncate">
            {dmShares.length} {pluralizeRu(dmShares.length, 'раздача', 'раздачи', 'раздач')} · {formatBytes(dmTotalBytes)}
          </span>
          {#if dmSearchQuery.trim()}
            <span class="text-[10.5px] text-accent flex-shrink-0">
              {filteredDmShares.length} из {dmShares.length}
            </span>
          {/if}
        </div>
      {/if}
    </div>

    <div class="px-3 py-2 border-b border-white/[0.06] space-y-2 flex-shrink-0">
      <div class="h-7 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.06] focus-within:bg-white/[0.08] px-2 flex items-center gap-1.5 transition-colors">
        <MagnifyingGlass size={12} class="text-white/35 flex-shrink-0" />
        <input
          type="text"
          bind:value={dmSearchQuery}
          onkeydown={(e) => {
            if (e.key === 'Escape' && dmSearchQuery) {
              e.stopPropagation();
              dmSearchQuery = '';
            }
          }}
          placeholder="Поиск раздач…"
          aria-label="Поиск раздач"
          class="flex-1 min-w-0 bg-transparent text-[11.5px] text-white placeholder:text-white/30 focus:outline-none"
        />
        {#if dmSearchQuery}
          <button
            type="button"
            onclick={() => (dmSearchQuery = '')}
            aria-label="Очистить поиск"
            class="text-white/35 hover:text-white p-0.5 cursor-pointer flex-shrink-0"
          >
            <X size={11} />
          </button>
        {/if}
      </div>

      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-2.5 text-[11px] flex-shrink-0">
          <button
            type="button"
            onclick={() => setDmViewMode('all')}
            class="pb-0.5 border-b-[1.5px] transition-colors duration-150 cursor-pointer {dmViewMode === 'all'
              ? 'text-white font-medium border-accent'
              : 'text-white/35 hover:text-white/75 border-transparent'}"
          >
            Все
          </button>
          <button
            type="button"
            onclick={() => setDmViewMode('tags')}
            class="pb-0.5 border-b-[1.5px] transition-colors duration-150 cursor-pointer {dmViewMode === 'tags'
              ? 'text-white font-medium border-accent'
              : 'text-white/35 hover:text-white/75 border-transparent'}"
          >
            Теги
          </button>
        </div>

        {#if dmViewMode === 'all'}
          <div class="flex items-center gap-2 text-[10.5px] min-w-0">
            {#each [
              { id: 'name', label: 'Название' },
              { id: 'size', label: 'Размер' },
              { id: 'date', label: 'Дата' }
            ] as opt (opt.id)}
              {@const active = dmSortBy === opt.id}
              <button
                type="button"
                onclick={() => setDmSort(opt.id as DmSortBy)}
                class="transition-colors duration-150 cursor-pointer whitespace-nowrap {active
                  ? 'text-accent font-medium inline-flex items-center gap-0.5'
                  : 'text-white/35 hover:text-white/75'}"
              >
                <span>{opt.label}</span>
                {#if active}
                  {#if dmSortDir === 'asc'}
                    <ArrowUp size={9} weight="bold" class="flex-shrink-0" />
                  {:else}
                    <ArrowDown size={9} weight="bold" class="flex-shrink-0" />
                  {/if}
                {/if}
              </button>
            {/each}
          </div>
        {:else if dmTagGroups.length >= 2 && !dmSearchQuery.trim()}
          <button
            type="button"
            onclick={toggleAllTags}
            class="text-[10.5px] text-white/35 hover:text-white/75 transition-colors cursor-pointer"
          >
            {allTagsExpanded ? 'Свернуть' : 'Развернуть'}
          </button>
        {/if}
      </div>
    </div>

    <div class="flex-1 min-h-0 overflow-y-auto custom-scrollbar px-2 py-2">
      {#if dmShares.length === 0}
        <div class="px-2 py-8 text-center text-[11.5px] text-white/30">
          Нет раздач
        </div>
      {:else if filteredDmShares.length === 0}
        <div class="px-2 py-8 text-center space-y-2">
          <div class="text-[11.5px] text-white/35">Нет совпадений</div>
          <button
            type="button"
            onclick={() => (dmSearchQuery = '')}
            class="h-6 px-2.5 rounded-[5px] bg-white/[0.06] hover:bg-white/[0.11] text-[11px] text-white/80 hover:text-white transition-colors cursor-pointer"
          >
            Сбросить
          </button>
        </div>
      {:else if dmViewMode === 'all'}
        <div class="space-y-0.5">
          {#each sortedDmShares as sh (sh.shareId)}
            {@render dmShareRow(sh)}
          {/each}
        </div>
      {:else}
        <div class="space-y-1">
          {#each dmTagGroups as group (group.key)}
            {@const expanded = isTagExpanded(group.key)}
            <section>
              <button
                type="button"
                onclick={() => toggleTagGroup(group.key)}
                class="w-full h-7 px-2 rounded-[5px] hover:bg-white/[0.05] flex items-center gap-1.5 text-left transition-colors cursor-pointer"
              >
                {#if expanded}
                  <CaretDown size={10} weight="bold" class="text-white/35 flex-shrink-0" />
                {:else}
                  <CaretRight size={10} weight="bold" class="text-white/35 flex-shrink-0" />
                {/if}
                <Tag
                  size={11}
                  class="flex-shrink-0 {group.untagged ? 'text-white/25' : 'text-white/45'}"
                />
                <span
                  class="text-[12px] font-medium truncate flex-1 {group.untagged
                    ? 'text-white/45'
                    : 'text-white/80'}"
                >
                  {group.label}
                </span>
                <span class="text-[10.5px] font-mono tabular-nums text-white/35 flex-shrink-0">
                  {group.shares.length}
                </span>
              </button>
              {#if expanded}
                <div class="ml-[11px] pl-2 border-l border-white/[0.06] space-y-0.5 py-0.5">
                  {#each group.shares as sh (sh.shareId)}
                    {@render dmShareRow(sh)}
                  {/each}
                </div>
              {/if}
            </section>
          {/each}
        </div>
      {/if}
    </div>

    <div class="flex-shrink-0 h-[53px] px-3.5 border-t border-white/[0.06] flex items-center gap-1.5 text-[10px] font-mono text-white/35">
      <LockSimple size={11} class="flex-shrink-0" />
      <span>E2EE · P2P</span>
    </div>
  {:else if room}
    <!-- Single Compact Header Row -->
    <div class="flex-shrink-0 px-3 py-2.5 border-b border-white/[0.06] space-y-2">
      <div class="flex items-center justify-between gap-2">
        <span class="text-[10.5px] font-medium uppercase tracking-wider text-white/40">
          Участники · {members.length}
        </span>
        <div class="flex items-center gap-1">
          {#if seedersCount > 0 || seedersOnly}
            <button
              type="button"
              onclick={() => (seedersOnly = !seedersOnly)}
              class="h-5 px-1.5 rounded-[4px] text-[10px] transition-colors cursor-pointer {seedersOnly
                ? 'bg-accent/15 text-accent font-medium'
                : 'text-white/40 hover:text-white/85 hover:bg-white/[0.05]'}"
            >
              Раздают
            </button>
          {/if}
          {#if members.length <= 10}
            <button
              type="button"
              onclick={() => {
                searchOpen = !searchOpen;
                if (!searchOpen) searchQuery = '';
              }}
              aria-label="Поиск участников"
              class="w-5 h-5 rounded-[4px] flex items-center justify-center transition-colors cursor-pointer {showSearchInput
                ? 'bg-white/[0.08] text-white'
                : 'text-white/35 hover:text-white hover:bg-white/[0.05]'}"
            >
              <MagnifyingGlass size={11} />
            </button>
          {/if}
        </div>
      </div>

      {#if showSearchInput}
        <div class="h-7 rounded-[6px] bg-white/[0.04] hover:bg-white/[0.06] focus-within:bg-white/[0.08] px-2 flex items-center gap-1.5 transition-colors">
          <MagnifyingGlass size={12} class="text-white/35 flex-shrink-0" />
          <input
            type="text"
            bind:value={searchQuery}
            onkeydown={(e) => {
              if (e.key === 'Escape' && searchQuery) {
                e.stopPropagation();
                searchQuery = '';
              }
            }}
            placeholder="Поиск…"
            aria-label="Поиск участников"
            class="flex-1 min-w-0 bg-transparent text-[11.5px] text-white placeholder:text-white/30 focus:outline-none"
          />
          {#if searchQuery}
            <button
              type="button"
              onclick={() => (searchQuery = '')}
              aria-label="Очистить поиск"
              class="text-white/35 hover:text-white p-0.5 cursor-pointer flex-shrink-0"
            >
              <X size={11} />
            </button>
          {/if}
        </div>
      {/if}
    </div>

    <!-- Clean Single-Line Members List -->
    <div class="flex-1 min-h-0 overflow-y-auto custom-scrollbar px-2 py-2 space-y-2.5">
      {#if onlineGroup.length > 0}
        <section class="space-y-0.5">
          {#if offlineGroup.length > 0}
            <div class="px-2 pb-0.5 flex items-center justify-between text-[10px] font-medium uppercase tracking-wider text-white/30">
              <span>В сети</span>
              <span class="font-mono tabular-nums">{onlineGroup.length}</span>
            </div>
          {/if}
          {#each onlineGroup as entry (entry.member.peerId)}
            {@render memberRow(entry)}
          {/each}
        </section>
      {/if}

      {#if offlineGroup.length > 0}
        <section class="space-y-0.5">
          <button
            type="button"
            onclick={() => (offlineToggled = !isOfflineCollapsed)}
            class="w-full px-2 py-0.5 flex items-center justify-between text-[10px] font-medium uppercase tracking-wider text-white/30 hover:text-white/55 transition-colors cursor-pointer"
          >
            <span class="flex items-center gap-1">
              {#if isOfflineCollapsed}
                <CaretRight size={10} weight="bold" />
              {:else}
                <CaretDown size={10} weight="bold" />
              {/if}
              <span>Не в сети</span>
            </span>
            <span class="font-mono tabular-nums">{offlineGroup.length}</span>
          </button>
          {#if !isOfflineCollapsed}
            {#each offlineGroup as entry (entry.member.peerId)}
              {@render memberRow(entry)}
            {/each}
          {/if}
        </section>
      {/if}

      {#if filteredEntries.length === 0}
        <div class="px-2 py-6 text-center text-[11.5px] text-white/30">
          {seedersOnly ? 'Никто не раздаёт' : 'Нет совпадений'}
        </div>
      {/if}
    </div>

    <!-- Minimal Bottom Activity / Catalog Strip -->
    <div class="flex-shrink-0 h-[53px] px-2.5 border-t border-white/[0.06] flex items-center">
      {#if activeUploads.length > 0 || activeRoomDownloads.length > 0 || activeIndexing.length > 0}
        <button
          type="button"
          onclick={() => onOpenRoomTab('activity')}
          class="w-full h-7 px-2 rounded-[5px] hover:bg-white/[0.06] flex items-center justify-between gap-2 text-[11px] transition-colors cursor-pointer"
        >
          <span class="flex items-center gap-1.5 min-w-0">
            <ArrowsLeftRight size={12} class="text-accent flex-shrink-0" />
            <span class="text-white/80 truncate">
              {#if activeUploads.length > 0}
                Отдача · {activeUploads.length}
              {:else if activeRoomDownloads.length > 0}
                Загрузка · {activeRoomDownloads.length}
              {:else}
                Индексация · {activeIndexing.length}
              {/if}
            </span>
          </span>
          {#if activeUploads.length > 0 && activeUploadSpeed > 0}
            <span class="font-mono text-[10px] text-accent tabular-nums flex-shrink-0">
              {formatSpeed(activeUploadSpeed)}
            </span>
          {:else if activeRoomDownloads.length > 0 && activeDownloadSpeed > 0}
            <span class="font-mono text-[10px] text-accent tabular-nums flex-shrink-0">
              {formatSpeed(activeDownloadSpeed)}
            </span>
          {/if}
        </button>
      {:else}
        <button
          type="button"
          onclick={() => onOpenRoomTab('shares')}
          class="w-full h-7 px-2 rounded-[5px] hover:bg-white/[0.06] flex items-center gap-1.5 text-[11px] text-white/50 hover:text-white transition-colors cursor-pointer"
        >
          <FolderSimple size={12} class="flex-shrink-0" />
          <span>Раздачи · {shares.length}</span>
        </button>
      {/if}
    </div>
  {/if}
</aside>
