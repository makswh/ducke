export type RetroStickerCategory = 'all' | 'emotions' | 'gestures' | 'objects';
export type RetroStickerGroup = Exclude<RetroStickerCategory, 'all'>;

export interface RetroSticker {
  id: string;
  code: string;
  tgsUrl: string;
  thumbUrl: string;
  label: string;
  emoji: string;
  category: RetroStickerGroup;
}

export type MessageSegment =
  | { type: 'text'; value: string }
  | { type: 'sticker'; sticker: RetroSticker };

export const RETRO_CATEGORY_TABS: { id: RetroStickerCategory; label: string }[] = [
  { id: 'all', label: 'Все' },
  { id: 'emotions', label: 'Эмоции' },
  { id: 'gestures', label: 'Жесты' },
  { id: 'objects', label: 'Разное' }
];

const RAW_RETRO_STICKERS: {
  id: string;
  label: string;
  emoji: string;
  category: RetroStickerGroup;
}[] = [
  { id: 'smile', label: 'Улыбка', emoji: '😄', category: 'emotions' },
  { id: 'joy', label: 'Слёзы смеха', emoji: '😂', category: 'emotions' },
  { id: 'rofl', label: 'ROFL', emoji: '🤣', category: 'emotions' },
  { id: 'blush', label: 'Смущение', emoji: '☺️', category: 'emotions' },
  { id: 'wink', label: 'Подмигивание', emoji: '😉', category: 'emotions' },
  { id: 'love', label: 'Влюблён', emoji: '🥰', category: 'emotions' },
  { id: 'crazy', label: 'Безумие', emoji: '🤪', category: 'emotions' },
  { id: 'cool', label: 'Крутой', emoji: '😎', category: 'emotions' },
  { id: 'party', label: 'Вечеринка', emoji: '🥳', category: 'emotions' },
  { id: 'smirk', label: 'Ухмылка', emoji: '😏', category: 'emotions' },
  { id: 'upside_down', label: 'Вверх ногами', emoji: '🙃', category: 'emotions' },
  { id: 'sad', label: 'Грусть', emoji: '😔', category: 'emotions' },
  { id: 'cry', label: 'Плач', emoji: '😭', category: 'emotions' },
  { id: 'sob', label: 'Рыдает', emoji: '😭', category: 'emotions' },
  { id: 'angry', label: 'Злой', emoji: '😠', category: 'emotions' },
  { id: 'rage', label: 'Ярость', emoji: '🤬', category: 'emotions' },
  { id: 'hot', label: 'Жарко', emoji: '🥵', category: 'emotions' },
  { id: 'scared', label: 'Страшно', emoji: '😨', category: 'emotions' },
  { id: 'shush', label: 'Тихо', emoji: '🤫', category: 'emotions' },
  { id: 'sleep', label: 'Сон', emoji: '😴', category: 'emotions' },
  { id: 'devil', label: 'Чёртик', emoji: '😈', category: 'emotions' },
  { id: 'clap', label: 'Аплодисменты', emoji: '👏', category: 'gestures' },
  { id: 'slightly_smile', label: 'Улыбка', emoji: '🙂', category: 'emotions' },
  { id: 'thumbs_down', label: 'Плохо', emoji: '👎', category: 'gestures' },
  { id: 'victory', label: 'Победа', emoji: '✌️', category: 'gestures' },
  { id: 'finger_heart', label: 'Сердечко', emoji: '🫰', category: 'gestures' },
  { id: 'ok', label: 'ОК', emoji: '👌', category: 'gestures' },
  { id: 'middle_finger', label: 'Фак', emoji: '🖕', category: 'gestures' },
  { id: 'kiss', label: 'Поцелуй', emoji: '💋', category: 'gestures' },
  { id: 'shrug', label: 'Не знаю', emoji: '🤷‍♀️', category: 'gestures' },
  { id: 'music', label: 'Музыка', emoji: '🎶', category: 'objects' },
  { id: 'heart', label: 'Сердце', emoji: '❤️', category: 'objects' },
  { id: 'sos', label: 'SOS', emoji: '🆘', category: 'objects' },
  { id: 'dizzy', label: 'Головокружение', emoji: '😵', category: 'emotions' },
  { id: 'woozy', label: 'Пьяный', emoji: '🥴', category: 'emotions' },
  { id: 'sick', label: 'Тошнит', emoji: '🤢', category: 'emotions' },
  { id: 'dance', label: 'Танцы', emoji: '💃', category: 'objects' },
  { id: 'wave', label: 'Привет', emoji: '👋', category: 'gestures' },
  { id: 'dev', label: 'Программист', emoji: '🧑‍💻', category: 'objects' },
  { id: 'soap', label: 'Мыло', emoji: '🧼', category: 'objects' },
  { id: 'toilet', label: 'Туалет', emoji: '🚽', category: 'objects' },
  { id: 'yum', label: 'Вкусно', emoji: '😋', category: 'emotions' },
  { id: 'island', label: 'Остров', emoji: '🏝', category: 'objects' },
  { id: 'nerd', label: 'Умник', emoji: '🤓', category: 'emotions' },
  { id: 'stop', label: 'Стоп', emoji: '⛔️', category: 'objects' },
  { id: 'muscle', label: 'Сила', emoji: '💪', category: 'gestures' },
  { id: 'shopping', label: 'Покупки', emoji: '🛍', category: 'objects' },
  { id: 'home', label: 'Дом', emoji: '🏠', category: 'objects' },
  { id: 'car', label: 'Машина', emoji: '🚘', category: 'objects' },
  { id: 'plane', label: 'Самолёт', emoji: '✈️', category: 'objects' },
  { id: 'phone', label: 'Звонок', emoji: '📞', category: 'objects' },
  { id: 'please', label: 'Пожалуйста', emoji: '🙏', category: 'gestures' },
  { id: 'police', label: 'Полиция', emoji: '👮', category: 'objects' },
  { id: 'strong', label: 'Мощь', emoji: '💪', category: 'gestures' }
];

export const RETRO_STICKERS: RetroSticker[] = RAW_RETRO_STICKERS.map((item) => ({
  ...item,
  code: `:retro_${item.id}:`,
  tgsUrl: `/emojis/retro/${item.id}.tgs`,
  thumbUrl: `/emojis/retro/${item.id}.webp`
}));

export const RETRO_BY_CATEGORY: Record<RetroStickerCategory, RetroSticker[]> = {
  all: RETRO_STICKERS,
  emotions: RETRO_STICKERS.filter((s) => s.category === 'emotions'),
  gestures: RETRO_STICKERS.filter((s) => s.category === 'gestures'),
  objects: RETRO_STICKERS.filter((s) => s.category === 'objects')
};

const byId: Record<string, RetroSticker> = Object.fromEntries(
  RETRO_STICKERS.map((s) => [s.id, s])
);

export const STICKER_CODE_MAP: Record<string, RetroSticker> = {};
for (const s of RETRO_STICKERS) {
  STICKER_CODE_MAP[s.code] = s;
}

const ALIASES: Record<string, string> = {
  ':rofl:': 'rofl',
  ':lol:': 'joy',
  ':haha:': 'joy',
  ':smile:': 'smile',
  ':wink:': 'wink',
  ':cool:': 'cool',
  ':sad:': 'sad',
  ':cry:': 'cry',
  ':cray:': 'cry',
  ':angry:': 'angry',
  ':mad:': 'rage',
  ':crazy:': 'crazy',
  ':party:': 'party',
  ':dance:': 'dance',
  ':heart:': 'heart',
  ':love:': 'love',
  ':ok:': 'ok',
  ':kiss:': 'kiss',
  ':blush:': 'blush',
  ':wave:': 'wave',
  ':hi:': 'wave',
  ':preved:': 'wave',
  ':clap:': 'clap',
  ':clapping:': 'clap',
  ':shrug:': 'shrug',
  ':sleep:': 'sleep',
  ':nerd:': 'nerd',
  ':stop:': 'stop',
  ':sos:': 'sos',
  ':dev:': 'dev',
  ':music:': 'music',
  ':bad:': 'thumbs_down',
  ':good:': 'strong',
  ':victory:': 'victory',
  ':please:': 'please',
  ':shush:': 'shush',
  ':scared:': 'scared',
  ':smirk:': 'smirk',
  ':yum:': 'yum',
  ':dizzy:': 'dizzy',
  ':sick:': 'sick',
  '*ROFL*': 'rofl',
  '*DANCE*': 'dance',
  '*HI*': 'wave',
  '*BYE*': 'wave',
  '*CRAZY*': 'crazy',
  '*DRINK*': 'woozy',
  '*THUMBS UP*': 'strong',

  // Legacy :icq_*: history compatibility
  ':icq_smile:': 'smile',
  ':icq_biggrin:': 'smile',
  ':icq_wink:': 'wink',
  ':icq_grin:': 'smirk',
  ':icq_lol:': 'joy',
  ':icq_rofl:': 'rofl',
  ':icq_haha:': 'joy',
  ':icq_sad:': 'sad',
  ':icq_cray:': 'cry',
  ':icq_cray2:': 'sob',
  ':icq_angry:': 'angry',
  ':icq_mad:': 'rage',
  ':icq_shok:': 'scared',
  ':icq_cool:': 'cool',
  ':icq_dirol:': 'cool',
  ':icq_blush:': 'blush',
  ':icq_kiss:': 'kiss',
  ':icq_air_kiss:': 'kiss',
  ':icq_tongue:': 'crazy',
  ':icq_beee:': 'crazy',
  ':icq_dntknw:': 'shrug',
  ':icq_unsure:': 'upside_down',
  ':icq_scratch:': 'shrug',
  ':icq_yes:': 'ok',
  ':icq_no:': 'stop',
  ':icq_ok:': 'ok',
  ':icq_good:': 'strong',
  ':icq_bad:': 'thumbs_down',
  ':icq_sorry:': 'please',
  ':icq_thank_you:': 'please',
  ':icq_bye:': 'wave',
  ':icq_preved:': 'wave',
  ':icq_happy:': 'smile',
  ':icq_yahoo:': 'party',
  ':icq_dance:': 'dance',
  ':icq_dance2:': 'dance',
  ':icq_party:': 'party',
  ':icq_clapping:': 'clap',
  ':icq_friends:': 'love',
  ':icq_drinks:': 'woozy',
  ':icq_popcorn:': 'yum',
  ':icq_swoon:': 'dizzy',
  ':icq_scare:': 'scared',
  ':icq_boredom:': 'sleep',
  ':icq_lazy:': 'sleep',
  ':icq_mda:': 'upside_down',
  ':icq_sarcastic:': 'smirk',
  ':icq_wacko:': 'crazy',
  ':icq_crazy:': 'crazy',
  ':icq_ph34r:': 'devil',
  ':icq_nyam:': 'yum',
  ':icq_secret:': 'shush',
  ':icq_whistle:': 'music',
  ':icq_smoke:': 'hot',
  ':icq_dash:': 'dizzy',
  ':icq_in_love:': 'love',
  ':icq_gamer1:': 'dev',
  ':icq_gamer2:': 'dev',
  ':icq_gamer3:': 'dev',
  ':icq_gamer4:': 'dev',
  ':icq_download:': 'dev',
  ':icq_rtfm:': 'nerd',
  ':icq_umnik:': 'nerd',
  ':icq_help:': 'sos',
  ':icq_search:': 'nerd',
  ':icq_stop:': 'stop',
  ':icq_victory:': 'victory',
  ':icq_bomb:': 'rage',
  ':icq_heart:': 'heart',
  ':icq_skull:': 'dizzy',
  ':icq_flood:': 'sos',
  ':icq_assassin:': 'devil',
  ':icq_butcher:': 'rage',
  ':icq_dwarf:': 'muscle',
  ':icq_elf:': 'love',
  ':icq_jester:': 'party',
  ':icq_king:': 'cool',
  ':icq_orc:': 'angry',
  ':icq_paladin:': 'strong',
  ':icq_queen:': 'kiss',
  ':icq_vampire:': 'devil',
  ':icq_wizard:': 'music'
};

for (const [alias, id] of Object.entries(ALIASES)) {
  if (byId[id]) {
    STICKER_CODE_MAP[alias] = byId[id];
  }
}

const TOKEN_RE = /(:[a-z0-9_+-]+:|\*[A-Z][A-Z ]{0,12}\*)/gi;

export function parseMessageSegments(text: string): MessageSegment[] {
  if (!text) return [];
  const out: MessageSegment[] = [];
  let lastIndex = 0;
  TOKEN_RE.lastIndex = 0;
  let match: RegExpExecArray | null;
  while ((match = TOKEN_RE.exec(text)) !== null) {
    const raw = match[0];
    const lookupKey = raw.startsWith('*') ? raw.toUpperCase() : raw.toLowerCase();
    const sticker = STICKER_CODE_MAP[lookupKey];
    if (!sticker) continue;
    if (match.index > lastIndex) {
      out.push({ type: 'text', value: text.slice(lastIndex, match.index) });
    }
    out.push({ type: 'sticker', sticker });
    lastIndex = match.index + raw.length;
  }
  if (lastIndex < text.length) {
    out.push({ type: 'text', value: text.slice(lastIndex) });
  }
  return out;
}

export function isJumboStickersOnly(segments: MessageSegment[]): boolean {
  let count = 0;
  for (const s of segments) {
    if (s.type === 'sticker') {
      count++;
      if (count > 3) return false;
    } else if (s.value.trim().length > 0) {
      return false;
    }
  }
  return count >= 1 && count <= 3;
}
