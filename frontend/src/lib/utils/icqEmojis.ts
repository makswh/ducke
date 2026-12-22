export type IcqEmojiCategory = 'classic' | 'emotions' | 'gaming' | 'rpg';

export interface IcqEmoji {
  id: string;
  code: string;
  url: string;
  label: string;
  category: IcqEmojiCategory;
}

export type MessageSegment =
  | { type: 'text'; value: string }
  | { type: 'icq'; emoji: IcqEmoji };

export const ICQ_CATEGORY_TABS: { id: IcqEmojiCategory; label: string }[] = [
  { id: 'classic', label: 'Классика' },
  { id: 'emotions', label: 'Эмоции' },
  { id: 'gaming', label: 'Игры' },
  { id: 'rpg', label: 'RPG' }
];

const RAW_ICQ_EMOJIS: { id: string; label: string; category: IcqEmojiCategory }[] = [
  // Classic
  { id: 'smile', label: 'Улыбка', category: 'classic' },
  { id: 'biggrin', label: 'Во весь рот', category: 'classic' },
  { id: 'wink', label: 'Подмигивание', category: 'classic' },
  { id: 'grin', label: 'Ухмылка', category: 'classic' },
  { id: 'lol', label: 'LOL', category: 'classic' },
  { id: 'rofl', label: 'ROFL', category: 'classic' },
  { id: 'haha', label: 'Ха-ха', category: 'classic' },
  { id: 'sad', label: 'Грусть', category: 'classic' },
  { id: 'cray', label: 'Плач', category: 'classic' },
  { id: 'cray2', label: 'Рыдает', category: 'classic' },
  { id: 'angry', label: 'Злой', category: 'classic' },
  { id: 'mad', label: 'Ярость', category: 'classic' },
  { id: 'shok', label: 'Шок', category: 'classic' },
  { id: 'cool', label: 'Крутой', category: 'classic' },
  { id: 'dirol', label: 'В очках', category: 'classic' },
  { id: 'blush', label: 'Смущение', category: 'classic' },
  { id: 'kiss', label: 'Поцелуй', category: 'classic' },
  { id: 'air_kiss', label: 'Воздушный поцелуй', category: 'classic' },
  { id: 'tongue', label: 'Язык', category: 'classic' },
  { id: 'beee', label: 'Бе-е', category: 'classic' },
  { id: 'dntknw', label: 'Не знаю', category: 'classic' },
  { id: 'unsure', label: 'Сомнение', category: 'classic' },
  { id: 'scratch', label: 'Чешет голову', category: 'classic' },
  { id: 'yes', label: 'Да', category: 'classic' },
  { id: 'no', label: 'Нет', category: 'classic' },
  { id: 'ok', label: 'ОК', category: 'classic' },
  { id: 'good', label: 'Класс', category: 'classic' },
  { id: 'bad', label: 'Плохо', category: 'classic' },
  { id: 'sorry', label: 'Извини', category: 'classic' },
  { id: 'thank_you', label: 'Спасибо', category: 'classic' },
  { id: 'bye', label: 'Пока', category: 'classic' },
  { id: 'preved', label: 'Привет', category: 'classic' },

  // Emotions
  { id: 'happy', label: 'Счастлив', category: 'emotions' },
  { id: 'yahoo', label: 'Ура!', category: 'emotions' },
  { id: 'dance', label: 'Танцы', category: 'emotions' },
  { id: 'dance2', label: 'Диско', category: 'emotions' },
  { id: 'party', label: 'Вечеринка', category: 'emotions' },
  { id: 'clapping', label: 'Аплодисменты', category: 'emotions' },
  { id: 'friends', label: 'Друзья', category: 'emotions' },
  { id: 'drinks', label: 'Выпьем', category: 'emotions' },
  { id: 'popcorn', label: 'Попкорн', category: 'emotions' },
  { id: 'swoon', label: 'В обморок', category: 'emotions' },
  { id: 'scare', label: 'Страшно', category: 'emotions' },
  { id: 'boredom', label: 'Скука', category: 'emotions' },
  { id: 'lazy', label: 'Лень', category: 'emotions' },
  { id: 'mda', label: 'Мда', category: 'emotions' },
  { id: 'sarcastic', label: 'Сарказм', category: 'emotions' },
  { id: 'wacko', label: 'Чокнутый', category: 'emotions' },
  { id: 'crazy', label: 'Безумие', category: 'emotions' },
  { id: 'ph34r', label: 'Страшный', category: 'emotions' },
  { id: 'nyam', label: 'Ням', category: 'emotions' },
  { id: 'secret', label: 'Секрет', category: 'emotions' },
  { id: 'whistle', label: 'Свист', category: 'emotions' },
  { id: 'smoke', label: 'Перекур', category: 'emotions' },
  { id: 'dash', label: 'Фейспалм', category: 'emotions' },
  { id: 'in_love', label: 'Влюблён', category: 'emotions' },

  // Gaming
  { id: 'gamer1', label: 'Геймер 1', category: 'gaming' },
  { id: 'gamer2', label: 'Геймер 2', category: 'gaming' },
  { id: 'gamer3', label: 'Геймер 3', category: 'gaming' },
  { id: 'gamer4', label: 'Геймер 4', category: 'gaming' },
  { id: 'download', label: 'Загрузка', category: 'gaming' },
  { id: 'rtfm', label: 'RTFM', category: 'gaming' },
  { id: 'umnik', label: 'Умник', category: 'gaming' },
  { id: 'help', label: 'Помощь', category: 'gaming' },
  { id: 'search', label: 'Поиск', category: 'gaming' },
  { id: 'stop', label: 'Стоп', category: 'gaming' },
  { id: 'victory', label: 'Победа', category: 'gaming' },
  { id: 'bomb', label: 'Бомба', category: 'gaming' },
  { id: 'heart', label: 'Сердце', category: 'gaming' },
  { id: 'skull', label: 'Череп', category: 'gaming' },
  { id: 'flood', label: 'Флуд', category: 'gaming' },

  // RPG
  { id: 'assassin', label: 'Ассасин', category: 'rpg' },
  { id: 'butcher', label: 'Мясник', category: 'rpg' },
  { id: 'dwarf', label: 'Дворф', category: 'rpg' },
  { id: 'elf', label: 'Эльф', category: 'rpg' },
  { id: 'jester', label: 'Шут', category: 'rpg' },
  { id: 'king', label: 'Король', category: 'rpg' },
  { id: 'orc', label: 'Орк', category: 'rpg' },
  { id: 'paladin', label: 'Паладин', category: 'rpg' },
  { id: 'queen', label: 'Королева', category: 'rpg' },
  { id: 'vampire', label: 'Вампир', category: 'rpg' },
  { id: 'wizard', label: 'Маг', category: 'rpg' }
];

export const ICQ_EMOJIS: IcqEmoji[] = RAW_ICQ_EMOJIS.map((item) => ({
  ...item,
  code: `:icq_${item.id}:`,
  url: `/emojis/icq/${item.id}.gif`
}));

export const ICQ_BY_CATEGORY: Record<IcqEmojiCategory, IcqEmoji[]> = {
  classic: ICQ_EMOJIS.filter((e) => e.category === 'classic'),
  emotions: ICQ_EMOJIS.filter((e) => e.category === 'emotions'),
  gaming: ICQ_EMOJIS.filter((e) => e.category === 'gaming'),
  rpg: ICQ_EMOJIS.filter((e) => e.category === 'rpg')
};

const byId: Record<string, IcqEmoji> = Object.fromEntries(ICQ_EMOJIS.map((e) => [e.id, e]));

export const ICQ_CODE_MAP: Record<string, IcqEmoji> = {};
for (const e of ICQ_EMOJIS) {
  ICQ_CODE_MAP[e.code] = e;
}

const ALIASES: Record<string, string> = {
  ':rofl:': 'rofl',
  ':lol:': 'lol',
  ':dance:': 'dance',
  ':drinks:': 'drinks',
  ':popcorn:': 'popcorn',
  ':gamer:': 'gamer1',
  ':preved:': 'preved',
  ':good:': 'good',
  ':ok:': 'ok',
  ':shok:': 'shok',
  ':cool:': 'cool',
  ':kiss:': 'kiss',
  ':blush:': 'blush',
  ':sad:': 'sad',
  ':angry:': 'angry',
  ':mad:': 'mad',
  ':wacko:': 'wacko',
  ':crazy:': 'crazy',
  ':party:': 'party',
  ':clapping:': 'clapping',
  ':bye:': 'bye',
  ':sorry:': 'sorry',
  ':help:': 'help',
  ':bomb:': 'bomb',
  ':heart:': 'heart',
  ':skull:': 'skull',
  '*ROFL*': 'rofl',
  '*DRINK*': 'drinks',
  '*DANCE*': 'dance',
  '*HI*': 'preved',
  '*BYE*': 'bye',
  '*THUMBS UP*': 'good',
  '*CRAZY*': 'crazy'
};

for (const [alias, id] of Object.entries(ALIASES)) {
  if (byId[id]) {
    ICQ_CODE_MAP[alias] = byId[id];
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
    const emoji = ICQ_CODE_MAP[lookupKey];
    if (!emoji) continue;
    if (match.index > lastIndex) {
      out.push({ type: 'text', value: text.slice(lastIndex, match.index) });
    }
    out.push({ type: 'icq', emoji });
    lastIndex = match.index + raw.length;
  }
  if (lastIndex < text.length) {
    out.push({ type: 'text', value: text.slice(lastIndex) });
  }
  return out;
}

export function isJumboIcqOnly(segments: MessageSegment[]): boolean {
  let icqCount = 0;
  for (const s of segments) {
    if (s.type === 'icq') {
      icqCount++;
      if (icqCount > 3) return false;
    } else if (s.value.trim().length > 0) {
      return false;
    }
  }
  return icqCount >= 1 && icqCount <= 3;
}
