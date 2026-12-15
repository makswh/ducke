import { getDisplayTitle } from './titleUtils';

const ROMAN_TO_ARABIC: Record<string, string> = {
  i: '1', ii: '2', iii: '3', iv: '4', v: '5',
  vi: '6', vii: '7', viii: '8', ix: '9', x: '10',
  xi: '11', xii: '12', xiii: '13', xiv: '14', xv: '15'
};

const ACRONYMS: Record<string, string> = {
  gta: 'grand theft auto',
  cod: 'call of duty',
  tes: 'the elder scrolls',
  nfs: 'need for speed',
  ac: 'assassins creed',
  rdr: 'red dead redemption',
  sw: 'star wars',
  lotr: 'lord of the rings',
  mk: 'mortal kombat',
  re: 'resident evil',
  tf2: 'team fortress 2',
  bf: 'battlefield',
  ds: 'dark souls',
  me: 'mass effect',
  гта: 'grand theft auto',
  тес: 'the elder scrolls',
  рдр: 'red dead redemption',
  крд: 'call of duty',
  кс: 'counter strike'
};

const RU_ALIASES: Record<string, string> = {
  ведьмак: 'witcher',
  киберпанк: 'cyberpunk',
  скайрим: 'skyrim',
  обливион: 'oblivion',
  фоллаут: 'fallout',
  сталкер: 'stalker',
  сибирь: 'syberia',
  метро: 'metro',
  мафия: 'mafia',
  дум: 'doom',
  портал: 'portal',
  биошок: 'bioshock',
  хогвартс: 'hogwarts',
  варкрафт: 'warcraft',
  старкрафт: 'starcraft',
  диабло: 'diablo',
  обитель: 'resident evil',
  призрак: 'ghost'
};

const EN_TO_RU_LAYOUT: Record<string, string> = {
  q: 'й', w: 'ц', e: 'у', r: 'к', t: 'е', y: 'н', u: 'г', i: 'ш', o: 'щ', p: 'з', '[': 'х', ']': 'ъ',
  a: 'ф', s: 'ы', d: 'в', f: 'а', g: 'п', h: 'р', j: 'о', k: 'л', l: 'д', ';': 'ж', "'": 'э',
  z: 'я', x: 'ч', c: 'с', v: 'м', b: 'и', n: 'т', m: 'ь', ',': 'б', '.': 'ю'
};

const RU_TO_EN_LAYOUT: Record<string, string> = Object.fromEntries(
  Object.entries(EN_TO_RU_LAYOUT).map(([en, ru]) => [ru, en])
);

const CYR_TRANSLIT: Record<string, string> = {
  а: 'a', б: 'b', в: 'v', г: 'g', д: 'd', е: 'e', ё: 'e', ж: 'zh', з: 'z',
  и: 'i', й: 'y', к: 'k', л: 'l', м: 'm', н: 'n', о: 'o', п: 'p', р: 'r',
  с: 's', т: 't', у: 'u', ф: 'f', х: 'kh', ц: 'ts', ч: 'ch', ш: 'sh', щ: 'shch',
  ъ: '', ы: 'y', ь: '', э: 'e', ю: 'yu', я: 'ya'
};

export interface GameSearchIndex {
  titleLower: string;
  steamTitleLower: string;
  titleNorm: string;
  collapsedTitle: string;
  titleTokens: string[];
  metaCorpus: string;
  metaTokens: string[];
}

export interface SearchTokenVariants {
  raw: string;
  variants: string[];
}

export interface PreparedSearchQuery {
  rawLower: string;
  normQuery: string;
  collapsedQuery: string;
  tokens: SearchTokenVariants[];
  expandedPhrases: string[];
}

export function normalizeSearchText(input: string): string {
  if (!input) return '';
  const folded = input
    .toLowerCase()
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/['’]s\b/g, '')
    .replace(/&/g, ' and ');

  const words = folded
    .replace(/[^a-z0-9а-яё]+/gi, ' ')
    .trim()
    .split(/\s+/)
    .filter(Boolean)
    .map((w) => ROMAN_TO_ARABIC[w] || w);

  return words.join(' ');
}

function swapKeyboardLayout(str: string): string {
  const hasCyr = /[а-яё]/i.test(str);
  const map = hasCyr ? RU_TO_EN_LAYOUT : EN_TO_RU_LAYOUT;
  let out = '';
  for (const ch of str.toLowerCase()) {
    out += map[ch] ?? ch;
  }
  return out;
}

function transliterateCyrToLat(str: string): string {
  let out = '';
  for (const ch of str.toLowerCase()) {
    out += CYR_TRANSLIT[ch] ?? ch;
  }
  return out;
}

function damerauLevenshteinAtMost1(a: string, b: string): boolean {
  if (a === b) return true;
  const la = a.length;
  const lb = b.length;
  if (Math.abs(la - lb) > 1) return false;

  if (la === lb) {
    let diff = 0;
    let firstDiff = -1;
    for (let i = 0; i < la; i++) {
      if (a[i] !== b[i]) {
        diff++;
        if (firstDiff === -1) firstDiff = i;
        else if (diff === 2 && i === firstDiff + 1 && a[firstDiff] === b[i] && a[i] === b[firstDiff]) {
          // Single adjacent transposition allowed as edit distance 1
          continue;
        } else if (diff > 1) {
          return false;
        }
      }
    }
    return diff <= 2 && (diff <= 1 || a[firstDiff] === b[firstDiff + 1]);
  }

  const shorter = la < lb ? a : b;
  const longer = la < lb ? b : a;
  let i = 0;
  let j = 0;
  let skipped = false;
  while (i < shorter.length && j < longer.length) {
    if (shorter[i] === longer[j]) {
      i++;
      j++;
    } else {
      if (skipped) return false;
      skipped = true;
      j++;
    }
  }
  return true;
}

export function buildGameSearchIndex(g: any): GameSearchIndex {
  const displayTitle = getDisplayTitle(g);
  const cleanLower = (g.cleanTitle || g.rawName || '').toLowerCase();
  const steamLower = (g.steamTitle || '').toLowerCase();
  const titleLower = (displayTitle || cleanLower).toLowerCase();

  const titleNorm = normalizeSearchText(`${cleanLower} ${steamLower}`);
  const collapsedTitle = titleNorm.replace(/\s+/g, '');
  const titleTokens = Array.from(new Set(titleNorm.split(' ').filter(Boolean)));

  const genres = Array.isArray(g.genres) ? g.genres.join(' ') : '';
  const tags = Array.isArray(g.tags) ? g.tags.join(' ') : '';
  const publishers = Array.isArray(g.publishers) ? g.publishers.join(' ') : '';
  const variants = Array.isArray(g.variants)
    ? g.variants.map((v: any) => `${v?.rawName || ''} ${v?.torrentSource || ''}`).join(' ')
    : '';
  const metaCorpus = normalizeSearchText(`${genres} ${tags} ${publishers} ${variants}`);
  const metaTokens = Array.from(new Set(metaCorpus.split(' ').filter(Boolean)));

  return {
    titleLower,
    steamTitleLower: steamLower,
    titleNorm,
    collapsedTitle,
    titleTokens,
    metaCorpus,
    metaTokens
  };
}

export function prepareSearchQuery(rawQuery: string): PreparedSearchQuery | null {
  const trimmed = rawQuery.trim();
  if (!trimmed) return null;

  const rawLower = trimmed.toLowerCase();
  const normQuery = normalizeSearchText(trimmed);
  const collapsedQuery = normQuery.replace(/\s+/g, '');

  const rawTokens = normQuery.split(' ').filter(Boolean);
  const tokens: SearchTokenVariants[] = rawTokens.map((tok) => {
    const vars = new Set<string>([tok]);
    const layoutSwapped = normalizeSearchText(swapKeyboardLayout(tok));
    if (layoutSwapped && layoutSwapped !== tok) {
      vars.add(layoutSwapped);
    }
    if (/[а-яё]/i.test(tok)) {
      const alias = RU_ALIASES[tok];
      if (alias) vars.add(alias);
      const tr = transliterateCyrToLat(tok);
      if (tr && tr !== tok) vars.add(tr);
    }
    if (ACRONYMS[tok]) {
      vars.add(ACRONYMS[tok]);
    }
    return { raw: tok, variants: Array.from(vars) };
  });

  const expandedPhrases: string[] = [];
  const swappedWhole = normalizeSearchText(swapKeyboardLayout(trimmed));
  if (swappedWhole && swappedWhole !== normQuery) {
    expandedPhrases.push(swappedWhole);
  }
  if (ACRONYMS[normQuery]) {
    expandedPhrases.push(ACRONYMS[normQuery]);
  }
  if (RU_ALIASES[normQuery]) {
    expandedPhrases.push(RU_ALIASES[normQuery]);
  }
  if (/[а-яё]/i.test(normQuery)) {
    const trWhole = normalizeSearchText(transliterateCyrToLat(normQuery));
    if (trWhole && trWhole !== normQuery) {
      expandedPhrases.push(trWhole);
    }
  }

  return {
    rawLower,
    normQuery,
    collapsedQuery,
    tokens,
    expandedPhrases
  };
}

/**
 * Returns relevance score > 0 if game matches the prepared query, or 0 if it does not match.
 */
export function scoreGameSearch(idx: GameSearchIndex, pq: PreparedSearchQuery): number {
  const { rawLower, normQuery, collapsedQuery, tokens, expandedPhrases } = pq;

  // 1. Direct exact/prefix hits on display or Steam title
  if (idx.titleLower === rawLower || idx.steamTitleLower === rawLower) {
    return 1000;
  }
  if (idx.titleNorm === normQuery && normQuery !== '') {
    return 950;
  }
  if (idx.titleLower.startsWith(rawLower) || idx.steamTitleLower.startsWith(rawLower)) {
    return 820;
  }
  if (normQuery && idx.titleNorm.startsWith(normQuery)) {
    return 780;
  }
  if (collapsedQuery.length >= 3 && idx.collapsedTitle.includes(collapsedQuery)) {
    return 720;
  }

  // 2. Direct substring match in normalized title
  if (normQuery && idx.titleNorm.includes(normQuery)) {
    return 650;
  }

  // 3. Expanded phrases (layout fix, full acronym, Russian alias, translit)
  for (const phrase of expandedPhrases) {
    if (idx.titleNorm.includes(phrase)) {
      return 520;
    }
  }

  // 4. Token-by-token AND matching across title first, then metadata/variants
  if (tokens.length === 0) return 0;

  let allInTitle = true;
  let usedFuzzy = false;
  let usedAlias = false;

  for (const t of tokens) {
    let matchedTitle = false;
    for (const v of t.variants) {
      if (v.includes(' ')) {
        if (idx.titleNorm.includes(v)) {
          matchedTitle = true;
          usedAlias = true;
          break;
        }
      } else if (idx.titleTokens.some((tt) => tt.startsWith(v) || tt.includes(v))) {
        matchedTitle = true;
        if (v !== t.raw) usedAlias = true;
        break;
      }
    }

    if (!matchedTitle && t.raw.length >= 5) {
      for (const tt of idx.titleTokens) {
        if (Math.abs(tt.length - t.raw.length) <= 1 && damerauLevenshteinAtMost1(tt, t.raw)) {
          matchedTitle = true;
          usedFuzzy = true;
          break;
        }
      }
    }

    if (!matchedTitle) {
      allInTitle = false;
      break;
    }
  }

  if (allInTitle) {
    if (usedFuzzy) return 260;
    if (usedAlias) return 380;
    return 480;
  }

  // 5. Fallback: all tokens present across combined title + metadata/variants corpus
  for (const t of tokens) {
    let matchedAny = false;
    for (const v of t.variants) {
      if (idx.titleNorm.includes(v) || idx.metaCorpus.includes(v)) {
        matchedAny = true;
        break;
      }
    }
    if (!matchedAny && t.raw.length >= 5) {
      for (const wt of idx.titleTokens) {
        if (damerauLevenshteinAtMost1(wt, t.raw)) {
          matchedAny = true;
          break;
        }
      }
      if (!matchedAny) {
        for (const mt of idx.metaTokens) {
          if (damerauLevenshteinAtMost1(mt, t.raw)) {
            matchedAny = true;
            break;
          }
        }
      }
    }
    if (!matchedAny) {
      return 0;
    }
  }

  return 160;
}
