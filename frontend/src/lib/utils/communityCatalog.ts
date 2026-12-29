import type { Score } from './quality';
import type { ShareCategory, ShareDTO } from '../types/community';

export type CatalogAspect = 'wide' | 'poster' | 'square';
export type CatalogSortMode = 'newest' | 'seeders' | 'size' | 'title' | 'quality' | 'count';
export type CatalogAvailability = 'all' | 'online' | 'downloaded' | 'mine';

export interface MetaFieldDef {
  key: string;
  label: string;
  placeholder: string;
  presets?: string[];
}

export interface ShareCategoryDef {
  id: ShareCategory;
  label: string;
  shortLabel: string;
  aspect: CatalogAspect;
  supportsOnlineSearch: boolean;
  searchPlaceholder: string;
  subcategories: string[];
  metaFields: MetaFieldDef[];
}

export interface SubcategoryOverview {
  name: string;
  count: number;
  totalBytes: number;
  onlineSeeders: number;
}

export interface CategoryOverview {
  def: ShareCategoryDef;
  count: number;
  totalBytes: number;
  onlineSeeders: number;
  subcategories: SubcategoryOverview[];
}

export const SHARE_CATEGORIES: ShareCategoryDef[] = [
  {
    id: 'game',
    label: 'Игры',
    shortLabel: 'Игры',
    aspect: 'wide',
    supportsOnlineSearch: true,
    searchPlaceholder: 'Найти игру в Steam…',
    subcategories: ['ПК-игры', 'Инди', 'Кооператив', 'VR', 'Ретро / Эмуляторы'],
    metaFields: [
      { key: 'year', label: 'Год', placeholder: '2025' },
      { key: 'platform', label: 'Платформа', placeholder: 'Windows', presets: ['Windows', 'Linux', 'Steam Deck'] },
      { key: 'language', label: 'Язык', placeholder: 'RU / EN', presets: ['RU', 'EN', 'RU / EN'] },
      { key: 'note', label: 'Издание / заметка', placeholder: 'RePack, Portable, с DLC' }
    ]
  },
  {
    id: 'software',
    label: 'Софт',
    shortLabel: 'Софт',
    aspect: 'wide',
    supportsOnlineSearch: false,
    searchPlaceholder: '',
    subcategories: ['Система', 'Графика и видео', 'Разработка', 'Офис и текст', 'Сеть', 'Утилиты'],
    metaFields: [
      { key: 'platform', label: 'ОС', placeholder: 'Windows', presets: ['Windows', 'Linux', 'macOS'] },
      { key: 'arch', label: 'Архитектура', placeholder: 'x64', presets: ['x64', 'x86', 'ARM64'] },
      { key: 'softwareType', label: 'Тип', placeholder: 'Portable', presets: ['Portable', 'Установщик'] },
      { key: 'language', label: 'Язык', placeholder: 'RU / EN', presets: ['RU', 'EN', 'RU / EN'] }
    ]
  },
  {
    id: 'video',
    label: 'Фильмы и сериалы',
    shortLabel: 'Видео',
    aspect: 'poster',
    supportsOnlineSearch: true,
    searchPlaceholder: 'Найти фильм или сериал (iTunes / TVMaze)…',
    subcategories: ['Фильмы', 'Сериалы', 'Аниме', 'Мультфильмы', 'Документальные'],
    metaFields: [
      { key: 'year', label: 'Год', placeholder: '2024' },
      { key: 'quality', label: 'Качество', placeholder: '1080p', presets: ['4K', 'BDRemux', '1080p', '720p', 'WEB-DL'] },
      { key: 'audio', label: 'Озвучка', placeholder: 'Дубляж, оригинал' },
      { key: 'subtitles', label: 'Субтитры', placeholder: 'RU / EN', presets: ['RU', 'EN', 'RU / EN'] }
    ]
  },
  {
    id: 'music',
    label: 'Музыка',
    shortLabel: 'Музыка',
    aspect: 'square',
    supportsOnlineSearch: true,
    searchPlaceholder: 'Найти альбом или OST (iTunes)…',
    subcategories: ['Альбомы', 'Саундтреки (OST)', 'Сборники', 'Подкасты'],
    metaFields: [
      { key: 'artist', label: 'Исполнитель', placeholder: 'Имя исполнителя' },
      { key: 'year', label: 'Год', placeholder: '2024' },
      { key: 'format', label: 'Формат', placeholder: 'FLAC', presets: ['FLAC', 'MP3 320', 'WAV', 'OPUS'] }
    ]
  },
  {
    id: 'books',
    label: 'Книги и документы',
    shortLabel: 'Книги',
    aspect: 'poster',
    supportsOnlineSearch: true,
    searchPlaceholder: 'Найти книгу (OpenLibrary)…',
    subcategories: ['Художественная', 'Техническая', 'Комиксы и манга', 'Курсы'],
    metaFields: [
      { key: 'author', label: 'Автор', placeholder: 'Имя автора' },
      { key: 'year', label: 'Год', placeholder: '2024' },
      { key: 'format', label: 'Формат', placeholder: 'PDF', presets: ['PDF', 'EPUB', 'FB2', 'DJVU', 'CBZ'] },
      { key: 'language', label: 'Язык', placeholder: 'RU', presets: ['RU', 'EN'] }
    ]
  },
  {
    id: 'mods',
    label: 'Моды и ассеты',
    shortLabel: 'Моды',
    aspect: 'wide',
    supportsOnlineSearch: false,
    searchPlaceholder: '',
    subcategories: ['Сборки модов', 'Русификаторы', 'Ассеты и текстуры', 'Патчи'],
    metaFields: [
      { key: 'targetGame', label: 'Для игры / программы', placeholder: 'Skyrim, Blender, UE5' },
      { key: 'format', label: 'Тип', placeholder: 'Сборка модов', presets: ['Сборка модов', 'Русификатор', 'Ассеты'] },
      { key: 'note', label: 'Требования', placeholder: 'Версия игры, зависимости' }
    ]
  },
  {
    id: 'other',
    label: 'Другое',
    shortLabel: 'Другое',
    aspect: 'wide',
    supportsOnlineSearch: false,
    searchPlaceholder: '',
    subcategories: ['Архивы', 'Образы', 'Материалы'],
    metaFields: [
      { key: 'year', label: 'Год', placeholder: '2025' },
      { key: 'format', label: 'Формат / тип', placeholder: 'Архив, образы, материалы' },
      { key: 'note', label: 'Заметка', placeholder: 'Дополнительная информация' }
    ]
  }
];

const CATEGORY_MAP = new Map<ShareCategory, ShareCategoryDef>(
  SHARE_CATEGORIES.map((c) => [c.id, c])
);

const ALL_META_LABELS: Record<string, string> = {
  subcategory: 'Подкатегория',
  year: 'Год',
  platform: 'ОС / Платформа',
  arch: 'Архитектура',
  softwareType: 'Тип',
  quality: 'Качество',
  audio: 'Озвучка',
  subtitles: 'Субтитры',
  artist: 'Исполнитель',
  author: 'Автор',
  format: 'Формат',
  language: 'Язык',
  targetGame: 'Для',
  requirements: 'Требования',
  note: 'Заметка'
};

export function normalizeShareCategory(category?: string, steamAppId?: number): ShareCategory {
  const norm = (category || '').trim().toLowerCase() as ShareCategory;
  if (CATEGORY_MAP.has(norm)) return norm;
  if (steamAppId && steamAppId > 0) return 'game';
  return 'other';
}

export function getCategoryDef(category?: string, steamAppId?: number): ShareCategoryDef {
  return CATEGORY_MAP.get(normalizeShareCategory(category, steamAppId)) ?? SHARE_CATEGORIES[SHARE_CATEGORIES.length - 1];
}

export function formatShareMetaSummary(share: {
  category?: string;
  steamAppId?: number;
  version?: string;
  meta?: Record<string, string>;
  tags?: string[];
}): string {
  const cat = normalizeShareCategory(share.category, share.steamAppId);
  const m = share.meta || {};
  const parts: string[] = [];

  if (cat === 'video') {
    if (m.year) parts.push(m.year);
    if (m.quality) parts.push(m.quality);
    if (!m.quality && m.format) parts.push(m.format);
  } else if (cat === 'music') {
    if (m.artist) parts.push(m.artist);
    if (m.format) parts.push(m.format);
    else if (m.year) parts.push(m.year);
  } else if (cat === 'books') {
    if (m.author) parts.push(m.author);
    if (m.format) parts.push(m.format);
    else if (m.year) parts.push(m.year);
  } else if (cat === 'software') {
    if (m.platform) parts.push(m.platform);
    if (m.softwareType) parts.push(m.softwareType);
    else if (m.arch) parts.push(m.arch);
  } else if (cat === 'mods') {
    if (m.targetGame) parts.push(m.targetGame);
    if (m.format) parts.push(m.format);
  } else {
    if (m.year) parts.push(m.year);
    if (m.platform) parts.push(m.platform);
  }

  if (parts.length > 0) return parts.slice(0, 2).join(' · ');
  return [share.version, share.tags?.[0]].filter(Boolean).join(' · ');
}

export function getShareMetaEntries(share: {
  category?: string;
  steamAppId?: number;
  meta?: Record<string, string>;
}): { key: string; label: string; value: string }[] {
  const m = share.meta;
  if (!m) return [];
  const def = getCategoryDef(share.category, share.steamAppId);
  const orderedKeys: string[] = [];
  for (const f of def.metaFields) {
    if (m[f.key]) orderedKeys.push(f.key);
  }
  for (const k of Object.keys(m).sort()) {
    if (k === 'subcategory') continue;
    if (!orderedKeys.includes(k) && m[k]) orderedKeys.push(k);
  }
  return orderedKeys.map((key) => ({
    key,
    label: def.metaFields.find((f) => f.key === key)?.label ?? ALL_META_LABELS[key] ?? key,
    value: m[key]
  }));
}

export function buildSubcategoryList(shares: ShareDTO[], category: ShareCategory): SubcategoryOverview[] {
  const def = getCategoryDef(category);
  const presetOrder = new Map(def.subcategories.map((name, idx) => [name.toLowerCase(), idx]));
  const map = new Map<string, SubcategoryOverview>();

  for (const s of shares) {
    if (normalizeShareCategory(s.category, s.steamAppId) !== category) continue;
    const rawName = (s.meta?.subcategory || '').trim();
    if (!rawName) continue;
    const key = rawName.toLowerCase();
    const existing = map.get(key);
    if (existing) {
      existing.count += 1;
      existing.totalBytes += s.totalBytes || 0;
      existing.onlineSeeders += s.onlineSeeders || 0;
    } else {
      map.set(key, {
        name: rawName,
        count: 1,
        totalBytes: s.totalBytes || 0,
        onlineSeeders: s.onlineSeeders || 0
      });
    }
  }

  return Array.from(map.values()).sort((a, b) => {
    const ai = presetOrder.get(a.name.toLowerCase());
    const bi = presetOrder.get(b.name.toLowerCase());
    if (ai !== undefined && bi !== undefined) return ai - bi;
    if (ai !== undefined) return -1;
    if (bi !== undefined) return 1;
    return a.name.localeCompare(b.name, 'ru');
  });
}

export function buildCategoryOverview(shares: ShareDTO[]): CategoryOverview[] {
  const stats = new Map<ShareCategory, { count: number; totalBytes: number; onlineSeeders: number }>();
  for (const s of shares) {
    const cat = normalizeShareCategory(s.category, s.steamAppId);
    const cur = stats.get(cat) ?? { count: 0, totalBytes: 0, onlineSeeders: 0 };
    cur.count += 1;
    cur.totalBytes += s.totalBytes || 0;
    cur.onlineSeeders += s.onlineSeeders || 0;
    stats.set(cat, cur);
  }

  const all: CategoryOverview[] = SHARE_CATEGORIES.map((def) => {
    const st = stats.get(def.id) ?? { count: 0, totalBytes: 0, onlineSeeders: 0 };
    return {
      def,
      count: st.count,
      totalBytes: st.totalBytes,
      onlineSeeders: st.onlineSeeders,
      subcategories: st.count > 0 ? buildSubcategoryList(shares, def.id) : []
    };
  });

  const nonEmpty = all.filter((c) => c.count > 0);
  const empty = all.filter((c) => c.count === 0);
  return [...nonEmpty, ...empty];
}

export interface CatalogFilterParams {
  shares: ShareDTO[];
  scores: Record<string, Score>;
  category: '' | ShareCategory;
  subcategory?: string;
  availability: CatalogAvailability;
  selectedTag: string;
  search: string;
  sort: CatalogSortMode;
  threshold: number;
  trait: string;
  qualityPicker?: (
    shares: ShareDTO[],
    scores: Record<string, Score>,
    sort: string,
    threshold: number,
    trait: string
  ) => ShareDTO[];
}

export function filterAndSortCatalogShares(params: CatalogFilterParams): ShareDTO[] {
  const { shares, scores, category, subcategory, availability, selectedTag, search, sort, threshold, trait, qualityPicker } = params;
  const q = search.trim().toLowerCase();
  const subNorm = (subcategory || '').trim().toLowerCase();

  let matches = shares.filter((s) => {
    const sCat = normalizeShareCategory(s.category, s.steamAppId);
    if (category && sCat !== category) return false;
    if (subNorm && (s.meta?.subcategory || '').trim().toLowerCase() !== subNorm) return false;
    if (availability === 'online' && !(s.onlineSeeders > 0)) return false;
    if (availability === 'downloaded' && !s.localPath) return false;
    if (availability === 'mine' && !s.isOwner) return false;
    if (selectedTag && !(s.tags || []).includes(selectedTag)) return false;
    if (q) {
      const def = CATEGORY_MAP.get(sCat);
      const metaValues = s.meta ? Object.values(s.meta).join(' ') : '';
      const hay = `${s.title} ${s.description} ${s.version} ${(s.tags || []).join(' ')} ${def?.label ?? ''} ${metaValues}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });

  if (qualityPicker && (sort === 'quality' || sort === 'count' || threshold > 0 || trait)) {
    matches = qualityPicker(
      matches,
      scores,
      sort === 'quality' || sort === 'count' ? sort : '',
      threshold,
      trait
    );
    if (sort === 'quality' || sort === 'count') {
      return matches;
    }
  }

  const out = [...matches];
  switch (sort) {
    case 'seeders':
      out.sort(
        (a, b) =>
          (b.onlineSeeders || 0) - (a.onlineSeeders || 0) ||
          (b.updatedAt || 0) - (a.updatedAt || 0)
      );
      break;
    case 'size':
      out.sort((a, b) => (b.totalBytes || 0) - (a.totalBytes || 0));
      break;
    case 'title':
      out.sort((a, b) => (a.title || '').localeCompare(b.title || '', 'ru'));
      break;
    case 'newest':
    default:
      out.sort((a, b) => (b.updatedAt || 0) - (a.updatedAt || 0));
      break;
  }
  return out;
}
