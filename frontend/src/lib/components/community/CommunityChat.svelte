<script lang="ts">
  import { untrack } from 'svelte';
  import { PaperPlaneRight, Image as ImageIcon, Smiley, ArrowBendUpLeft, Copy, X, Check, Checks, Clock, FolderSimple } from 'phosphor-svelte';
  import * as AppAPI from '../../../../wailsjs/go/main/App';
  import { communityStore } from '../../stores/community.svelte';
  import { peerColor, peerInitials, formatBytes } from '../../utils/communityFormat';
  import {
    ICQ_CATEGORY_TABS,
    ICQ_BY_CATEGORY,
    parseMessageSegments,
    isJumboIcqOnly,
    type IcqEmojiCategory
  } from '../../utils/icqEmojis';
  import type { CommunityMessage, CommunityDM, ShareDTO } from '../../types/community';

  let {
    mode = 'room' as 'room' | 'dm',
    targetId = '',
    roomTitle = '',
    onOpenShareById = (_shareId: string) => {}
  }: {
    mode: 'room' | 'dm';
    targetId: string;
    roomTitle?: string;
    onOpenShareById?: (shareId: string) => void;
  } = $props();

  type EmojiTab = IcqEmojiCategory | 'unicode';

  const EMOJI_TABS: { id: EmojiTab; label: string }[] = [
    ...ICQ_CATEGORY_TABS,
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
  const EMOJI_FONT_STYLE = "font-family: inherit, 'Segoe UI Emoji', 'Apple Color Emoji', 'Noto Color Emoji';";

  let draft = $state('');
  let replyTo = $state<{ msgId: string; sender: string; body: string } | null>(null);
  let lightboxUrl = $state('');
  let listEl: HTMLElement | null = $state(null);
  let textareaEl: HTMLTextAreaElement | null = $state(null);
  let emojiWrapEl: HTMLElement | null = $state(null);
  let emojiOpen = $state(false);
  let emojiCategory = $state<EmojiTab>('classic');
  let isSending = $state(false);
  let errorMsg = $state('');
  let failedEmbedCovers = $state<Record<string, boolean>>({});

  let roomMsgs = $derived(mode === 'room' ? communityStore.roomMessages : []);
  let dmMsgs = $derived(mode === 'dm' ? communityStore.dmMessages : []);

  $effect(() => {
    const _len = mode === 'room' ? roomMsgs.length : dmMsgs.length;
    if (listEl) {
      queueMicrotask(() => {
        if (listEl) listEl.scrollTop = listEl.scrollHeight;
      });
    }
    void _len;
  });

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

  function formatFullTimestamp(ts: number): string {
    if (!ts) return '';
    const d = new Date(ts * 1000);
    const nowSec = Date.now() / 1000;
    const hm = formatTime(ts);
    if (isSameDay(ts, nowSec)) {
      return `Сегодня, ${hm}`;
    }
    if (isSameDay(ts, nowSec - 86400)) {
      return `Вчера, ${hm}`;
    }
    const dateStr = d.toLocaleDateString('ru-RU', { day: '2-digit', month: '2-digit', year: 'numeric' });
    return `${dateStr} ${hm}`;
  }

  function formatDayDivider(ts: number): string {
    if (!ts) return '';
    const nowSec = Date.now() / 1000;
    if (isSameDay(ts, nowSec)) return 'Сегодня';
    if (isSameDay(ts, nowSec - 86400)) return 'Вчера';
    return new Date(ts * 1000).toLocaleDateString('ru-RU', {
      day: 'numeric',
      month: 'long',
      year: 'numeric'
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

  function findReplyTarget(id?: string): { senderPeerId: string; sender: string; body: string } | null {
    if (!id) return null;
    const m = roomMsgs.find((x) => x.msgId === id);
    if (!m) return null;
    return {
      senderPeerId: m.senderPeerId,
      sender: communityStore.peerNickname(m.senderPeerId),
      body: m.body || (m.kind === 'image' ? 'Изображение' : '[вложение]')
    };
  }

  function copyText(text: string) {
    if (!text) return;
    navigator.clipboard?.writeText(text).catch(() => {});
  }

  function findShare(shareId?: string): ShareDTO | null {
    if (!shareId) return null;
    return communityStore.roomShares.find((s) => s.shareId === shareId) ?? null;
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
    if (e.key === 'Escape' && emojiOpen) {
      emojiOpen = false;
    }
  }

  async function send() {
    const text = draft.trim();
    if (!text || !targetId || isSending) return;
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
    } catch (e: any) {
      errorMsg = e?.message || String(e);
    }
  }

  async function openImage(hash: string) {
    const url = await communityStore.loadMedia(hash);
    if (url) lightboxUrl = url;
  }

  $effect(() => {
    const items: (CommunityMessage | CommunityDM)[] = mode === 'room' ? roomMsgs : dmMsgs;
    const isRoom = mode === 'room';
    untrack(() => {
      const seenAvatars = new Set<string>();
      for (const m of items) {
        if (m.kind === 'image') {
          const att = parseAtt(m.attachmentJson);
          if (att?.hash && !communityStore.mediaCache[att.hash]) {
            communityStore.loadMedia(att.hash);
          }
        } else if (m.kind === 'share_card') {
          const att = parseAtt(m.attachmentJson);
          const coverHash = findShare(att?.shareId)?.customCoverHash || att?.coverHash || '';
          if (coverHash && !communityStore.mediaCache[coverHash]) {
            communityStore.loadMedia(coverHash);
          }
        }
        if (isRoom && 'senderPeerId' in m && m.senderPeerId) {
          const avatarHash = communityStore.peerAvatarHash(m.senderPeerId);
          if (avatarHash && !seenAvatars.has(avatarHash) && !communityStore.mediaCache[avatarHash]) {
            seenAvatars.add(avatarHash);
            communityStore.loadMedia(avatarHash);
          }
        }
      }
    });
  });
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKeydown} />

{#snippet richText(text: string, isDm = false)}
  {@const segments = parseMessageSegments(text)}
  {@const jumboIcq = isJumboIcqOnly(segments)}
  {@const jumboUnicode = !jumboIcq && segments.every((s) => s.type === 'text') && isEmojiOnly(text)}
  <div
    class="{jumboUnicode
      ? 'text-[28px] leading-[1.25] py-0.5'
      : jumboIcq
        ? 'py-0.5 leading-none'
        : isDm
          ? 'text-[13px] text-white/90 leading-relaxed'
          : 'text-[14px] text-white/[0.88] leading-[1.42]'} whitespace-pre-wrap break-words"
    style={EMOJI_FONT_STYLE}
  >
    {#each segments as seg}{#if seg.type === 'text'}{seg.value}{:else}<img
          src={seg.emoji.url}
          alt={seg.emoji.label}
          title={seg.emoji.label}
          class="inline-block align-middle select-none object-contain {jumboIcq
            ? 'h-10 max-w-[64px] mx-1 my-0.5'
            : 'h-6 max-w-[44px] mx-0.5 -mt-0.5'}"
        />{/if}{/each}
  </div>
{/snippet}

{#snippet roomContent(msg: CommunityMessage, att: any)}
  {#if msg.kind === 'share_card' && att}
    {@const share = findShare(att.shareId)}
    {@const cover = embedCoverUrl(att, share)}
    {@const coverKey = att.shareId || msg.msgId}
    {@const hasCover = Boolean(cover && !failedEmbedCovers[coverKey])}
    {@const title = share?.title || att.title || 'Раздача'}
    {@const version = share?.version || att.version || ''}
    {@const description = share?.description || ''}
    {@const totalBytes = share?.totalBytes ?? att.totalBytes ?? 0}
    {@const fileCount = share?.fileCount ?? att.fileCount ?? 0}
    {@const seeders = share?.onlineSeeders ?? null}
    {@const meta = [version, formatBytes(totalBytes), `${fileCount} ф.`, seeders !== null && seeders > 0 ? `сиды: ${seeders}` : ''].filter(Boolean).join(' · ')}
    <button
      type="button"
      onclick={() => onOpenShareById(att.shareId)}
      class="group/embed relative mt-1 w-full max-w-[420px] rounded-[7px] overflow-hidden bg-white/[0.04] hover:bg-white/[0.07] transition-colors duration-150 text-left cursor-pointer block"
    >
      <div class="px-3 py-2.5 flex items-center gap-3">
        {#if hasCover}
          <img
            src={cover}
            alt={title}
            onerror={() => (failedEmbedCovers = { ...failedEmbedCovers, [coverKey]: true })}
            class="w-[72px] h-[42px] rounded-[5px] object-cover bg-panel flex-shrink-0"
          />
        {:else}
          <FolderSimple size={20} class="text-accent flex-shrink-0" />
        {/if}
        <div class="min-w-0 flex-1 space-y-0.5">
          <div class="text-[13.5px] font-medium text-white group-hover/embed:text-accent truncate transition-colors">
            {title}
          </div>
          {#if description}
            <div class="text-[12px] text-white/50 truncate">{description}</div>
          {/if}
          <div class="text-[11.5px] text-white/40 font-mono tabular-nums truncate">
            {meta}
          </div>
        </div>
      </div>
    </button>
  {:else if msg.kind === 'image' && att?.hash}
    {@const url = communityStore.mediaCache[att.hash]}
    {#if msg.body}
      {@render richText(msg.body)}
    {/if}
    {#if url}
      <button type="button" onclick={() => openImage(att.hash)} class="mt-1.5 block rounded-[8px] overflow-hidden max-w-[360px] cursor-pointer">
        <img src={url} alt={att.name || 'image'} class="max-h-[300px] max-w-full object-contain bg-panel" />
      </button>
    {:else}
      <div class="mt-1.5 inline-block px-3 py-4 rounded-[8px] bg-white/[0.04] text-[12px] text-white/40">
        Загрузка изображения…
      </div>
    {/if}
  {:else}
    {@render richText(msg.body)}
  {/if}
{/snippet}

<div class="h-full flex flex-col relative">
  <div
    bind:this={listEl}
    class="flex-1 overflow-y-auto custom-scrollbar {mode === 'room' ? 'py-3' : 'px-6 py-4 space-y-2'}"
  >
    {#if mode === 'room' && roomMsgs.length === 0}
      <div class="h-full flex items-center justify-center px-6 text-[13px] text-white/40 text-center">
        Сообщений пока нет. Все сообщения шифруются E2EE между участниками.
      </div>
    {:else if mode === 'dm' && dmMsgs.length === 0}
      <div class="h-full flex items-center justify-center text-[13px] text-white/40 text-center">
        Начните личный диалог. Если собеседник оффлайн, сообщение отправится автоматически при его входе.
      </div>
    {/if}

    {#if mode === 'room'}
      {#each roomMsgs as msg, i (msg.msgId)}
        {@const prev = i > 0 ? roomMsgs[i - 1] : null}
        {@const showDayDivider = prev ? !isSameDay(prev.timestamp, msg.timestamp) : !isSameDay(msg.timestamp, Date.now() / 1000)}
        {@const isGrouped = Boolean(
          prev &&
            msg.kind !== 'system' &&
            prev.kind !== 'system' &&
            !msg.replyToMsgId &&
            prev.senderPeerId === msg.senderPeerId &&
            isSameDay(prev.timestamp, msg.timestamp) &&
            msg.timestamp - prev.timestamp <= 300
        )}
        {@const att = parseAtt(msg.attachmentJson)}
        {@const replyTarget = !isGrouped ? findReplyTarget(msg.replyToMsgId) : null}
        {@const senderName = communityStore.peerNickname(msg.senderPeerId)}
        {@const color = peerColor(msg.senderPeerId)}
        {@const avatarHash = communityStore.peerAvatarHash(msg.senderPeerId)}
        {@const avatarUrl = avatarHash ? communityStore.mediaCache[avatarHash] : ''}
        {@const role = communityStore.peerRole(msg.senderPeerId)}

        {#if showDayDivider}
          <div class="flex items-center gap-3 px-5 my-3 select-none">
            <span class="flex-1 h-px bg-white/[0.06]"></span>
            <span class="text-[11px] font-medium text-white/35">{formatDayDivider(msg.timestamp)}</span>
            <span class="flex-1 h-px bg-white/[0.06]"></span>
          </div>
        {/if}

        {#if msg.kind === 'system'}
          <div class="px-5 py-1.5 text-[12.5px] text-white/45 flex items-baseline gap-2">
            <span>{msg.body}</span>
            <span class="text-[10.5px] text-white/25 tabular-nums flex-shrink-0">{formatTime(msg.timestamp)}</span>
          </div>
        {:else}
          <div
            class="group relative px-5 hover:bg-white/[0.025] transition-colors duration-100 {isGrouped
              ? 'py-[2px]'
              : 'mt-3.5 first:mt-0 py-0.5'}"
          >
            <div
              class="absolute right-5 -top-3 opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity duration-100 z-10 flex items-center bg-[#141822] shadow-lg rounded-[6px] p-0.5"
            >
              <button
                type="button"
                onclick={() =>
                  (replyTo = {
                    msgId: msg.msgId,
                    sender: senderName,
                    body: msg.body || (msg.kind === 'image' ? 'Изображение' : '[вложение]')
                  })}
                title="Ответить"
                aria-label="Ответить"
                class="p-1 rounded-[4px] text-white/55 hover:text-white hover:bg-white/[0.08] transition-colors duration-100 cursor-pointer"
              >
                <ArrowBendUpLeft size={14} />
              </button>
              {#if msg.body}
                <button
                  type="button"
                  onclick={() => copyText(msg.body)}
                  title="Копировать"
                  aria-label="Копировать"
                  class="p-1 rounded-[4px] text-white/55 hover:text-white hover:bg-white/[0.08] transition-colors duration-100 cursor-pointer"
                >
                  <Copy size={14} />
                </button>
              {/if}
            </div>

            {#if replyTarget}
              <div class="flex items-center gap-2 mb-1 pl-[18px] text-[12px] text-white/45 min-w-0">
                <span class="w-5 h-2.5 border-l-2 border-t-2 border-white/20 rounded-tl-[5px] flex-shrink-0 translate-y-1"></span>
                <span class="font-medium flex-shrink-0" style="color: {peerColor(replyTarget.senderPeerId)}">
                  {replyTarget.sender}
                </span>
                <span class="truncate text-white/45">{replyTarget.body}</span>
              </div>
            {/if}

            {#if !isGrouped}
              <div class="flex items-start gap-3.5">
                <div
                  class="w-9 h-9 rounded-full flex-shrink-0 mt-0.5 overflow-hidden flex items-center justify-center select-none"
                  style={avatarUrl ? '' : `background-color: ${color}22; color: ${color}`}
                >
                  {#if avatarUrl}
                    <img src={avatarUrl} alt={senderName} class="w-full h-full object-cover" />
                  {:else}
                    <span class="text-[12px] font-semibold">{peerInitials(senderName)}</span>
                  {/if}
                </div>

                <div class="flex-1 min-w-0">
                  <div class="flex items-baseline gap-2 flex-wrap leading-tight">
                    <span class="text-[14px] font-semibold leading-snug" style="color: {color}">
                      {senderName}
                    </span>
                    {#if role === 'owner'}
                      <span class="text-[11px] text-white/35 font-normal">владелец</span>
                    {:else if role === 'moderator'}
                      <span class="text-[11px] text-white/35 font-normal">мод</span>
                    {/if}
                    <span class="text-[11px] text-white/35 tabular-nums">
                      {formatFullTimestamp(msg.timestamp)}
                    </span>
                  </div>
                  <div class="mt-0.5">
                    {@render roomContent(msg, att)}
                  </div>
                </div>
              </div>
            {:else}
              <div class="flex items-start gap-3.5">
                <div class="w-9 flex-shrink-0 flex justify-end pr-0.5 pt-[3px] select-none">
                  <span class="opacity-0 group-hover:opacity-100 text-[10px] font-mono tabular-nums text-white/35">
                    {formatTime(msg.timestamp)}
                  </span>
                </div>
                <div class="flex-1 min-w-0">
                  {@render roomContent(msg, att)}
                </div>
              </div>
            {/if}
          </div>
        {/if}
      {/each}
    {:else}
      {#each dmMsgs as dm (dm.msgId)}
        {@const isSelf = dm.direction === 'out'}
        {@const att = parseAtt(dm.attachmentJson)}
        <div class="flex flex-col {isSelf ? 'items-end' : 'items-start'}">
          <div
            class="max-w-[78%] rounded-[10px] px-3.5 py-2.5 space-y-1 {isSelf
              ? 'bg-accent/[0.11]'
              : 'bg-white/[0.04]'}"
          >
            {#if dm.kind === 'image' && att?.hash}
              {@const url = communityStore.mediaCache[att.hash]}
              {#if url}
                <button type="button" onclick={() => openImage(att.hash)} class="block rounded-[8px] overflow-hidden cursor-pointer">
                  <img src={url} alt={att.name || 'image'} class="max-h-64 max-w-full object-contain bg-black/30" />
                </button>
              {:else}
                <div class="px-3 py-4 rounded-[8px] bg-white/[0.04] text-[11.5px] text-white/40">
                  Загрузка изображения…
                </div>
              {/if}
            {/if}
            {#if dm.body}
              {@render richText(dm.body, true)}
            {/if}
            <div class="flex items-center justify-end gap-1 text-[10.5px] font-mono tabular-nums text-white/35">
              <span>{formatTime(dm.timestamp)}</span>
              {#if isSelf}
                {#if dm.deliveryStatus === 'pending'}
                  <span title="Ожидает, когда собеседник выйдет в сеть"><Clock size={12} /></span>
                {:else if dm.deliveryStatus === 'sent'}
                  <span title="Отправлено"><Check size={12} /></span>
                {:else}
                  <span title="Доставлено" class="text-accent"><Checks size={12} /></span>
                {/if}
              {/if}
            </div>
          </div>
        </div>
      {/each}
    {/if}
  </div>

  {#if errorMsg}
    <div class="mx-5 mb-2 px-3.5 py-2 rounded-[8px] bg-rose-500/10 text-xs text-rose-300">
      {errorMsg}
    </div>
  {/if}

  <div bind:this={emojiWrapEl} class="relative">
    {#if emojiOpen}
      <div
        class="absolute left-5 bottom-full mb-2 z-30 w-[356px] rounded-[10px] bg-card shadow-2xl p-2.5 select-none"
        role="dialog"
        aria-label="Выбор эмодзи"
      >
        <div class="flex items-center gap-1 pb-2 overflow-x-auto no-scrollbar">
          {#each EMOJI_TABS as tab (tab.id)}
            <button
              type="button"
              onclick={() => (emojiCategory = tab.id)}
              class="px-2 py-1 rounded-[5px] text-[11px] font-medium whitespace-nowrap transition-colors duration-100 cursor-pointer {emojiCategory === tab.id
                ? 'bg-white/[0.08] text-white'
                : 'text-white/45 hover:text-white/80'}"
            >
              {tab.label}
            </button>
          {/each}
        </div>
        {#if emojiCategory === 'unicode'}
          <div class="grid grid-cols-8 gap-0.5 max-h-[232px] overflow-y-auto custom-scrollbar">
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
          <div class="grid grid-cols-6 gap-1 max-h-[232px] overflow-y-auto custom-scrollbar">
            {#each ICQ_BY_CATEGORY[emojiCategory] as item (item.id)}
              <button
                type="button"
                onclick={() => insertEmoji(item.code, true)}
                title="{item.label} ({item.code})"
                aria-label={item.label}
                class="h-10 rounded-[6px] hover:bg-white/[0.08] flex items-center justify-center transition-colors duration-100 cursor-pointer"
              >
                <img
                  src={item.url}
                  alt={item.label}
                  loading="lazy"
                  class="max-h-8 max-w-9 object-contain"
                />
              </button>
            {/each}
          </div>
        {/if}
      </div>
    {/if}

    {#if replyTo}
      <div class="mx-5 px-3.5 py-1.5 rounded-t-[8px] bg-white/[0.04] flex items-center justify-between gap-2 text-xs text-white/60">
        <span class="truncate">Ответ <span class="text-white/85 font-medium">{replyTo.sender}</span>: {replyTo.body}</span>
        <button
          type="button"
          onclick={() => (replyTo = null)}
          aria-label="Отменить ответ"
          class="text-white/45 hover:text-white transition-colors duration-150 cursor-pointer flex-shrink-0"
        >
          <X size={13} />
        </button>
      </div>
    {/if}

    <div
      class="mx-5 mb-4 mt-1 flex items-end gap-1.5 px-2 py-1.5 bg-white/[0.05] focus-within:bg-white/[0.07] transition-colors duration-150 {replyTo
        ? 'rounded-b-[8px]'
        : 'rounded-[8px]'}"
    >
      <button
        type="button"
        onclick={pickAndSendImage}
        title="Отправить изображение (до 4 МБ)"
        aria-label="Отправить изображение"
        class="h-8 w-8 rounded-[6px] hover:bg-white/[0.07] text-white/50 hover:text-white flex items-center justify-center flex-shrink-0 transition-colors duration-150 cursor-pointer"
      >
        <ImageIcon size={17} />
      </button>

      <button
        type="button"
        onclick={() => (emojiOpen = !emojiOpen)}
        title="Эмодзи"
        aria-label="Открыть панель эмодзи"
        class="h-8 w-8 rounded-[6px] flex items-center justify-center flex-shrink-0 transition-colors duration-150 cursor-pointer {emojiOpen
          ? 'bg-white/[0.08] text-white'
          : 'hover:bg-white/[0.07] text-white/50 hover:text-white'}"
      >
        <Smiley size={17} />
      </button>

      <textarea
        bind:this={textareaEl}
        bind:value={draft}
        rows="1"
        placeholder={mode === 'room' && roomTitle ? `Написать в #${roomTitle}` : 'Сообщение...'}
        onkeydown={(e) => {
          if (e.key === 'Enter' && !e.shiftKey) {
            e.preventDefault();
            send();
          }
        }}
        class="flex-1 min-h-[32px] max-h-28 px-1.5 py-1.5 bg-transparent text-[13.5px] text-white placeholder:text-white/30 focus:outline-none resize-none leading-[1.4]"
        style={EMOJI_FONT_STYLE}
      ></textarea>

      <button
        type="button"
        disabled={isSending || !draft.trim()}
        onclick={send}
        aria-label="Отправить"
        class="h-8 w-8 rounded-[6px] text-accent hover:bg-white/[0.07] flex items-center justify-center flex-shrink-0 disabled:text-white/25 disabled:hover:bg-transparent transition-colors duration-150 cursor-pointer"
      >
        <PaperPlaneRight size={16} weight="fill" />
      </button>
    </div>
  </div>
</div>

{#if lightboxUrl}
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="fixed inset-0 z-50 bg-black/85 backdrop-blur-md flex items-center justify-center p-6 animate-fade-in"
    onclick={() => (lightboxUrl = '')}
  >
    <button
      type="button"
      onclick={() => (lightboxUrl = '')}
      aria-label="Закрыть просмотр"
      class="absolute top-5 right-5 p-2 rounded-[8px] bg-white/[0.08] text-white/80 hover:text-white hover:bg-white/[0.15] transition-colors duration-150 cursor-pointer"
    >
      <X size={20} />
    </button>
    <img src={lightboxUrl} alt="Просмотр" class="max-h-full max-w-full object-contain rounded-[8px]" />
  </div>
{/if}
