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
    Play
  } from 'phosphor-svelte';
  import * as AppAPI from '../../../../bindings/gamevault/app';
  import { BrowserOpenURL, OnFileDrop } from '../../wails/runtime';
  import { communityStore } from '../../stores/community.svelte';
  import { downloadsStore } from '../../stores/downloads.svelte';
  import { themeStore } from '../../stores/theme.svelte';
  import { formatSpeedRu } from '../../utils/downloadFormatters';
  import { peerColorForTheme, peerInitials, formatBytes } from '../../utils/communityFormat';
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
    onOpenShareById = (_shareId: string) => {},
    onOpenDM = undefined as ((peerId: string) => void) | undefined
  }: {
    mode: 'room' | 'dm';
    targetId: string;
    roomTitle?: string;
    isRoomOwner?: boolean;
    canModerate?: boolean;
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
  let isInspectingFile = $state(false);
  let isDragOver = $state(false);
  let dragDepth = 0;
  let warningDownloadAtt = $state<{ att: ChatFileAttachment; reason?: string } | null>(null);
  let failedEmbedCovers = $state<Record<string, boolean>>({});
  let copiedMsgId = $state<string | null>(null);
  let confirmDeleteMsgId = $state<string | null>(null);
  let highlightedMsgId = $state<string | null>(null);
  let isNearBottom = $state(true);
  let unseenCount = $state(0);
  let hasMoreHistory = $state(true);
  let isLoadingOlder = $state(false);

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
        attachmentJson: m.attachmentJson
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
        deliveryStatus: m.deliveryStatus
      };
    });
  });

  // Reset per-conversation view state on chat switch
  $effect(() => {
    const key = `${mode}:${targetId}`;
    if (key !== lastTargetKey) {
      lastTargetKey = key;
      lastItemCount = 0;
      replyTo = null;
      pendingFile = null;
      warningDownloadAtt = null;
      errorMsg = '';
      emojiOpen = false;
      isNearBottom = true;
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

  function scrollToBottom() {
    if (!listEl) return;
    listEl.scrollTo({ top: listEl.scrollHeight, behavior: 'smooth' });
    unseenCount = 0;
    isNearBottom = true;
  }

  function jumpToMessage(msgId: string) {
    if (!listEl || !msgId) return;
    const escaped = typeof CSS !== 'undefined' && CSS.escape ? CSS.escape(msgId) : msgId;
    const el = listEl.querySelector(`[data-msg-id="${escaped}"]`) as HTMLElement | null;
    if (!el) return;
    el.scrollIntoView({ behavior: 'smooth', block: 'center' });
    highlightedMsgId = msgId;
    if (highlightTimer) clearTimeout(highlightTimer);
    highlightTimer = setTimeout(() => {
      if (highlightedMsgId === msgId) highlightedMsgId = null;
    }, 1400);
  }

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

  function isSameDay(aSec: number, bSec: number): boolean {
    if (!aSec || !bSec) return false;
    const a = new Date(aSec * 1000);
    const b = new Date(bSec * 1000);
    return (
      a.getFullYear() === b.getFullYear() &&
      a.getMonth() === b.getMonth() &&
      a.getDate() === b.getDate()
    );
  }

  function formatTime(ts: number): string {
    if (!ts) return '';
    return new Date(ts * 1000).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' });
  }

  function formatTooltipTime(ts: number): string {
    if (!ts) return '';
    const d = new Date(ts * 1000);
    return `${d.toLocaleDateString('ru-RU', { day: '2-digit', month: '2-digit', year: 'numeric' })} ${formatTime(ts)}`;
  }

  function formatDayDivider(ts: number): string {
    if (!ts) return '';
    const nowSec = Date.now() / 1000;
    if (isSameDay(ts, nowSec)) return 'Сегодня';
    if (isSameDay(ts, nowSec - 86400)) return 'Вчера';
    return new Date(ts * 1000).toLocaleDateString('ru-RU', {
      day: 'numeric',
      month: 'long',
      year: new Date(ts * 1000).getFullYear() === new Date().getFullYear() ? undefined : 'numeric'
    });
  }

  function parseAtt(jsonStr?: string): any {
    if (!jsonStr) return null;
    try {
      return JSON.parse(jsonStr);
    } catch {
      return null;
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
      await AppAPI.DeleteRoomMessage(targetId, msgId);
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

  function isEmojiOnly(text: string): boolean {
    const t = (text || '').trim();
    if (!t) return false;
    return EMOJI_ONLY_RE.test(t);
  }

  function splitTextWithLinks(text: string): Array<{ isUrl: boolean; value: string }> {
    const parts: Array<{ isUrl: boolean; value: string }> = [];
    let last = 0;
    URL_SPLIT_RE.lastIndex = 0;
    let m: RegExpExecArray | null;
    while ((m = URL_SPLIT_RE.exec(text)) !== null) {
      if (m.index > last) {
        parts.push({ isUrl: false, value: text.slice(last, m.index) });
      }
      parts.push({ isUrl: true, value: m[0] });
      last = m.index + m[0].length;
    }
    if (last < text.length) {
      parts.push({ isUrl: false, value: text.slice(last) });
    }
    return parts;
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

  function handleWindowKeydown(e: KeyboardEvent) {
    if (e.key !== 'Escape') return;
    if (warningDownloadAtt) {
      warningDownloadAtt = null;
    } else if (lightboxUrl) {
      lightboxUrl = '';
    } else if (emojiOpen) {
      emojiOpen = false;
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
      const info = (await AppAPI.InspectChatFile(filePath)) as FileInspection;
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
      const path = await AppAPI.SelectChatFile();
      if (!path) return;
      await inspectAndStageFile(path);
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    }
  }

  function isArchiveExt(name: string): boolean {
    return /\.(zip|rar|7z|tar|gz|tgz|bz2|xz|zst|iso|img|cab)$/i.test(name || '');
  }

  function isCodeOrConfigExt(name: string): boolean {
    return /\.(cfg|ini|json|xml|yaml|yml|toml|log|md|sh|py|rs|go|ts|css|html)$/i.test(name || '');
  }

  function isTextExt(name: string): boolean {
    return /\.(txt|pdf|doc|docx|xls|xlsx|csv|rtf)$/i.test(name || '');
  }

  function fileEffectiveRisk(att: ChatFileAttachment): { level: 'safe' | 'warning' | 'blocked'; reason: string } {
    const status = communityStore.chatFileStatuses[att.fileId];
    if (status?.riskLevel) {
      return { level: status.riskLevel, reason: status.riskReason || '' };
    }
    const lvl = att.riskLevel || 'safe';
    return { level: lvl, reason: '' };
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
      const dlId = await AppAPI.StartChatFileDownload(fileId);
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
      await AppAPI.RevealChatFileInFolder(filePath);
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
          void inspectAndStageFile(paths[0]);
        }
      }, true);
    } catch {}
  });

  onDestroy(() => {
    if (unsubFileDrop) {
      unsubFileDrop();
      unsubFileDrop = null;
    }
  });

  async function send() {
    if (!targetId || isSending) return;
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
          await AppAPI.SendRoomFile(targetId, filePath, caption, replyId);
        } else {
          await AppAPI.SendDirectFile(targetId, filePath, caption, replyId);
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
        await AppAPI.SendRoomMessage(targetId, text, replyTo?.msgId || '');
      } else {
        await AppAPI.SendDirectMessage(targetId, text, replyTo?.msgId || '');
      }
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
    }
  }

  async function pickAndSendImage() {
    if (!targetId) return;
    errorMsg = '';
    emojiOpen = false;
    try {
      const path = await AppAPI.SelectImageFile();
      if (!path) return;
      if (mode === 'room') {
        await AppAPI.SendRoomImage(targetId, path, draft.trim());
      } else {
        await AppAPI.SendDirectImage(targetId, path, draft.trim());
      }
      draft = '';
      isNearBottom = true;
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

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKeydown} />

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
            >{part.value}</button>{:else}{part.value}{/if}{/each}{:else}<RetroSticker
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
      class="group/embed mt-1 w-full max-w-[390px] rounded-[6px] overflow-hidden bg-panel hover:bg-elevated transition-colors duration-150 text-left cursor-pointer block"
    >
      <div class="px-3 py-2 flex items-center gap-3">
        {#if hasCover}
          <img
            src={cover}
            alt={title}
            onerror={() => (failedEmbedCovers = { ...failedEmbedCovers, [coverKey]: true })}
            class="w-[68px] h-[38px] rounded-[4px] {catDef.aspect === 'wide' ? 'object-cover' : 'object-contain'} bg-canvas/40 flex-shrink-0"
          />
        {:else}
          <div class="w-9 h-9 rounded-[5px] bg-white/[0.04] flex items-center justify-center text-accent flex-shrink-0">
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
    <div class="mt-1.5 w-full max-w-[400px] rounded-[6px] bg-panel px-3 py-2 space-y-2">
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
              class="h-7 w-7 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.12] text-white/75 hover:text-white flex items-center justify-center transition-colors cursor-pointer"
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
              class="h-7 w-7 rounded-[6px] bg-white/[0.06] hover:bg-rose-500/20 text-white/60 hover:text-rose-300 flex items-center justify-center transition-colors cursor-pointer"
            >
              <X size={13} />
            </button>
          {:else if hasLocalFile && fStatus?.localPath}
            <button
              type="button"
              onclick={() => revealSavedFile(fStatus.localPath!)}
              class="h-7 px-2.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.12] text-[11.5px] font-medium text-white/85 hover:text-white flex items-center gap-1.5 transition-colors cursor-pointer whitespace-nowrap"
            >
              <FolderOpen size={13} />
              <span>Показать в папке</span>
            </button>
          {:else if fRisk.level !== 'blocked'}
            <button
              type="button"
              onclick={() => initiateFileDownload(fAtt)}
              class="h-7 px-2.5 rounded-[6px] bg-white text-canvas hover:bg-white/90 text-[11.5px] font-medium flex items-center gap-1.5 transition-colors cursor-pointer whitespace-nowrap"
            >
              <DownloadSimple size={13} weight="bold" />
              <span>Скачать</span>
            </button>
          {/if}
        </div>
      </div>

      {#if isActiveDl && dl}
        <div class="space-y-1">
          <div class="h-[3px] w-full rounded-[2px] bg-white/[0.08] overflow-hidden">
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
        class="mt-1 block rounded-[6px] overflow-hidden max-w-[360px] cursor-pointer"
      >
        <img src={url} alt={att.name || 'Фото'} class="max-h-[300px] max-w-full object-contain bg-panel" />
      </button>
    {:else}
      <div class="mt-1 inline-block px-3 py-3 rounded-[6px] bg-white/[0.035] text-[11.5px] text-white/35">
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
    <div class="absolute inset-2 z-40 rounded-[6px] border border-dashed border-accent/55 bg-canvas/95 flex flex-col items-center justify-center gap-1.5 pointer-events-none select-none">
      <Paperclip size={24} class="text-accent" />
      <span class="text-[13px] font-medium text-white">Отпустите файл, чтобы прикрепить</span>
    </div>
  {/if}
  <div class="chat-pattern-bg" aria-hidden="true"></div>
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
          class="h-6 px-3 rounded-[5px] text-[11px] text-white/40 hover:text-white hover:bg-white/[0.05] transition-colors cursor-pointer disabled:opacity-40"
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
              class="absolute right-5 {i === 0 ? 'top-0.5' : '-top-3'} opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity duration-100 z-10 flex items-center bg-elevated rounded-[6px] p-0.5"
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
                class="p-1 rounded-[4px] text-white/50 hover:text-white hover:bg-white/[0.08] transition-colors cursor-pointer"
              >
                <ArrowBendUpLeft size={13} />
              </button>
              {#if item.body}
                <button
                  type="button"
                  onclick={() => copyMessageText(item.msgId, item.body)}
                  title="Копировать"
                  aria-label="Копировать"
                  class="p-1 rounded-[4px] transition-colors cursor-pointer {copiedMsgId === item.msgId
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
              {#if canDeleteMessage(item)}
                {@const confirmingDel = confirmDeleteMsgId === item.msgId}
                <button
                  type="button"
                  onclick={() => handleDeleteMessage(item.msgId)}
                  title={confirmingDel ? 'Нажмите ещё раз для удаления' : 'Удалить сообщение'}
                  aria-label="Удалить сообщение"
                  class="p-1 rounded-[4px] flex items-center gap-1 transition-colors cursor-pointer {confirmingDel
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
                    class="w-8 h-8 rounded-full flex-shrink-0 mt-0.5 overflow-hidden flex items-center justify-center select-none cursor-pointer transition-opacity hover:opacity-85"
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
                    class="w-8 h-8 rounded-full flex-shrink-0 mt-0.5 overflow-hidden flex items-center justify-center select-none"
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
  {#if !isNearBottom && streamItems.length > 0}
    <button
      type="button"
      onclick={scrollToBottom}
      aria-label="Вниз к последним сообщениям"
      class="absolute right-5 bottom-[72px] z-20 h-8 px-2.5 rounded-[6px] bg-elevated text-white/75 hover:text-white flex items-center gap-1.5 transition-colors cursor-pointer"
    >
      <ArrowDown size={13} weight="bold" />
      {#if unseenCount > 0}
        <span class="text-[10.5px] font-mono font-semibold text-accent tabular-nums">
          {unseenCount > 99 ? '99+' : unseenCount}
        </span>
      {/if}
    </button>
  {/if}

  {#if errorMsg}
    <div class="relative z-[1] mx-5 mb-2 px-3 py-1.5 rounded-[6px] bg-rose-500/10 text-[11.5px] text-rose-300 flex items-center justify-between gap-2">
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
        class="absolute left-5 bottom-full mb-2 z-30 w-[356px] rounded-[6px] bg-elevated p-2 select-none"
        role="dialog"
        aria-label="Стикеры и эмодзи"
      >
        <div class="flex items-center gap-1 pb-2 mb-2 border-b border-white/[0.06] overflow-x-auto no-scrollbar">
          {#each EMOJI_TABS as tab (tab.id)}
            <button
              type="button"
              onclick={() => (emojiCategory = tab.id)}
              class="px-2 py-1 rounded-[5px] text-[11px] font-medium whitespace-nowrap transition-colors duration-100 cursor-pointer {emojiCategory === tab.id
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
                class="h-8 w-8 rounded-[6px] hover:bg-white/[0.08] text-[18px] flex items-center justify-center transition-colors duration-100 cursor-pointer"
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
                class="h-11 rounded-[6px] hover:bg-white/[0.08] flex items-center justify-center transition-colors duration-100 cursor-pointer"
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

    {#if replyTo}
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

    {#if pendingFile || isInspectingFile}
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
                <div class="h-[3px] w-full rounded-[2px] bg-white/[0.08] overflow-hidden">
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

    <div class="min-h-[52px] px-3.5 py-2.5 flex items-end gap-1">
      <button
        type="button"
        onclick={pickChatFile}
        title="Прикрепить файл"
        aria-label="Прикрепить файл"
        class="h-8 w-8 rounded-[6px] hover:bg-white/[0.06] text-white/45 hover:text-white flex items-center justify-center flex-shrink-0 transition-colors cursor-pointer {pendingFile ? 'bg-white/[0.08] text-accent' : ''}"
      >
        <Paperclip size={17} />
      </button>

      <button
        type="button"
        onclick={pickAndSendImage}
        title="Изображение (до 4 МБ)"
        aria-label="Отправить изображение"
        class="h-8 w-8 rounded-[6px] hover:bg-white/[0.06] text-white/45 hover:text-white flex items-center justify-center flex-shrink-0 transition-colors cursor-pointer"
      >
        <ImageIcon size={17} />
      </button>

      <button
        type="button"
        onclick={() => (emojiOpen = !emojiOpen)}
        title="Стикеры и эмодзи"
        aria-label="Открыть панель стикеров"
        class="h-8 w-8 rounded-[6px] flex items-center justify-center flex-shrink-0 transition-colors cursor-pointer {emojiOpen
          ? 'bg-white/[0.08] text-white'
          : 'hover:bg-white/[0.06] text-white/45 hover:text-white'}"
      >
        <Smiley size={17} />
      </button>

      <textarea
        bind:this={textareaEl}
        bind:value={draft}
        rows="1"
        placeholder={mode === 'room' && roomTitle ? `Написать в #${roomTitle}` : 'Сообщение…'}
        onkeydown={(e) => {
          if (e.key === 'Enter' && !e.shiftKey) {
            e.preventDefault();
            send();
          }
        }}
        class="flex-1 min-h-[32px] max-h-[136px] px-2 py-1.5 bg-transparent text-[13.5px] text-white placeholder:text-white/30 focus:outline-none resize-none leading-[1.4]"
        style={EMOJI_FONT_STYLE}
      ></textarea>

      <button
        type="button"
        disabled={isSending || (!draft.trim() && !(pendingFile && pendingFile.info.canSend))}
        onclick={send}
        aria-label="Отправить"
        class="h-8 w-8 rounded-[6px] text-accent hover:bg-white/[0.06] flex items-center justify-center flex-shrink-0 disabled:text-white/20 disabled:hover:bg-transparent transition-colors cursor-pointer"
      >
        <PaperPlaneRight size={16} weight="fill" />
      </button>
    </div>
  </div>
</div>

{#if warningDownloadAtt}
  {@const wAtt = warningDownloadAtt.att}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4 animate-fade-in"
    onclick={(event) => {
      if (event.target === event.currentTarget) warningDownloadAtt = null;
    }}
  >
    <div
      class="w-full max-w-[420px] rounded-[8px] bg-elevated p-5 space-y-4"
      role="dialog"
      aria-modal="true"
      aria-label="Проверка файла"
    >
      <div class="space-y-1.5 min-w-0">
        <div class="flex items-center gap-2">
          <Warning size={16} weight="bold" class="text-amber-400 flex-shrink-0" />
          <h3 class="text-[14.5px] font-semibold text-white">Проверьте файл перед скачиванием</h3>
        </div>
        <p class="text-[12px] text-white/55 leading-relaxed">
          {warningDownloadAtt.reason || 'Этот тип файла может представлять риск при открытии или запуске.'}
        </p>
      </div>

      <div class="border-y border-white/[0.06] py-2.5 space-y-1.5 text-[11.5px]">
        <div class="flex justify-between gap-3">
          <span class="text-white/45 flex-shrink-0">Файл</span>
          <span class="text-white font-medium truncate" title={wAtt.name}>{wAtt.name}</span>
        </div>
        <div class="flex justify-between gap-3">
          <span class="text-white/45 flex-shrink-0">Размер</span>
          <span class="text-white/85 font-mono tabular-nums">{formatBytes(wAtt.size)}</span>
        </div>
        {#if wAtt.fileBlake3}
          <div class="flex justify-between gap-3">
            <span class="text-white/45 flex-shrink-0">BLAKE3</span>
            <span class="text-white/70 font-mono text-[10.5px] truncate" title={wAtt.fileBlake3}>{wAtt.fileBlake3.slice(0, 20)}…</span>
          </div>
        {/if}
      </div>

      <p class="text-[11px] text-white/45 leading-relaxed">
        Файл сохраняется с меткой безопасности Windows и не запускается автоматически.
      </p>

      <div class="flex items-center justify-end gap-2 pt-1">
        <button
          type="button"
          onclick={() => (warningDownloadAtt = null)}
          class="h-8 px-3.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white/80 hover:text-white transition-colors cursor-pointer"
        >
          Отмена
        </button>
        <button
          type="button"
          onclick={() => confirmFileDownload(wAtt.fileId)}
          class="h-8 px-3.5 rounded-[6px] bg-white text-canvas hover:bg-white/90 text-xs font-medium transition-colors cursor-pointer"
        >
          Скачать
        </button>
      </div>
    </div>
  </div>
{/if}

{#if lightboxUrl}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    data-surface="dark"
    class="fixed inset-0 z-50 bg-black/92 flex items-center justify-center p-6 animate-fade-in"
    onclick={() => (lightboxUrl = '')}
  >
    <button
      type="button"
      onclick={() => (lightboxUrl = '')}
      aria-label="Закрыть просмотр"
      class="absolute top-5 right-5 p-2 rounded-[6px] bg-white/[0.10] text-white/80 hover:text-white hover:bg-white/[0.18] transition-colors cursor-pointer"
    >
      <X size={20} />
    </button>
    <img src={lightboxUrl} alt="Просмотр" class="max-h-full max-w-full object-contain rounded-[6px]" />
  </div>
{/if}
