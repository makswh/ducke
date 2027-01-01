<script lang="ts">
  import { onMount, onDestroy, untrack } from 'svelte';
  import {
    PaperPlaneRight,
    Image as ImageIcon,
    Paperclip,
    Smiley,
    ArrowBendUpLeft,
    ArrowDown,
    ChatCircleText,
    Copy,
    X,
    Check,
    Checks,
    Clock,
    FolderSimple,
    FolderOpen,
    Shield,
    Trash,
    File as FileIcon,
    FileZip,
    FileText,
    FileCode,
    DownloadSimple,
    Warning,
    Prohibit,
    Pause,
    Play,
    PencilSimple,
    PushPinSimple,
    MagnifyingGlass,
    CaretUp,
    CaretDown
  } from 'phosphor-svelte';
  import * as CommunityAPI from '../../../../bindings/gamevault/communityapi';
  import { BrowserOpenURL, OnFileDrop } from '../../wails/runtime';
  import { communityStore } from '../../stores/community.svelte';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import { themeStore } from '../../stores/theme.svelte';
  import { formatSpeedRu } from '../../utils/downloadFormatters';
  import { peerColorForTheme, peerInitials, formatBytes } from '../../utils/communityFormat';
  import { MESSAGE_PAGE_SIZE } from '../../utils/communityData';
  import { getCategoryDef } from '../../utils/communityCatalog';
  import { formatNotificationBody } from '../../utils/notifySound';
  import CategoryIcon from './CategoryIcon.svelte';
  import {
    RETRO_CATEGORY_TABS,
    RETRO_BY_CATEGORY,
    parseMessageSegments,
    isJumboStickersOnly,
    type RetroStickerCategory
  } from '../../utils/retroStickers';
  import RetroSticker from './RetroSticker.svelte';
  import ChatMentionPopover from './ChatMentionPopover.svelte';
  import ChatFileWarningModal from './ChatFileWarningModal.svelte';
  import ChatImageLightbox from './ChatImageLightbox.svelte';
  import {
    isSameDay,
    formatTime,
    formatTooltipTime,
    formatDayDivider,
    parseAtt,
    isEmojiOnly,
    splitTextWithLinks,
    splitTextWithMentions as splitMentionsHelper,
    isArchiveExt,
    isCodeOrConfigExt,
    isTextExt,
    fileEffectiveRisk as fileEffectiveRiskHelper
  } from '../../utils/chatMessageHelpers';
  import type {
    CommunityMessage,
    CommunityDM,
    ShareDTO,
    ChatFileAttachment,
    FileInspection
  } from '../../types/community';

  let {
    mode = 'room' as 'room' | 'dm',
    targetId = '',
    roomTitle = '',
    isRoomOwner = false,
    canModerate = false,
    isBlocked = false,
    searchOpen = $bindable(false),
    onUnblock = undefined as (() => void) | undefined,
    onOpenShareById = (_shareId: string) => {},
    onOpenDM = undefined as ((peerId: string) => void) | undefined
  }: {
    mode: 'room' | 'dm';
    targetId: string;
    roomTitle?: string;
    isRoomOwner?: boolean;
    canModerate?: boolean;
    isBlocked?: boolean;
    searchOpen?: boolean;
    onUnblock?: () => void;
    onOpenShareById?: (shareId: string) => void;
    onOpenDM?: (peerId: string) => void;
  } = $props();

  type EmojiTab = RetroStickerCategory | 'unicode';

  interface StreamItem {
    msgId: string;
    senderPeerId: string;
    senderName: string;
    isSelf: boolean;
    role: 'owner' | 'moderator' | 'member';
    timestamp: number;
    kind: 'text' | 'image' | 'file' | 'share_card' | 'system';
    body: string;
    replyToMsgId?: string;
    attachmentJson?: string;
    deliveryStatus?: 'pending' | 'sent' | 'delivered' | 'read';
    editedAt?: number;
  }

  const EMOJI_TABS: { id: EmojiTab; label: string }[] = [
    ...RETRO_CATEGORY_TABS,
    { id: 'unicode', label: 'Юникод' }
  ];

  const UNICODE_EMOJIS: string[] = [
    '😀', '😃', '😄', '😁', '😆', '😅', '🤣', '😂',
    '🙂', '😉', '😊', '😇', '🥰', '😍', '🤩', '😘',
    '🤔', '🫡', '😏', '🙄', '😬', '😎', '🥳', '🤯',
    '😢', '😭', '😤', '😡', '💀', '👍', '👎', '👌',
    '✌️', '🤞', '👏', '🙌', '🙏', '💪', '👀', '🎮',
    '🕹️', '🎯', '🏆', '🔥', '💥', '⚡', '🚀', '💎',
    '❤️', '💙', '💯', '✅', '❌', '⚠️', '⭐', '🦆'
  ];

  const EMOJI_ONLY_RE = /^(\p{Extended_Pictographic}(\u200D\p{Extended_Pictographic}|\uFE0F|\p{Emoji_Modifier})*\s*){1,3}$/u;
  const URL_SPLIT_RE = /(https?:\/\/[^\s<>"']+)/gi;
  const EMOJI_FONT_STYLE = "font-family: inherit, 'Segoe UI Emoji', 'Apple Color Emoji', 'Noto Color Emoji';";

  let draft = $state('');
  let replyTo = $state<{ msgId: string; sender: string; body: string } | null>(null);
  let editingMsg = $state<{ msgId: string; body: string } | null>(null);
  let searchQuery = $state('');
  let searchResults = $state<StreamItem[]>([]);
  let searchIdx = $state(0);
  let isSearching = $state(false);
  let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null;
  let searchInputEl: HTMLInputElement | null = $state(null);
  let pinsDropdownOpen = $state(false);
  let lightboxUrl = $state('');
  let listEl: HTMLElement | null = $state(null);
  let textareaEl: HTMLTextAreaElement | null = $state(null);
  let emojiWrapEl: HTMLElement | null = $state(null);
  let emojiOpen = $state(false);
  let emojiCategory = $state<EmojiTab>('all');
  let hoveredStickerId = $state<string | null>(null);
  let isSending = $state(false);
  let errorMsg = $state('');
  let pendingFile = $state<{ path: string; info: FileInspection } | null>(null);
  let pendingImage = $state<{
    previewUrl: string;
    dataUrl?: string;
    filePath?: string;
    name: string;
    size: number;
    sendAsFile: boolean;
  } | null>(null);
  let isInspectingFile = $state(false);
  let isDragOver = $state(false);
  let dragDepth = 0;
  let warningDownloadAtt = $state<{ att: ChatFileAttachment; reason?: string } | null>(null);
  let failedEmbedCovers = $state<Record<string, boolean>>({});
  let copiedMsgId = $state<string | null>(null);
  let confirmDeleteMsgId = $state<string | null>(null);
  let highlightedMsgId = $state<string | null>(null);
  let isNearBottom = $state(true);
  let isViewingHistory = $state(false);
  let unseenCount = $state(0);
  let hasMoreHistory = $state(true);
  let isLoadingOlder = $state(false);
  let mentionOpen = $state(false);
  let mentionQuery = $state('');
  let mentionStart = $state(-1);
  let mentionIndex = $state(0);

  const draftsByKey = new Map<string, string>();
  const MAX_CHAT_IMAGE_BYTES = 10 * 1024 * 1024;
  const IMAGE_EXT_RE = /\.(png|jpe?g|webp|gif)$/i;

  let copyTimer: ReturnType<typeof setTimeout> | null = null;
  let deleteConfirmTimer: ReturnType<typeof setTimeout> | null = null;
  let highlightTimer: ReturnType<typeof setTimeout> | null = null;
  let lastTargetKey = '';
  let lastItemCount = 0;

  let isLightTheme = $derived(themeStore.resolvedTheme === 'light');
  let roomMsgs = $derived(mode === 'room' ? communityStore.roomMessages : []);
  let dmMsgs = $derived(mode === 'dm' ? communityStore.dmMessages : []);

  let streamItems = $derived.by<StreamItem[]>(() => {
    if (mode === 'room') {
      const selfId = communityStore.status.peerId;
      return roomMsgs.map((m) => ({
        msgId: m.msgId,
        senderPeerId: m.senderPeerId,
        senderName: communityStore.peerNickname(m.senderPeerId),
        isSelf: Boolean(selfId && m.senderPeerId === selfId),
        role: communityStore.peerRole(m.senderPeerId),
        timestamp: m.timestamp,
        kind: m.kind,
        body: m.body,
        replyToMsgId: m.replyToMsgId,
        attachmentJson: m.attachmentJson,
        editedAt: m.editedAt
      }));
    }
    const selfId = communityStore.status.peerId || 'self';
    const selfNick = communityStore.status.nickname || 'Вы';
    const peerNick = communityStore.peerNickname(targetId);
    return dmMsgs.map((m) => {
      const isOut = m.direction === 'out';
      return {
        msgId: m.msgId,
        senderPeerId: isOut ? selfId : targetId,
        senderName: isOut ? selfNick : peerNick,
        isSelf: isOut,
        role: 'member',
        timestamp: m.timestamp,
        kind: m.kind,
        body: m.body,
        replyToMsgId: m.replyToMsgId,
        attachmentJson: m.attachmentJson,
        deliveryStatus: m.deliveryStatus,
        editedAt: m.editedAt
      };
    });
  });

  // Reset per-conversation view state on chat switch (with per-chat drafts)
  $effect(() => {
    const key = `${mode}:${targetId}`;
    if (key !== lastTargetKey) {
      const prevKey = lastTargetKey;
      untrack(() => {
        if (prevKey && !editingMsg) {
          if (draft.trim()) {
            draftsByKey.set(prevKey, draft);
          } else {
            draftsByKey.delete(prevKey);
          }
        }
        draft = draftsByKey.get(key) ?? '';
      });
      lastTargetKey = key;
      lastItemCount = 0;
      replyTo = null;
      editingMsg = null;
      searchQuery = '';
      searchResults = [];
      pinsDropdownOpen = false;
      pendingFile = null;
      pendingImage = null;
      warningDownloadAtt = null;
      errorMsg = '';
      emojiOpen = false;
      mentionOpen = false;
      mentionQuery = '';
      mentionStart = -1;
      isNearBottom = true;
      isViewingHistory = false;
      unseenCount = 0;
      hasMoreHistory = true;
      highlightedMsgId = null;
      queueMicrotask(() => {
        if (listEl) listEl.scrollTop = listEl.scrollHeight;
      });
    }
  });

  // Smart scroll: stick to bottom only when user is already near bottom
  $effect(() => {
    const len = streamItems.length;
    if (len === 0) {
      lastItemCount = 0;
      return;
    }
    if (len > lastItemCount && !isLoadingOlder) {
      const delta = len - lastItemCount;
      const shouldStick = lastItemCount === 0 || isNearBottom;
      if (shouldStick) {
        unseenCount = 0;
        queueMicrotask(() => {
          if (listEl) listEl.scrollTop = listEl.scrollHeight;
        });
      } else {
        unseenCount += delta;
      }
    }
    lastItemCount = len;
  });

  // Auto-resize composer textarea
  function syncTextareaHeight() {
    if (!textareaEl) return;
    textareaEl.style.height = 'auto';
    textareaEl.style.height = `${Math.min(136, Math.max(32, textareaEl.scrollHeight))}px`;
  }

  $effect(() => {
    void draft;
    queueMicrotask(syncTextareaHeight);
  });

  function handleScroll() {
    if (!listEl) return;
    const dist = listEl.scrollHeight - listEl.scrollTop - listEl.clientHeight;
    const near = dist < 96;
    isNearBottom = near;
    if (near && unseenCount > 0) unseenCount = 0;
  }

  async function scrollToBottom() {
    if (isViewingHistory && targetId) {
      try {
        if (mode === 'room') {
          const fresh = await CommunityAPI.GetRoomMessages(targetId, 0, MESSAGE_PAGE_SIZE);
          if (Array.isArray(fresh)) communityStore.roomMessages = fresh as CommunityMessage[];
        } else {
          const fresh = await CommunityAPI.GetDMMessages(targetId, 0, MESSAGE_PAGE_SIZE);
          if (Array.isArray(fresh)) communityStore.dmMessages = fresh as CommunityDM[];
        }
      } catch {}
      isViewingHistory = false;
      unseenCount = 0;
      isNearBottom = true;
      queueMicrotask(() => {
        if (listEl) listEl.scrollTop = listEl.scrollHeight;
      });
      return;
    }
    if (!listEl) return;
    listEl.scrollTo({ top: listEl.scrollHeight, behavior: 'smooth' });
    unseenCount = 0;
    isNearBottom = true;
  }

  async function jumpToMessage(msgId: string, targetTs?: number) {
    if (!msgId) return;
    if (listEl) {
      const escaped = typeof CSS !== 'undefined' && CSS.escape ? CSS.escape(msgId) : msgId;
      const el = listEl.querySelector(`[data-msg-id="${escaped}"]`) as HTMLElement | null;
      if (el) {
        el.scrollIntoView({ behavior: 'smooth', block: 'center' });
        highlightedMsgId = msgId;
        if (highlightTimer) clearTimeout(highlightTimer);
        highlightTimer = setTimeout(() => {
          if (highlightedMsgId === msgId) highlightedMsgId = null;
        }, 1800);
        return;
      }
    }
    if (targetTs && targetTs > 0 && targetId) {
      try {
        if (mode === 'room') {
          const ctxMsgs = await CommunityAPI.GetRoomMessagesAround(targetId, targetTs);
          if (Array.isArray(ctxMsgs) && ctxMsgs.length > 0) {
            communityStore.roomMessages = ctxMsgs as CommunityMessage[];
          }
        } else {
          const ctxMsgs = await CommunityAPI.GetDMMessagesAround(targetId, targetTs);
          if (Array.isArray(ctxMsgs) && ctxMsgs.length > 0) {
            communityStore.dmMessages = ctxMsgs as CommunityDM[];
          }
        }
        isNearBottom = false;
        isViewingHistory = true;
        queueMicrotask(() => {
          setTimeout(() => {
            if (!listEl) return;
            const escaped = typeof CSS !== 'undefined' && CSS.escape ? CSS.escape(msgId) : msgId;
            const el = listEl.querySelector(`[data-msg-id="${escaped}"]`) as HTMLElement | null;
            if (el) {
              el.scrollIntoView({ behavior: 'smooth', block: 'center' });
              highlightedMsgId = msgId;
              if (highlightTimer) clearTimeout(highlightTimer);
              highlightTimer = setTimeout(() => {
                if (highlightedMsgId === msgId) highlightedMsgId = null;
              }, 1800);
            }
          }, 40);
        });
      } catch {}
    }
  }

  function scheduleSearch(q: string) {
    searchQuery = q;
    if (searchDebounceTimer) clearTimeout(searchDebounceTimer);
    const trimmed = q.trim();
    if (!trimmed || !targetId) {
      searchResults = [];
      searchIdx = 0;
      return;
    }
    searchDebounceTimer = setTimeout(() => {
      void runSearch(trimmed);
    }, 200);
  }

  async function runSearch(q: string) {
    isSearching = true;
    try {
      if (mode === 'room') {
        const rows = (await CommunityAPI.SearchRoomMessages(targetId, q, 50)) as CommunityMessage[];
        searchResults = (Array.isArray(rows) ? rows : []).map((m) => ({
          msgId: m.msgId,
          senderPeerId: m.senderPeerId,
          senderName: communityStore.peerNickname(m.senderPeerId),
          isSelf: m.senderPeerId === communityStore.status.peerId,
          role: communityStore.peerRole(m.senderPeerId),
          timestamp: m.timestamp,
          kind: m.kind,
          body: m.body,
          replyToMsgId: m.replyToMsgId,
          attachmentJson: m.attachmentJson,
          editedAt: m.editedAt
        }));
      } else {
        const rows = (await CommunityAPI.SearchDMMessages(targetId, q, 50)) as CommunityDM[];
        const selfId = communityStore.status.peerId || 'self';
        const selfNick = communityStore.status.nickname || 'Вы';
        const peerNick = communityStore.peerNickname(targetId);
        searchResults = (Array.isArray(rows) ? rows : []).map((m) => ({
          msgId: m.msgId,
          senderPeerId: m.direction === 'out' ? selfId : targetId,
          senderName: m.direction === 'out' ? selfNick : peerNick,
          isSelf: m.direction === 'out',
          role: 'member',
          timestamp: m.timestamp,
          kind: m.kind,
          body: m.body,
          replyToMsgId: m.replyToMsgId,
          attachmentJson: m.attachmentJson,
          deliveryStatus: m.deliveryStatus,
          editedAt: m.editedAt
        }));
      }
      searchIdx = 0;
    } catch {
      searchResults = [];
    } finally {
      isSearching = false;
    }
  }

  function stepSearchResult(delta: number) {
    if (searchResults.length === 0) return;
    searchIdx = (searchIdx + delta + searchResults.length) % searchResults.length;
    const hit = searchResults[searchIdx];
    if (hit) void jumpToMessage(hit.msgId, hit.timestamp);
  }

  function canEditMessage(item: StreamItem): boolean {
    if (!item.isSelf || item.kind === 'system' || item.kind === 'share_card') return false;
    return true;
  }

  function startEditMessage(item: StreamItem) {
    replyTo = null;
    pendingFile = null;
    editingMsg = { msgId: item.msgId, body: item.body || '' };
    draft = item.body || '';
    queueMicrotask(() => {
      if (textareaEl) {
        textareaEl.focus();
        textareaEl.setSelectionRange(draft.length, draft.length);
      }
    });
  }

  function cancelEdit() {
    editingMsg = null;
    draft = '';
  }

  function isMessagePinned(msgId: string): boolean {
    return communityStore.pinnedMessages.some((p) => p.msgId === msgId);
  }

  async function togglePinMessage(item: StreamItem) {
    if (mode !== 'room' || !targetId) return;
    try {
      const next = !isMessagePinned(item.msgId);
      await CommunityAPI.SetRoomMessagePinned(targetId, item.msgId, next);
      await communityStore.refreshPinnedMessages(targetId);
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    }
  }

  $effect(() => {
    if (searchOpen) {
      queueMicrotask(() => searchInputEl?.focus());
    }
  });

  async function loadOlder() {
    if (isLoadingOlder || !hasMoreHistory || !targetId || !listEl) return;
    isLoadingOlder = true;
    const prevHeight = listEl.scrollHeight;
    const prevTop = listEl.scrollTop;
    try {
      const more =
        mode === 'room'
          ? await communityStore.loadOlderRoomMessages(targetId)
          : await communityStore.loadOlderDMMessages(targetId);
      hasMoreHistory = more;
      queueMicrotask(() => {
        if (listEl) {
          listEl.scrollTop = listEl.scrollHeight - prevHeight + prevTop;
        }
      });
    } finally {
      isLoadingOlder = false;
    }
  }

  function findReplyTarget(id?: string): { msgId: string; senderPeerId: string; sender: string; body: string } | null {
    if (!id) return null;
    const m = streamItems.find((x) => x.msgId === id);
    if (!m) return null;
    const preview = m.body
      ? formatNotificationBody(m.body).replace(/\s+/g, ' ').trim()
      : m.kind === 'image'
        ? 'Изображение'
        : m.kind === 'file'
          ? `Файл: ${parseAtt(m.attachmentJson)?.name || 'файл'}`
          : 'Раздача';
    return {
      msgId: m.msgId,
      senderPeerId: m.senderPeerId,
      sender: m.senderName,
      body: preview
    };
  }

  function copyMessageText(msgId: string, text: string) {
    if (!text) return;
    navigator.clipboard?.writeText(text).catch(() => {});
    copiedMsgId = msgId;
    if (copyTimer) clearTimeout(copyTimer);
    copyTimer = setTimeout(() => {
      if (copiedMsgId === msgId) copiedMsgId = null;
    }, 1200);
  }

  function canDeleteMessage(item: StreamItem): boolean {
    if (mode !== 'room' || item.kind === 'system') return false;
    if (item.isSelf || isRoomOwner) return true;
    return canModerate && item.role === 'member';
  }

  async function handleDeleteMessage(msgId: string) {
    if (!targetId) return;
    if (confirmDeleteMsgId !== msgId) {
      confirmDeleteMsgId = msgId;
      if (deleteConfirmTimer) clearTimeout(deleteConfirmTimer);
      deleteConfirmTimer = setTimeout(() => {
        if (confirmDeleteMsgId === msgId) confirmDeleteMsgId = null;
      }, 3500);
      return;
    }
    confirmDeleteMsgId = null;
    errorMsg = '';
    try {
      await CommunityAPI.DeleteRoomMessage(targetId, msgId);
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    }
  }

  function findShare(shareId?: string): ShareDTO | null {
    if (!shareId) return null;
    return (
      communityStore.roomShares.find((s) => s.shareId === shareId) ??
      communityStore.allShares.find((s) => s.shareId === shareId) ??
      null
    );
  }

  function embedCoverUrl(att: any, share: ShareDTO | null): string {
    const coverHash = share?.customCoverHash || att?.coverHash || '';
    if (coverHash && communityStore.mediaCache[coverHash]) {
      return communityStore.mediaCache[coverHash];
    }
    if (share?.steamHeaderUrl) return share.steamHeaderUrl;
    const appId = share?.steamAppId || att?.steamAppId || 0;
    if (appId > 0) return `https://cdn.akamai.steamstatic.com/steam/apps/${appId}/header.jpg`;
    return '';
  }

  function openExternalLink(url: string) {
    let parsed: URL;
    try {
      parsed = new URL(url.trim());
    } catch {
      return;
    }
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
      return;
    }
    const safeUrl = parsed.href;
    try {
      BrowserOpenURL(safeUrl);
    } catch {
      window.open(safeUrl, '_blank', 'noopener,noreferrer');
    }
  }

  function insertEmoji(emoji: string, padSpaces = false) {
    const el = textareaEl;
    if (!el) {
      draft += padSpaces && draft.length > 0 && !/\s$/.test(draft) ? ` ${emoji}` : emoji;
      return;
    }
    const start = el.selectionStart ?? draft.length;
    const end = el.selectionEnd ?? draft.length;
    const before = draft.slice(0, start);
    const after = draft.slice(end);
    const prefix = padSpaces && before.length > 0 && !/\s$/.test(before) ? ' ' : '';
    const suffix = padSpaces && after.length > 0 && !/^\s/.test(after) ? ' ' : '';
    const inserted = prefix + emoji + suffix;
    draft = before + inserted + after;
    const nextPos = start + inserted.length;
    queueMicrotask(() => {
      if (textareaEl) {
        textareaEl.focus();
        textareaEl.setSelectionRange(nextPos, nextPos);
      }
    });
  }

  function handleWindowClick(e: MouseEvent) {
    if (!emojiOpen) return;
    if (emojiWrapEl && !emojiWrapEl.contains(e.target as Node)) {
      emojiOpen = false;
    }
  }

  interface MentionCandidate {
    peerId: string;
    nickname: string;
    subtitle?: string;
    role?: 'owner' | 'moderator' | 'member';
    avatarHash?: string;
  }

  let mentionCandidates = $derived.by<MentionCandidate[]>(() => {
    if (mode !== 'room' || !mentionOpen) return [];
    const q = mentionQuery.trim().toLowerCase();
    const selfId = communityStore.status.peerId;
    const out: MentionCandidate[] = [];
    if (!q || 'все'.startsWith(q) || 'all'.startsWith(q)) {
      out.push({ peerId: '__all__', nickname: 'все', subtitle: 'Упомянуть всех участников' });
    }
    for (const m of communityStore.roomMembers) {
      if (selfId && m.peerId === selfId) continue;
      const nick = (m.nickname || '').trim();
      if (!nick) continue;
      if (!q || nick.toLowerCase().includes(q)) {
        out.push({
          peerId: m.peerId,
          nickname: nick,
          role: m.role,
          avatarHash: m.avatarHash
        });
      }
      if (out.length >= 6) break;
    }
    return out.slice(0, 6);
  });

  let knownMentionNicks = $derived.by<Set<string>>(() => {
    const set = new Set<string>(['all', 'everyone', 'все']);
    if (mode === 'room') {
      const selfNick = (communityStore.status.nickname || '').trim().toLowerCase();
      if (selfNick) set.add(selfNick);
      for (const m of communityStore.roomMembers) {
        const n = (m.nickname || '').trim().toLowerCase();
        if (n) set.add(n);
      }
    }
    return set;
  });

  function updateMentionState() {
    if (mode !== 'room' || !textareaEl) {
      mentionOpen = false;
      return;
    }
    const caret = textareaEl.selectionStart ?? draft.length;
    const before = draft.slice(0, caret);
    const match = /(?:^|[\s([,.:;!?-])@([^\s@]{0,24})$/.exec(before);
    if (!match) {
      mentionOpen = false;
      mentionQuery = '';
      mentionStart = -1;
      return;
    }
    mentionQuery = match[1] || '';
    mentionStart = caret - mentionQuery.length - 1;
    mentionIndex = 0;
    mentionOpen = true;
  }

  function applyMention(cand: MentionCandidate) {
    if (!textareaEl || mentionStart < 0) return;
    const caret = textareaEl.selectionStart ?? draft.length;
    const before = draft.slice(0, mentionStart);
    const after = draft.slice(caret);
    const inserted = `@${cand.nickname} `;
    draft = before + inserted + after;
    const nextPos = before.length + inserted.length;
    mentionOpen = false;
    mentionQuery = '';
    mentionStart = -1;
    queueMicrotask(() => {
      if (textareaEl) {
        textareaEl.focus();
        textareaEl.setSelectionRange(nextPos, nextPos);
      }
    });
  }

  function splitTextWithMentions(text: string): Array<{ kind: 'text' | 'mention' | 'self'; value: string }> {
    return splitMentionsHelper(text, mode === 'room', communityStore.status.nickname || '', knownMentionNicks);
  }

  function handleWindowPaste(e: ClipboardEvent) {
    if (!targetId || (mode === 'dm' && isBlocked)) return;
    const items = e.clipboardData?.items;
    if (!items) return;
    for (const item of items) {
      if (item.type.startsWith('image/')) {
        const blob = item.getAsFile();
        if (!blob) continue;
        if (blob.size > MAX_CHAT_IMAGE_BYTES) {
          errorMsg = 'Изображение слишком большое (макс. 10 МБ)';
          return;
        }
        e.preventDefault();
        const ext = blob.type.includes('jpeg')
          ? 'jpg'
          : blob.type.includes('webp')
            ? 'webp'
            : blob.type.includes('gif')
              ? 'gif'
              : 'png';
        const reader = new FileReader();
        reader.onload = () => {
          const dataUrl = typeof reader.result === 'string' ? reader.result : '';
          if (!dataUrl) return;
          pendingFile = null;
          editingMsg = null;
          emojiOpen = false;
          errorMsg = '';
          pendingImage = {
            previewUrl: dataUrl,
            dataUrl,
            name: `screenshot.${ext}`,
            size: blob.size,
            sendAsFile: false
          };
          queueMicrotask(() => textareaEl?.focus());
        };
        reader.readAsDataURL(blob);
        return;
      }
    }
  }

  function handleWindowKeydown(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && (e.key === 'f' || e.key === 'F' || e.key === 'а' || e.key === 'А')) {
      e.preventDefault();
      searchOpen = true;
      queueMicrotask(() => searchInputEl?.focus());
      return;
    }
    if (e.key !== 'Escape') return;
    if (warningDownloadAtt) {
      warningDownloadAtt = null;
    } else if (lightboxUrl) {
      lightboxUrl = '';
    } else if (mentionOpen) {
      mentionOpen = false;
    } else if (emojiOpen) {
      emojiOpen = false;
    } else if (editingMsg) {
      cancelEdit();
    } else if (pinsDropdownOpen) {
      pinsDropdownOpen = false;
    } else if (searchOpen) {
      searchOpen = false;
      searchQuery = '';
      searchResults = [];
    } else if (pendingImage) {
      pendingImage = null;
    } else if (pendingFile) {
      pendingFile = null;
    } else if (replyTo) {
      replyTo = null;
    }
  }

  async function inspectAndStageFile(filePath: string) {
    if (!filePath || !targetId) return;
    errorMsg = '';
    emojiOpen = false;
    isInspectingFile = true;
    try {
      const info = (await CommunityAPI.InspectChatFile(filePath)) as FileInspection;
      pendingFile = { path: filePath, info };
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      isInspectingFile = false;
    }
  }

  async function pickChatFile() {
    if (!targetId) return;
    errorMsg = '';
    emojiOpen = false;
    try {
      const path = await CommunityAPI.SelectChatFile();
      if (!path) return;
      await inspectAndStageFile(path);
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    }
  }

  function fileEffectiveRisk(att: ChatFileAttachment): { level: 'safe' | 'warning' | 'blocked'; reason: string } {
    return fileEffectiveRiskHelper(att, communityStore.chatFileStatuses);
  }

  async function initiateFileDownload(att: ChatFileAttachment) {
    if (!att?.fileId) return;
    errorMsg = '';
    const risk = fileEffectiveRisk(att);
    if (risk.level === 'blocked') {
      errorMsg = risk.reason || 'Этот тип файла заблокирован';
      return;
    }
    if (risk.level === 'warning') {
      warningDownloadAtt = { att, reason: risk.reason };
      return;
    }
    await confirmFileDownload(att.fileId);
  }

  async function confirmFileDownload(fileId: string) {
    warningDownloadAtt = null;
    errorMsg = '';
    try {
      const dlId = await CommunityAPI.StartChatFileDownload(fileId);
      if (dlId) {
        await downloadsStore.refresh();
      }
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    }
  }

  async function revealSavedFile(filePath: string) {
    if (!filePath) return;
    try {
      await CommunityAPI.RevealChatFileInFolder(filePath);
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    }
  }

  let unsubFileDrop: (() => void) | null = null;

  onMount(() => {
    try {
      unsubFileDrop = OnFileDrop((_x, _y, paths) => {
        isDragOver = false;
        dragDepth = 0;
        if (paths && paths.length > 0 && targetId) {
          const p = paths[0];
          if (IMAGE_EXT_RE.test(p)) {
            void stageImageFromPath(p, true);
          } else {
            void inspectAndStageFile(p);
          }
        }
      }, true);
    } catch {}
  });

  async function stageImageFromPath(filePath: string, fallbackToFile = false) {
    errorMsg = '';
    emojiOpen = false;
    try {
      const preview = await CommunityAPI.InspectChatImageFile(filePath);
      if (preview?.dataUrl) {
        pendingFile = null;
        editingMsg = null;
        pendingImage = {
          previewUrl: preview.dataUrl,
          filePath,
          name: preview.name,
          size: preview.size,
          sendAsFile: false
        };
        queueMicrotask(() => textareaEl?.focus());
        return;
      }
    } catch (e: any) {
      if (fallbackToFile) {
        await inspectAndStageFile(filePath);
        return;
      }
      errorMsg = e?.message || String(e);
    }
  }

  onDestroy(() => {
    if (unsubFileDrop) {
      unsubFileDrop();
      unsubFileDrop = null;
    }
  });

  async function send() {
    if (!targetId || isSending) return;
    if (editingMsg) {
      const nextBody = draft.trim();
      if (!nextBody) return;
      isSending = true;
      errorMsg = '';
      try {
        if (mode === 'room') {
          await CommunityAPI.EditRoomMessage(targetId, editingMsg.msgId, nextBody);
        } else {
          await CommunityAPI.EditDirectMessage(targetId, editingMsg.msgId, nextBody);
        }
        editingMsg = null;
        draft = '';
      } catch (e: any) {
        errorMsg = e?.message || String(e);
      } finally {
        isSending = false;
      }
      return;
    }
    if (pendingImage) {
      isSending = true;
      errorMsg = '';
      emojiOpen = false;
      mentionOpen = false;
      const img = pendingImage;
      const caption = draft.trim();
      const replyId = replyTo?.msgId || '';
      const key = `${mode}:${targetId}`;
      try {
        if (img.sendAsFile && img.filePath) {
          if (mode === 'room') {
            await CommunityAPI.SendRoomFile(targetId, img.filePath, caption, replyId);
          } else {
            await CommunityAPI.SendDirectFile(targetId, img.filePath, caption, replyId);
          }
        } else if (img.filePath) {
          if (mode === 'room') {
            await CommunityAPI.SendRoomImageWithReply(targetId, img.filePath, caption, replyId);
          } else {
            await CommunityAPI.SendDirectImageWithReply(targetId, img.filePath, caption, replyId);
          }
        } else if (img.dataUrl) {
          if (mode === 'room') {
            await CommunityAPI.SendRoomImageDataURL(targetId, img.dataUrl, img.name, caption, replyId);
          } else {
            await CommunityAPI.SendDirectImageDataURL(targetId, img.dataUrl, img.name, caption, replyId);
          }
        }
        pendingImage = null;
        draft = '';
        draftsByKey.delete(key);
        replyTo = null;
        isNearBottom = true;
        isViewingHistory = false;
        if (mode === 'room') communityStore.unreadBoundaryMsgId = null;
        queueMicrotask(() => {
          if (listEl) listEl.scrollTop = listEl.scrollHeight;
        });
      } catch (e: any) {
        errorMsg = e?.message || String(e);
      } finally {
        isSending = false;
        communityStore.chatFileIndexing = null;
      }
      return;
    }
    if (pendingFile) {
      if (!pendingFile.info.canSend || pendingFile.info.riskLevel === 'blocked') {
        errorMsg = pendingFile.info.riskReason || 'Файл заблокирован';
        return;
      }
      isSending = true;
      errorMsg = '';
      emojiOpen = false;
      const filePath = pendingFile.path;
      const caption = draft.trim();
      const replyId = replyTo?.msgId || '';
      try {
        if (mode === 'room') {
          await CommunityAPI.SendRoomFile(targetId, filePath, caption, replyId);
        } else {
          await CommunityAPI.SendDirectFile(targetId, filePath, caption, replyId);
        }
        pendingFile = null;
        draft = '';
        replyTo = null;
        isNearBottom = true;
        queueMicrotask(() => {
          if (listEl) listEl.scrollTop = listEl.scrollHeight;
        });
      } catch (e: any) {
        errorMsg = e?.message || String(e);
      } finally {
        isSending = false;
        communityStore.chatFileIndexing = null;
      }
      return;
    }

    const text = draft.trim();
    if (!text) return;
    isSending = true;
    errorMsg = '';
    emojiOpen = false;
    try {
      if (mode === 'room') {
        await CommunityAPI.SendRoomMessage(targetId, text, replyTo?.msgId || '');
      } else {
        await CommunityAPI.SendDirectMessage(targetId, text, replyTo?.msgId || '');
      }
      draft = '';
      draftsByKey.delete(`${mode}:${targetId}`);
      replyTo = null;
      isNearBottom = true;
      isViewingHistory = false;
      if (mode === 'room') communityStore.unreadBoundaryMsgId = null;
      queueMicrotask(() => {
        if (listEl) listEl.scrollTop = listEl.scrollHeight;
      });
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    } finally {
      isSending = false;
    }
  }

  async function pickAndSendImage() {
    if (!targetId) return;
    errorMsg = '';
    emojiOpen = false;
    try {
      const path = await CommunityAPI.SelectImageFile();
      if (!path) return;
      await stageImageFromPath(path, false);
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    }
  }

  async function openImage(hash: string) {
    const url = await communityStore.loadMedia(hash, mode, targetId);
    if (url) lightboxUrl = url;
  }

  // Lazy-load media, avatars & chat file statuses referenced in current stream
  $effect(() => {
    const items = streamItems;
    const curMode = mode;
    const curTarget = targetId;
    untrack(() => {
      const seenAvatars = new Set<string>();
      const missingFileIds: string[] = [];
      for (const m of items) {
        if (m.kind === 'image') {
          const att = parseAtt(m.attachmentJson);
          if (att?.hash && !communityStore.mediaCache[att.hash]) {
            communityStore.loadMedia(att.hash, curMode, curTarget);
          }
        } else if (m.kind === 'file') {
          const att = parseAtt(m.attachmentJson);
          if (att?.fileId && !communityStore.chatFileStatuses[att.fileId]) {
            missingFileIds.push(att.fileId);
          }
        } else if (m.kind === 'share_card') {
          const att = parseAtt(m.attachmentJson);
          const coverHash = findShare(att?.shareId)?.customCoverHash || att?.coverHash || '';
          if (coverHash && !communityStore.mediaCache[coverHash]) {
            communityStore.loadMedia(coverHash, 'room', curTarget);
          }
        }
        if (m.senderPeerId) {
          const avatarHash = communityStore.peerAvatarHash(m.senderPeerId);
          if (avatarHash && !seenAvatars.has(avatarHash) && !communityStore.mediaCache[avatarHash]) {
            seenAvatars.add(avatarHash);
            communityStore.loadMedia(avatarHash);
          }
        }
      }
      if (missingFileIds.length > 0) {
        void communityStore.refreshChatFileStatuses(missingFileIds);
      }
    });
  });
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKeydown} onpaste={handleWindowPaste} />

{#snippet richText(text: string)}
  {@const segments = parseMessageSegments(text)}
  {@const jumboStickers = isJumboStickersOnly(segments)}
  {@const jumboUnicode = !jumboStickers && segments.every((s) => s.type === 'text') && isEmojiOnly(text)}
  <div
    class="{jumboUnicode
      ? 'text-[28px] leading-[1.25] py-0.5'
      : jumboStickers
        ? 'py-0.5 leading-none'
        : 'text-[13.5px] text-white/[0.88] leading-[1.48]'} whitespace-pre-wrap break-words"
    style={EMOJI_FONT_STYLE}
  >
    {#each segments as seg}{#if seg.type === 'text'}{#each splitTextWithLinks(seg.value) as part}{#if part.isUrl}<button
              type="button"
              onclick={() => openExternalLink(part.value)}
              class="text-accent hover:underline cursor-pointer break-all text-left inline"
            >{part.value}</button>{:else}{#each splitTextWithMentions(part.value) as tok}{#if tok.kind === 'self'}<span class="bg-accent/20 text-accent px-1 font-medium">{tok.value}</span>{:else if tok.kind === 'mention'}<span class="bg-white/[0.08] text-white px-1">{tok.value}</span>{:else}{tok.value}{/if}{/each}{/if}{/each}{:else}<RetroSticker
          sticker={seg.sticker}
          className={jumboStickers ? 'w-14 h-14 mx-1 my-0.5' : 'w-7 h-7 mx-0.5 -mt-0.5'}
        />{/if}{/each}
  </div>
{/snippet}

{#snippet messageBody(item: StreamItem, att: any)}
  {#if item.kind === 'share_card' && att}
    {@const share = findShare(att.shareId)}
    {@const cover = embedCoverUrl(att, share)}
    {@const coverKey = att.shareId || item.msgId}
    {@const hasCover = Boolean(cover && !failedEmbedCovers[coverKey])}
    {@const title = share?.title || att.title || 'Раздача'}
    {@const version = share?.version || att.version || ''}
    {@const totalBytes = share?.totalBytes ?? att.totalBytes ?? 0}
    {@const fileCount = share?.fileCount ?? att.fileCount ?? 0}
    {@const seeders = share?.onlineSeeders ?? null}
    {@const shareCat = share?.category || att.category}
    {@const shareSteamId = share?.steamAppId ?? att.steamAppId ?? 0}
    {@const catDef = getCategoryDef(shareCat, shareSteamId)}
    {@const meta = [
      version || catDef.shortLabel,
      formatBytes(totalBytes),
      fileCount > 0 ? `${fileCount} ф.` : '',
      seeders !== null && seeders > 0 ? `сиды: ${seeders}` : ''
    ]
      .filter(Boolean)
      .join(' · ')}
    <button
      type="button"
      onclick={() => onOpenShareById(att.shareId)}
      class="group/embed mt-1 w-full max-w-[390px] rounded-none overflow-hidden bg-panel hover:bg-elevated transition-colors duration-150 text-left cursor-pointer block"
    >
      <div class="px-3 py-2 flex items-center gap-3">
        {#if hasCover}
          <img
            src={cover}
            alt={title}
            onerror={() => (failedEmbedCovers = { ...failedEmbedCovers, [coverKey]: true })}
            class="w-[68px] h-[38px] rounded-none {catDef.aspect === 'wide' ? 'object-cover' : 'object-contain'} bg-canvas/40 flex-shrink-0"
          />
        {:else}
          <div class="w-9 h-9 squircle bg-white/[0.04] flex items-center justify-center text-accent flex-shrink-0">
            <CategoryIcon category={shareCat} steamAppId={shareSteamId} size={17} />
          </div>
        {/if}
        <div class="min-w-0 flex-1 space-y-0.5">
          <div class="text-[13px] font-medium text-white group-hover/embed:text-accent truncate transition-colors">
            {title}
          </div>
          {#if meta}
            <div class="text-[11px] text-white/40 font-mono tabular-nums truncate">
              {meta}
            </div>
          {/if}
        </div>
      </div>
    </button>
  {:else if item.kind === 'file' && att}
    {@const fAtt = att as ChatFileAttachment}
    {@const fStatus = communityStore.chatFileStatuses[fAtt.fileId]}
    {@const fRisk = fileEffectiveRisk(fAtt)}
    {@const dl = downloadsStore.getDownloadForShare(fAtt.fileId, fAtt.manifestHash)}
    {@const dlPct = dl ? Math.min(100, Math.max(0, dl.progressPercent || 0)) : 0}
    {@const isActiveDl = dl && (dl.status === 'downloading' || dl.status === 'queued' || dl.status === 'paused')}
    {@const hasLocalFile = Boolean(fStatus?.localExists && fStatus?.localPath)}
    {#if item.body}
      {@render richText(item.body)}
    {/if}
    <div class="mt-1.5 w-full max-w-[400px] rounded-none bg-panel px-3 py-2 space-y-2">
      <div class="flex items-center gap-3 min-w-0">
        <div class="flex-shrink-0 {fRisk.level === 'blocked' ? 'text-rose-400' : fRisk.level === 'warning' ? 'text-amber-400' : 'text-accent'}">
          {#if fRisk.level === 'blocked'}
            <Prohibit size={18} />
          {:else if isArchiveExt(fAtt.name)}
            <FileZip size={18} />
          {:else if isCodeOrConfigExt(fAtt.name)}
            <FileCode size={18} />
          {:else if isTextExt(fAtt.name)}
            <FileText size={18} />
          {:else}
            <FileIcon size={18} />
          {/if}
        </div>

        <div class="min-w-0 flex-1 space-y-0.5">
          <div class="text-[13px] font-medium text-white truncate" title={fAtt.name}>
            {fAtt.name}
          </div>
          <div class="flex items-center gap-1.5 text-[11px] text-white/45 font-mono tabular-nums min-w-0">
            <span class="flex-shrink-0">{formatBytes(fAtt.size)}</span>
            {#if fRisk.level === 'blocked'}
              <span class="text-rose-400 font-sans truncate">· Заблокировано</span>
            {:else if fRisk.level === 'warning'}
              <span class="text-amber-400 font-sans flex-shrink-0">· Требует проверки</span>
            {:else if fStatus?.onlineSeeders > 0}
              <span class="text-white/40 font-sans flex-shrink-0">· сиды: {fStatus.onlineSeeders}</span>
            {/if}
          </div>
        </div>

        <div class="flex items-center gap-1 flex-shrink-0">
          {#if isActiveDl && dl}
            <button
              type="button"
              onclick={() => (dl.status === 'paused' ? downloadsStore.resume(dl.downloadId) : downloadsStore.pause(dl.downloadId))}
              title={dl.status === 'paused' ? 'Продолжить' : 'Пауза'}
              class="h-7 w-7 rounded-none bg-white/[0.06] hover:bg-white/[0.12] text-white/75 hover:text-white flex items-center justify-center transition-colors cursor-pointer"
            >
              {#if dl.status === 'paused'}
                <Play size={13} weight="fill" />
              {:else}
                <Pause size={13} weight="fill" />
              {/if}
            </button>
            <button
              type="button"
              onclick={() => downloadsStore.cancel(dl.downloadId)}
              title="Отменить"
              class="h-7 w-7 rounded-none bg-white/[0.06] hover:bg-rose-500/20 text-white/60 hover:text-rose-300 flex items-center justify-center transition-colors cursor-pointer"
            >
              <X size={13} />
            </button>
          {:else if hasLocalFile && fStatus?.localPath}
            <button
              type="button"
              onclick={() => revealSavedFile(fStatus.localPath!)}
              class="h-7 px-2.5 rounded-none bg-white/[0.06] hover:bg-white/[0.12] text-[11.5px] font-medium text-white/85 hover:text-white flex items-center gap-1.5 transition-colors cursor-pointer whitespace-nowrap"
            >
              <FolderOpen size={13} />
              <span>Показать в папке</span>
            </button>
          {:else if fRisk.level !== 'blocked'}
            <button
              type="button"
              onclick={() => initiateFileDownload(fAtt)}
              class="h-7 px-2.5 rounded-none bg-white text-canvas hover:bg-white/90 text-[11.5px] font-medium flex items-center gap-1.5 transition-colors cursor-pointer whitespace-nowrap"
            >
              <DownloadSimple size={13} weight="bold" />
              <span>Скачать</span>
            </button>
          {/if}
        </div>
      </div>

      {#if isActiveDl && dl}
        <div class="space-y-1">
          <div class="h-[3px] w-full rounded-none bg-white/[0.08] overflow-hidden">
            <div
              class="h-full transition-all duration-150 {dl.status === 'paused' ? 'bg-white/35' : 'bg-accent'}"
              style="width: {dlPct}%"
            ></div>
          </div>
          <div class="flex items-center justify-between gap-2 min-w-0 text-[10.5px] font-mono tabular-nums text-white/45">
            <span class="truncate">{dl.status === 'paused' ? 'Пауза' : dl.currentFile || 'Загрузка…'}</span>
            <span class="flex-shrink-0">
              {Math.round(dlPct)}%{dl.speedBytesPerSec > 0 && dl.status === 'downloading' ? ` · ${formatSpeedRu(dl.speedBytesPerSec)}` : ''}
            </span>
          </div>
        </div>
      {:else if dl && dl.status === 'failed'}
        <div class="text-[11px] text-rose-400 flex items-center justify-between gap-2">
          <span class="truncate">{dl.errorMessage || 'Ошибка загрузки'}</span>
          <button
            type="button"
            onclick={() => initiateFileDownload(fAtt)}
            class="text-accent hover:underline flex-shrink-0 cursor-pointer"
          >
            Повторить
          </button>
        </div>
      {/if}
    </div>
  {:else if item.kind === 'image' && att?.hash}
    {@const url = communityStore.mediaCache[att.hash]}
    {#if item.body}
      {@render richText(item.body)}
    {/if}
    {#if url}
      <button
        type="button"
        onclick={() => openImage(att.hash)}
        class="mt-1 block rounded-none overflow-hidden max-w-[360px] cursor-pointer"
      >
        <img src={url} alt={att.name || 'Фото'} class="max-h-[300px] max-w-full object-contain bg-panel" />
      </button>
    {:else}
      <div class="mt-1 inline-block px-3 py-3 rounded-none bg-white/[0.035] text-[11.5px] text-white/35">
        Загрузка…
      </div>
    {/if}
  {:else}
    {@render richText(item.body)}
  {/if}
{/snippet}

{#snippet dmStatusIcon(status?: 'pending' | 'sent' | 'delivered' | 'read')}
  {#if status === 'pending'}
    <span class="text-white/30 flex-shrink-0" title="Ожидает доставки"><Clock size={11} /></span>
  {:else if status === 'sent'}
    <span class="text-white/35 flex-shrink-0" title="Отправлено"><Check size={11} /></span>
  {:else if status === 'delivered' || status === 'read'}
    <span class="text-accent flex-shrink-0" title="Доставлено"><Checks size={11} /></span>
  {/if}
{/snippet}

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="h-full flex flex-col relative overflow-hidden"
  data-file-drop-target
  ondragenter={(e) => {
    e.preventDefault();
    dragDepth++;
    if (e.dataTransfer?.types?.includes('Files')) isDragOver = true;
  }}
  ondragover={(e) => {
    e.preventDefault();
  }}
  ondragleave={(e) => {
    e.preventDefault();
    dragDepth = Math.max(0, dragDepth - 1);
    if (dragDepth === 0) isDragOver = false;
  }}
  ondrop={(e) => {
    e.preventDefault();
    dragDepth = 0;
    isDragOver = false;
  }}
>
  {#if isDragOver}
    <div class="absolute inset-2 z-40 rounded-none border border-dashed border-accent/55 bg-canvas/95 flex flex-col items-center justify-center gap-1.5 pointer-events-none select-none">
      <Paperclip size={24} class="text-accent" />
      <span class="text-[13px] font-medium text-white">Отпустите файл, чтобы прикрепить</span>
    </div>
  {/if}
  <div class="chat-pattern-bg" aria-hidden="true"></div>

  {#if searchOpen}
    <div class="relative z-20 flex-shrink-0 border-b border-white/[0.06] bg-panel/95 px-4 py-2 space-y-1.5">
      <div class="flex items-center gap-2">
        <MagnifyingGlass size={13} class="text-white/40 flex-shrink-0" />
        <input
          bind:this={searchInputEl}
          type="text"
          value={searchQuery}
          oninput={(e) => scheduleSearch((e.currentTarget as HTMLInputElement).value)}
          onkeydown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault();
              stepSearchResult(e.shiftKey ? -1 : 1);
            }
          }}
          placeholder="Поиск по сообщениям…"
          class="flex-1 min-w-0 bg-transparent text-xs text-white placeholder:text-white/30 focus:outline-none"
        />
        {#if searchQuery.trim()}
          <span class="text-[10.5px] font-mono tabular-nums text-white/45 flex-shrink-0">
            {isSearching ? '…' : searchResults.length > 0 ? `${searchIdx + 1} / ${searchResults.length}` : '0'}
          </span>
          {#if searchResults.length > 1}
            <button
              type="button"
              onclick={() => stepSearchResult(-1)}
              aria-label="Предыдущий результат"
              class="p-1 rounded-none text-white/45 hover:text-white hover:bg-white/[0.08] cursor-pointer"
            >
              <CaretUp size={12} />
            </button>
            <button
              type="button"
              onclick={() => stepSearchResult(1)}
              aria-label="Следующий результат"
              class="p-1 rounded-none text-white/45 hover:text-white hover:bg-white/[0.08] cursor-pointer"
            >
              <CaretDown size={12} />
            </button>
          {/if}
        {/if}
        <button
          type="button"
          onclick={() => {
            searchOpen = false;
            searchQuery = '';
            searchResults = [];
          }}
          aria-label="Закрыть поиск"
          class="p-1 rounded-none text-white/45 hover:text-white hover:bg-white/[0.08] cursor-pointer"
        >
          <X size={13} />
        </button>
      </div>
      {#if searchResults.length > 0}
        <div class="max-h-40 overflow-y-auto custom-scrollbar -mx-2 px-1 space-y-0.5">
          {#each searchResults.slice(0, 12) as hit, i (hit.msgId)}
            <button
              type="button"
              onclick={() => {
                searchIdx = i;
                void jumpToMessage(hit.msgId, hit.timestamp);
              }}
              class="w-full px-2 py-1 rounded-none text-left flex items-center justify-between gap-2 text-[11.5px] transition-colors cursor-pointer {i === searchIdx
                ? 'bg-white/[0.09] text-white'
                : 'text-white/65 hover:bg-white/[0.05] hover:text-white'}"
            >
              <span class="truncate flex-1">
                <span class="font-medium text-white/85 mr-1.5">{hit.senderName}:</span>
                <span class="text-white/60">{hit.body || (hit.kind === 'image' ? '[фото]' : '[файл]')}</span>
              </span>
              <span class="text-[10px] font-mono text-white/35 tabular-nums flex-shrink-0">
                {formatTime(hit.timestamp)}
              </span>
            </button>
          {/each}
        </div>
      {/if}
    </div>
  {/if}

  {#if mode === 'room' && communityStore.pinnedMessages.length > 0}
    {@const topPin = communityStore.pinnedMessages[0]}
    <div class="relative z-10 flex-shrink-0 h-9 border-b border-white/[0.06] bg-panel/75 px-4 flex items-center justify-between gap-2">
      <button
        type="button"
        onclick={() => void jumpToMessage(topPin.msgId, topPin.timestamp)}
        class="flex-1 min-w-0 flex items-center gap-2 text-left text-[11.5px] cursor-pointer"
      >
        <PushPinSimple size={12} weight="fill" class="text-accent flex-shrink-0" />
        <span class="font-medium text-white/80 flex-shrink-0">{topPin.senderNick}:</span>
        <span class="truncate text-white/55">{topPin.body || (topPin.kind === 'image' ? '[фото]' : '[файл]')}</span>
      </button>
      <div class="flex items-center gap-1 flex-shrink-0">
        {#if communityStore.pinnedMessages.length > 1}
          <button
            type="button"
            onclick={() => (pinsDropdownOpen = !pinsDropdownOpen)}
            class="h-6 px-2 rounded-none bg-white/[0.05] hover:bg-white/[0.10] text-[10.5px] font-mono tabular-nums text-white/65 hover:text-white cursor-pointer"
          >
            {communityStore.pinnedMessages.length}
          </button>
        {/if}
        {#if isRoomOwner || canModerate}
          <button
            type="button"
            onclick={() => void CommunityAPI.SetRoomMessagePinned(targetId, topPin.msgId, false)}
            title="Открепить сообщение"
            aria-label="Открепить сообщение"
            class="p-1 rounded-none text-white/40 hover:text-white hover:bg-white/[0.08] cursor-pointer"
          >
            <X size={12} />
          </button>
        {/if}
      </div>
      {#if pinsDropdownOpen}
        <div class="absolute right-4 top-full w-80 max-w-[90%] rounded-none bg-[#14171f] border border-white/10 p-1 z-30 space-y-0.5">
          {#each communityStore.pinnedMessages as pin (pin.msgId)}
            <div class="flex items-center gap-1 px-2 py-1.5 rounded-none hover:bg-white/[0.06]">
              <button
                type="button"
                onclick={() => {
                  pinsDropdownOpen = false;
                  void jumpToMessage(pin.msgId, pin.timestamp);
                }}
                class="flex-1 min-w-0 text-left text-[11.5px] cursor-pointer"
              >
                <span class="font-medium text-white/85 mr-1">{pin.senderNick}:</span>
                <span class="text-white/55 truncate block">{pin.body || (pin.kind === 'image' ? '[фото]' : '[файл]')}</span>
              </button>
              {#if isRoomOwner || canModerate}
                <button
                  type="button"
                  onclick={() => void CommunityAPI.SetRoomMessagePinned(targetId, pin.msgId, false)}
                  aria-label="Открепить"
                  class="p-1 text-white/35 hover:text-rose-300 cursor-pointer flex-shrink-0"
                >
                  <X size={11} />
                </button>
              {/if}
            </div>
          {/each}
        </div>
      {/if}
    </div>
  {/if}

  <!-- Open, Box-Free Message Stream (unified for Room & DM) -->
  <div
    bind:this={listEl}
    onscroll={handleScroll}
    class="relative z-[1] flex-1 min-h-0 overflow-y-auto custom-scrollbar pt-4 pb-3"
  >
    {#if streamItems.length >= 80 && hasMoreHistory}
      <div class="flex justify-center pb-2">
        <button
          type="button"
          disabled={isLoadingOlder}
          onclick={loadOlder}
          class="h-6 px-3 rounded-none text-[11px] text-white/40 hover:text-white hover:bg-white/[0.05] transition-colors cursor-pointer disabled:opacity-40"
        >
          {isLoadingOlder ? 'Загрузка…' : 'Показать ранние'}
        </button>
      </div>
    {/if}

    {#if streamItems.length === 0}
      <div class="h-full flex flex-col items-center justify-center gap-2 px-6 text-[12.5px] text-white/35 text-center">
        <ChatCircleText size={24} class="text-white/15" />
        <span>{mode === 'room' ? 'Нет сообщений' : 'Начните диалог'}</span>
      </div>
    {:else}
      {#each streamItems as item, i (item.msgId)}
        {@const prev = i > 0 ? streamItems[i - 1] : null}
        {@const showDayDivider = prev ? !isSameDay(prev.timestamp, item.timestamp) : !isSameDay(item.timestamp, Date.now() / 1000)}
        {@const isGrouped = Boolean(
          prev &&
            item.kind !== 'system' &&
            prev.kind !== 'system' &&
            !item.replyToMsgId &&
            prev.senderPeerId === item.senderPeerId &&
            isSameDay(prev.timestamp, item.timestamp) &&
            item.timestamp - prev.timestamp <= 300
        )}
        {@const att = parseAtt(item.attachmentJson)}
        {@const replyTarget = findReplyTarget(item.replyToMsgId)}
        {@const color = peerColorForTheme(item.senderPeerId, isLightTheme)}
        {@const avatarHash = communityStore.peerAvatarHash(item.senderPeerId)}
        {@const avatarUrl = avatarHash ? communityStore.mediaCache[avatarHash] : ''}
        {@const canOpenDm = mode === 'room' && !item.isSelf && Boolean(onOpenDM)}
        {@const isHighlighted = highlightedMsgId === item.msgId}

        {#if showDayDivider}
          <div class="flex items-center gap-3 px-5 my-3 select-none">
            <span class="flex-1 h-px bg-white/[0.06]"></span>
            <span class="text-[10.5px] font-medium text-white/35">{formatDayDivider(item.timestamp)}</span>
            <span class="flex-1 h-px bg-white/[0.06]"></span>
          </div>
        {/if}

        {#if mode === 'room' && communityStore.unreadBoundaryMsgId === item.msgId}
          <div class="flex items-center gap-3 px-5 my-2.5 select-none">
            <span class="flex-1 h-px bg-accent/40"></span>
            <span class="text-[10px] font-medium uppercase tracking-wider text-accent">Новые сообщения</span>
            <span class="flex-1 h-px bg-accent/40"></span>
          </div>
        {/if}

        {#if item.kind === 'system'}
          <div class="px-5 py-1 text-[11.5px] text-white/40 flex items-baseline gap-2">
            <span>{item.body}</span>
            <span class="text-[10px] font-mono text-white/25 tabular-nums flex-shrink-0">{formatTime(item.timestamp)}</span>
          </div>
        {:else}
          <div
            data-msg-id={item.msgId}
            class="group relative px-5 transition-colors duration-300 {isHighlighted
              ? 'bg-accent/[0.09]'
              : 'hover:bg-white/[0.022]'} {isGrouped ? 'py-[2px]' : 'mt-3 first:mt-0 py-0.5'}"
          >
            <!-- Floating Hover Actions -->
            <div
              class="absolute right-5 {i === 0 ? 'top-0.5' : '-top-3'} opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity duration-100 z-10 flex items-center bg-elevated rounded-none p-0.5"
            >
              <button
                type="button"
                onclick={() => {
                  const preview = item.body
                    ? formatNotificationBody(item.body).replace(/\s+/g, ' ').trim()
                    : item.kind === 'image'
                      ? 'Изображение'
                      : item.kind === 'file'
                        ? `Файл: ${parseAtt(item.attachmentJson)?.name || 'файл'}`
                        : 'Раздача';
                  replyTo = {
                    msgId: item.msgId,
                    sender: item.senderName,
                    body: preview
                  };
                  textareaEl?.focus();
                }}
                title="Ответить"
                aria-label="Ответить"
                class="p-1 rounded-none text-white/50 hover:text-white hover:bg-white/[0.08] transition-colors cursor-pointer"
              >
                <ArrowBendUpLeft size={13} />
              </button>
              {#if item.body}
                <button
                  type="button"
                  onclick={() => copyMessageText(item.msgId, item.body)}
                  title="Копировать"
                  aria-label="Копировать"
                  class="p-1 rounded-none transition-colors cursor-pointer {copiedMsgId === item.msgId
                    ? 'text-accent'
                    : 'text-white/50 hover:text-white hover:bg-white/[0.08]'}"
                >
                  {#if copiedMsgId === item.msgId}
                    <Check size={13} weight="bold" />
                  {:else}
                    <Copy size={13} />
                  {/if}
                </button>
              {/if}
              {#if canEditMessage(item)}
                <button
                  type="button"
                  onclick={() => startEditMessage(item)}
                  title="Редактировать"
                  aria-label="Редактировать"
                  class="p-1 rounded-none text-white/50 hover:text-white hover:bg-white/[0.08] transition-colors cursor-pointer"
                >
                  <PencilSimple size={13} />
                </button>
              {/if}
              {#if mode === 'room' && (isRoomOwner || canModerate)}
                {@const pinnedNow = isMessagePinned(item.msgId)}
                <button
                  type="button"
                  onclick={() => void togglePinMessage(item)}
                  title={pinnedNow ? 'Открепить сообщение' : 'Закрепить сообщение'}
                  aria-label={pinnedNow ? 'Открепить сообщение' : 'Закрепить сообщение'}
                  class="p-1 rounded-none transition-colors cursor-pointer {pinnedNow
                    ? 'text-accent hover:bg-white/[0.08]'
                    : 'text-white/50 hover:text-white hover:bg-white/[0.08]'}"
                >
                  <PushPinSimple size={13} weight={pinnedNow ? 'fill' : 'regular'} />
                </button>
              {/if}
              {#if canDeleteMessage(item)}
                {@const confirmingDel = confirmDeleteMsgId === item.msgId}
                <button
                  type="button"
                  onclick={() => handleDeleteMessage(item.msgId)}
                  title={confirmingDel ? 'Нажмите ещё раз для удаления' : 'Удалить сообщение'}
                  aria-label="Удалить сообщение"
                  class="p-1 rounded-none flex items-center gap-1 transition-colors cursor-pointer {confirmingDel
                    ? 'bg-rose-500/20 text-rose-300 px-1.5 text-[10.5px]'
                    : 'text-white/50 hover:text-rose-300 hover:bg-rose-500/15'}"
                >
                  <Trash size={13} />
                  {#if confirmingDel}
                    <span>Удалить?</span>
                  {/if}
                </button>
              {/if}
            </div>

            {#if replyTarget}
              <button
                type="button"
                onclick={() => jumpToMessage(replyTarget.msgId)}
                class="flex items-center gap-1.5 mb-1 ml-[44px] text-[11.5px] text-white/45 hover:text-white/75 min-w-0 max-w-[80%] text-left transition-colors cursor-pointer"
              >
                <ArrowBendUpLeft size={11} class="text-accent/70 flex-shrink-0" />
                <span class="font-medium flex-shrink-0" style="color: {peerColorForTheme(replyTarget.senderPeerId, isLightTheme)}">
                  {replyTarget.sender}
                </span>
                <span class="truncate">{replyTarget.body}</span>
              </button>
            {/if}

            {#if !isGrouped}
              <div class="flex items-start gap-3">
                {#if canOpenDm}
                  <button
                    type="button"
                    onclick={() => onOpenDM?.(item.senderPeerId)}
                    title="Написать {item.senderName}"
                    class="w-8 h-8 squircle flex-shrink-0 mt-0.5 overflow-hidden flex items-center justify-center select-none cursor-pointer transition-opacity hover:opacity-85"
                    style={avatarUrl ? '' : `background-color: ${color}20; color: ${color}`}
                  >
                    {#if avatarUrl}
                      <img src={avatarUrl} alt={item.senderName} class="w-full h-full object-cover" />
                    {:else}
                      <span class="text-[11px] font-semibold">{peerInitials(item.senderName)}</span>
                    {/if}
                  </button>
                {:else}
                  <div
                    class="w-8 h-8 squircle flex-shrink-0 mt-0.5 overflow-hidden flex items-center justify-center select-none"
                    style={avatarUrl ? '' : `background-color: ${color}20; color: ${color}`}
                  >
                    {#if avatarUrl}
                      <img src={avatarUrl} alt={item.senderName} class="w-full h-full object-cover" />
                    {:else}
                      <span class="text-[11px] font-semibold">{peerInitials(item.senderName)}</span>
                    {/if}
                  </div>
                {/if}

                <div class="flex-1 min-w-0">
                  <div class="flex items-center gap-1.5 leading-tight">
                    {#if canOpenDm}
                      <button
                        type="button"
                        onclick={() => onOpenDM?.(item.senderPeerId)}
                        class="text-[13px] font-semibold leading-snug hover:underline cursor-pointer"
                        style="color: {color}"
                      >
                        {item.senderName}
                      </button>
                    {:else}
                      <span class="text-[13px] font-semibold leading-snug" style="color: {color}">
                        {item.senderName}
                      </span>
                    {/if}

                    {#if item.role === 'owner' || item.role === 'moderator'}
                      <span
                        class="text-white/35 flex-shrink-0"
                        title={item.role === 'owner' ? 'Владелец' : 'Модератор'}
                      >
                        <Shield size={11} weight={item.role === 'owner' ? 'fill' : 'regular'} />
                      </span>
                    {/if}

                    <span
                      class="text-[10.5px] font-mono text-white/30 tabular-nums"
                      title={formatTooltipTime(item.timestamp)}
                    >
                      {formatTime(item.timestamp)}
                    </span>
                    {#if item.editedAt && item.editedAt > 0}
                      <span class="text-[10px] text-white/30">изм.</span>
                    {/if}

                    {#if mode === 'dm' && item.isSelf}
                      {@render dmStatusIcon(item.deliveryStatus)}
                    {/if}
                  </div>
                  <div class="mt-0.5">
                    {@render messageBody(item, att)}
                  </div>
                </div>
              </div>
            {:else}
              <div class="flex items-start gap-3">
                <div class="w-8 flex-shrink-0 flex justify-end pt-[3px] select-none">
                  <span class="opacity-0 group-hover:opacity-100 text-[10px] font-mono tabular-nums text-white/30">
                    {formatTime(item.timestamp)}
                  </span>
                </div>
                <div class="flex-1 min-w-0 flex items-start gap-2">
                  <div class="flex-1 min-w-0">
                    {@render messageBody(item, att)}
                  </div>
                  {#if mode === 'dm' && item.isSelf && item.deliveryStatus === 'pending'}
                    <div class="pt-1 flex-shrink-0">
                      {@render dmStatusIcon(item.deliveryStatus)}
                    </div>
                  {/if}
                </div>
              </div>
            {/if}
          </div>
        {/if}
      {/each}
    {/if}
  </div>

  <!-- Floating Jump-to-Bottom Button -->
  {#if (!isNearBottom || isViewingHistory) && streamItems.length > 0}
    <button
      type="button"
      onclick={() => void scrollToBottom()}
      aria-label="Вниз к последним сообщениям"
      class="absolute right-5 bottom-[72px] z-20 h-8 px-2.5 rounded-none bg-elevated text-white/75 hover:text-white flex items-center gap-1.5 transition-colors cursor-pointer"
    >
      <ArrowDown size={13} weight="bold" />
      {#if isViewingHistory}
        <span class="text-[11px] font-medium">К последним</span>
      {:else if unseenCount > 0}
        <span class="text-[10.5px] font-mono font-semibold text-accent tabular-nums">
          {unseenCount > 99 ? '99+' : unseenCount}
        </span>
      {/if}
    </button>
  {/if}

  {#if errorMsg}
    <div class="relative z-[1] mx-5 mb-2 px-3 py-1.5 rounded-none bg-rose-500/10 text-[11.5px] text-rose-300 flex items-center justify-between gap-2">
      <span class="truncate">{errorMsg}</span>
      <button type="button" onclick={() => (errorMsg = '')} class="text-rose-300/70 hover:text-rose-300 cursor-pointer">
        <X size={12} />
      </button>
    </div>
  {/if}

  <!-- Clean Composer -->
  <div bind:this={emojiWrapEl} class="relative z-10 bg-canvas flex-shrink-0 border-t border-white/[0.06]">
    {#if emojiOpen}
      <div
        class="absolute left-5 bottom-full mb-2 z-30 w-[356px] rounded-none bg-elevated p-2 select-none"
        role="dialog"
        aria-label="Стикеры и эмодзи"
      >
        <div class="flex items-center gap-1 pb-2 mb-2 border-b border-white/[0.06] overflow-x-auto no-scrollbar">
          {#each EMOJI_TABS as tab (tab.id)}
            <button
              type="button"
              onclick={() => (emojiCategory = tab.id)}
              class="px-2 py-1 rounded-none text-[11px] font-medium whitespace-nowrap transition-colors duration-100 cursor-pointer {emojiCategory === tab.id
                ? 'bg-white/[0.09] text-white'
                : 'text-white/45 hover:text-white/80'}"
            >
              {tab.label}
            </button>
          {/each}
        </div>
        {#if emojiCategory === 'unicode'}
          <div class="grid grid-cols-8 gap-0.5 max-h-[248px] overflow-y-auto custom-scrollbar">
            {#each UNICODE_EMOJIS as emoji}
              <button
                type="button"
                onclick={() => insertEmoji(emoji, false)}
                class="h-8 w-8 rounded-none hover:bg-white/[0.08] text-[18px] flex items-center justify-center transition-colors duration-100 cursor-pointer"
                style={EMOJI_FONT_STYLE}
              >
                {emoji}
              </button>
            {/each}
          </div>
        {:else}
          <div class="grid grid-cols-6 gap-1 max-h-[248px] overflow-y-auto custom-scrollbar">
            {#each RETRO_BY_CATEGORY[emojiCategory] as item (item.id)}
              <button
                type="button"
                onclick={() => insertEmoji(item.code, true)}
                onmouseenter={() => (hoveredStickerId = item.id)}
                onmouseleave={() => {
                  if (hoveredStickerId === item.id) hoveredStickerId = null;
                }}
                onfocus={() => (hoveredStickerId = item.id)}
                onblur={() => {
                  if (hoveredStickerId === item.id) hoveredStickerId = null;
                }}
                title="{item.label} ({item.code})"
                aria-label={item.label}
                class="h-11 rounded-none hover:bg-white/[0.08] flex items-center justify-center transition-colors duration-100 cursor-pointer"
              >
                <RetroSticker
                  sticker={item}
                  className="w-9 h-9"
                  animate={hoveredStickerId === item.id}
                />
              </button>
            {/each}
          </div>
        {/if}
      </div>
    {/if}

    {#if editingMsg}
      <div class="px-5 pt-2 flex items-center justify-between gap-2 text-[11.5px] text-white/60">
        <div class="flex items-center gap-1.5 min-w-0">
          <PencilSimple size={11} class="text-accent flex-shrink-0" />
          <span class="text-white/85 font-medium flex-shrink-0">Редактирование</span>
          <span class="truncate text-white/40">{editingMsg.body}</span>
        </div>
        <button
          type="button"
          onclick={cancelEdit}
          aria-label="Отменить редактирование"
          class="text-white/40 hover:text-white p-0.5 transition-colors cursor-pointer flex-shrink-0"
        >
          <X size={13} />
        </button>
      </div>
    {:else if replyTo}
      <div class="px-5 pt-2 flex items-center justify-between gap-2 text-[11.5px] text-white/50">
        <div class="flex items-center gap-1.5 min-w-0">
          <ArrowBendUpLeft size={11} class="text-accent/70 flex-shrink-0" />
          <span class="text-white/80 font-medium flex-shrink-0">{replyTo.sender}</span>
          <span class="truncate text-white/45">{replyTo.body}</span>
        </div>
        <button
          type="button"
          onclick={() => (replyTo = null)}
          aria-label="Отменить ответ"
          class="text-white/40 hover:text-white p-0.5 transition-colors cursor-pointer flex-shrink-0"
        >
          <X size={13} />
        </button>
      </div>
    {/if}

    {#if pendingImage}
      <div class="px-5 pt-2.5 pb-1 flex items-center gap-3 min-w-0">
        <img
          src={pendingImage.previewUrl}
          alt={pendingImage.name}
          class="w-12 h-12 rounded-none object-cover bg-panel flex-shrink-0"
        />
        <div class="min-w-0 flex-1 space-y-0.5">
          <div class="text-[12.5px] font-medium text-white truncate">{pendingImage.name}</div>
          <div class="flex items-center gap-2 text-[11px] font-mono text-white/45">
            <span>{formatBytes(pendingImage.size)}</span>
            {#if pendingImage.filePath}
              <button
                type="button"
                onclick={() => pendingImage && (pendingImage = { ...pendingImage, sendAsFile: !pendingImage.sendAsFile })}
                class="font-sans px-1.5 py-0.5 rounded-none transition-colors cursor-pointer {pendingImage.sendAsFile
                  ? 'bg-accent/20 text-accent'
                  : 'bg-white/[0.06] text-white/60 hover:text-white'}"
              >
                {pendingImage.sendAsFile ? 'Как файл (без сжатия)' : 'Как фото'}
              </button>
            {/if}
          </div>
        </div>
        <button
          type="button"
          onclick={() => (pendingImage = null)}
          aria-label="Убрать изображение"
          class="text-white/45 hover:text-white p-0.5 cursor-pointer flex-shrink-0"
        >
          <X size={13} />
        </button>
      </div>
    {:else if pendingFile || isInspectingFile}
      <div class="px-5 pt-2.5 pb-1">
        {#if isInspectingFile}
          <div class="py-0.5 text-[12px] text-white/55">
            Проверка файла…
          </div>
        {:else if pendingFile}
          {@const p = pendingFile.info}
          <div class="py-0.5 space-y-1">
            <div class="flex items-center justify-between gap-2.5 min-w-0">
              <div class="flex items-center gap-2 min-w-0">
                {#if p.riskLevel === 'blocked'}
                  <Prohibit size={15} class="text-rose-400 flex-shrink-0" />
                {:else if p.riskLevel === 'warning'}
                  <Warning size={15} class="text-amber-400 flex-shrink-0" />
                {:else}
                  <Paperclip size={15} class="text-accent flex-shrink-0" />
                {/if}
                <span class="text-[12.5px] font-medium text-white truncate">{p.safeName}</span>
                <span class="text-[11px] font-mono text-white/45 flex-shrink-0">{formatBytes(p.size)}</span>
              </div>
              <button
                type="button"
                onclick={() => (pendingFile = null)}
                aria-label="Убрать файл"
                class="text-white/45 hover:text-white p-0.5 cursor-pointer flex-shrink-0"
              >
                <X size={13} />
              </button>
            </div>
            {#if p.riskReason}
              <div class="text-[11px] {p.riskLevel === 'blocked' ? 'text-rose-400' : 'text-amber-400'}">
                {p.riskReason}
              </div>
            {/if}
            {#if isSending && communityStore.chatFileIndexing}
              {@const idx = communityStore.chatFileIndexing}
              <div class="space-y-1 pt-0.5">
                <div class="h-[3px] w-full rounded-none bg-white/[0.08] overflow-hidden">
                  <div class="h-full bg-accent transition-all duration-150" style="width: {Math.min(100, idx.percent)}%"></div>
                </div>
                <div class="text-[10.5px] font-mono text-white/45 tabular-nums">
                  Подготовка файла… {Math.round(idx.percent)}% ({formatBytes(idx.processed)} / {formatBytes(idx.total)})
                </div>
              </div>
            {/if}
          </div>
        {/if}
      </div>
    {/if}

    {#if mode === 'dm' && isBlocked}
      <div class="h-[53px] px-5 flex items-center justify-between gap-3 text-xs text-white/55">
        <div class="flex items-center gap-2 min-w-0">
          <Prohibit size={14} class="text-rose-400 flex-shrink-0" />
          <span class="truncate">Пользователь заблокирован</span>
        </div>
        {#if onUnblock}
          <button
            type="button"
            onclick={onUnblock}
            class="h-7 px-3 rounded-none bg-white/[0.08] hover:bg-white/[0.14] text-white text-[11.5px] font-medium cursor-pointer flex-shrink-0"
          >
            Разблокировать
          </button>
        {/if}
      </div>
    {:else}
    <div class="min-h-[52px] px-3.5 py-2.5 flex items-end gap-1">
      <button
        type="button"
        onclick={pickChatFile}
        title="Прикрепить файл"
        aria-label="Прикрепить файл"
        class="h-8 w-8 rounded-none hover:bg-white/[0.06] text-white/45 hover:text-white flex items-center justify-center flex-shrink-0 transition-colors cursor-pointer {pendingFile ? 'bg-white/[0.08] text-accent' : ''}"
      >
        <Paperclip size={17} />
      </button>

      <button
        type="button"
        onclick={pickAndSendImage}
        title="Изображение (до 10 МБ, или Ctrl+V)"
        aria-label="Отправить изображение"
        class="h-8 w-8 rounded-none hover:bg-white/[0.06] text-white/45 hover:text-white flex items-center justify-center flex-shrink-0 transition-colors cursor-pointer {pendingImage ? 'bg-white/[0.08] text-accent' : ''}"
      >
        <ImageIcon size={17} />
      </button>

      <button
        type="button"
        onclick={() => (emojiOpen = !emojiOpen)}
        title="Стикеры и эмодзи"
        aria-label="Открыть панель стикеров"
        class="h-8 w-8 rounded-none flex items-center justify-center flex-shrink-0 transition-colors cursor-pointer {emojiOpen
          ? 'bg-white/[0.08] text-white'
          : 'hover:bg-white/[0.06] text-white/45 hover:text-white'}"
      >
        <Smiley size={17} />
      </button>

      <div class="relative flex-1 min-w-0 flex">
        {#if mentionOpen && mentionCandidates.length > 0}
          <ChatMentionPopover
            candidates={mentionCandidates}
            activeIndex={mentionIndex}
            {isLightTheme}
            mediaCache={communityStore.mediaCache}
            onSelect={applyMention}
          />
        {/if}
        <textarea
          bind:this={textareaEl}
          bind:value={draft}
          rows="1"
          placeholder={editingMsg ? 'Измените текст сообщения…' : pendingImage ? 'Добавьте подпись…' : mode === 'room' && roomTitle ? `Написать в #${roomTitle}` : 'Сообщение…'}
          oninput={() => updateMentionState()}
          onkeydown={(e) => {
            if (mentionOpen && mentionCandidates.length > 0) {
              if (e.key === 'ArrowDown') {
                e.preventDefault();
                mentionIndex = (mentionIndex + 1) % mentionCandidates.length;
                return;
              }
              if (e.key === 'ArrowUp') {
                e.preventDefault();
                mentionIndex = (mentionIndex - 1 + mentionCandidates.length) % mentionCandidates.length;
                return;
              }
              if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey)) {
                e.preventDefault();
                applyMention(mentionCandidates[mentionIndex]);
                return;
              }
            }
            if (
              e.key === 'ArrowUp' &&
              !draft.trim() &&
              !editingMsg &&
              !pendingFile &&
              !pendingImage
            ) {
              for (let i = streamItems.length - 1; i >= 0; i--) {
                if (canEditMessage(streamItems[i])) {
                  e.preventDefault();
                  startEditMessage(streamItems[i]);
                  return;
                }
              }
            }
            if (e.key === 'Enter' && !e.shiftKey) {
              e.preventDefault();
              send();
            }
          }}
          class="flex-1 min-h-[32px] max-h-[136px] px-2 py-1.5 bg-transparent text-[13.5px] text-white placeholder:text-white/30 focus:outline-none resize-none leading-[1.4]"
          style={EMOJI_FONT_STYLE}
        ></textarea>
      </div>

      <button
        type="button"
        disabled={isSending || (!draft.trim() && !pendingImage && !(pendingFile && pendingFile.info.canSend))}
        onclick={send}
        aria-label="Отправить"
        class="h-8 w-8 rounded-none text-accent hover:bg-white/[0.06] flex items-center justify-center flex-shrink-0 disabled:text-white/20 disabled:hover:bg-transparent transition-colors cursor-pointer"
      >
        <PaperPlaneRight size={16} weight="fill" />
      </button>
    </div>
    {/if}
  </div>
</div>

{#if warningDownloadAtt}
  <ChatFileWarningModal
    att={warningDownloadAtt.att}
    reason={warningDownloadAtt.reason}
    onCancel={() => (warningDownloadAtt = null)}
    onConfirm={confirmFileDownload}
  />
{/if}

{#if lightboxUrl}
  <ChatImageLightbox url={lightboxUrl} onClose={() => (lightboxUrl = '')} />
{/if}
