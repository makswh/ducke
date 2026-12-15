/**
 * Title utilities for Ducke
 * Resolves clean, human-readable display titles from Steam metadata or cleaned release names.
 */

export function isPlaceholderTitle(title: string | null | undefined): boolean {
  if (!title) return true;
  const t = title.trim();
  return t === '' || /^Steam App \d+$/i.test(t);
}

/**
 * Strips release junk, scene tags, versions, years, repackers, languages, and size markers
 * from raw torrent or crawler names while preserving dotted initialisms (S.T.A.L.K.E.R., L.A.).
 */
export function cleanTorrentTitle(rawTitle: string): string {
  if (!rawTitle) return '';
  let s = rawTitle.trim();

  // 1. Collapse spaced initialisms like "S T A L K E R" -> "S.T.A.L.K.E.R."
  s = s.replace(/\b([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\b/g, '$1.$2.$3.$4.$5.$6.$7.');
  s = s.replace(/\b([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\b/g, '$1.$2.$3.$4.$5.$6.');
  s = s.replace(/\b([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\b/g, '$1.$2.$3.$4.$5.');
  s = s.replace(/\b([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\s+([A-Za-zА-Яа-я])\b/g, '$1.$2.$3.$4.');

  // 2. Strip square brackets [ ... ]
  s = s.replace(/\[[^\]]*\]/g, ' ');

  // 3. Strip years in parentheses (2019) or (2003-2020)
  s = s.replace(/\(\s*\d{4}(?:\s*[-–—/]\s*\d{4})?\s*\)/g, ' ');

  // 4. Strip release notes in parentheses
  s = s.replace(/\((?:repack|rip|версия|от|by|portable|gog|pc|[\d.,\s/\\+-]+)[^\)]*\)/gi, ' ');

  // 5. Dual titles e.g. "Сибирь 3 / Syberia 3" -> prefer Latin segment when left is pure Cyrillic and right has Latin
  if (s.includes(' / ')) {
    const parts = s.split(' / ').map((p) => p.trim()).filter(Boolean);
    if (parts.length >= 2 && parts[0].length >= 2) {
      const leftCyr = /[а-яё]/i.test(parts[0]) && !/[a-z]/i.test(parts[0]);
      const rightLat = /[a-z]/i.test(parts[1]);
      s = leftCyr && rightLat ? parts[1] : parts[0];
    }
  } else if (s.includes(' | ')) {
    const parts = s.split(' | ').map((p) => p.trim()).filter(Boolean);
    if (parts.length >= 2 && parts[0].length >= 2) {
      s = parts[0];
    }
  }

  // 6. Strip version markers (v 1 3 3, build 1234, etc.)
  s = s.replace(/\b(?:v\s*\d+([._\s]\d+)*|build\s*\d+|patch\s*\d+|update\s*\d*|hotfix)\b/gi, ' ');

  // 7. Strip release wrapper authors & scene groups (never stripping real title words like origins/world/legacy)
  s = s.replace(/\b(?:от|by)\s+[\p{L}\p{N}_]+\b/giu, ' ');
  s = s.replace(/\b(?:repack|репак|rip|рип|portable|unpacked|steamrip|gog|xatab|fitgirl|dodi|decepticon|elamigos|codex|empress|tenoke|rune|fairlight|skidrow|plaza|razor1911|hardwaremining|wanterlude|selezen|necros|dixen\d*|yaroslav\d*|exrow|pioneer|cdman|voices\d*|fenixx|canek\d*|chupacabra|serega(?:\s*lus)?|multi\d*)\b/gi, ' ');

  // 8. Strip trailing platform markers and size tags (including GiB/MiB/TiB)
  s = s.replace(/\s*\b(pc|mac|linux|win|windows)\s*$/gi, ' ');
  s = s.replace(/(?:[\s\-_]+)?(?:\[|\()?(\d+([.,]\d+)?\s*(?:tib|gib|mib|kib|gb|mb|tb|kb|гб|мб|тб|g|m|t))(?:\)|\])?$/gi, ' ');

  // 9. Strip curly braces and boundary separators
  s = s.replace(/[\{\}]/g, ' ');
  s = s.replace(/^[\s\-_:/\\|]+|[\s\-_:/\\|]+$/g, '');

  return s.replace(/\s+/g, ' ').trim();
}

/**
 * Returns the best display title for a game entity:
 * - Official Steam title if available (and not a placeholder)
 * - Otherwise, backend cleanTitle or cleaned release name
 */
export function getDisplayTitle(g: any): string {
  if (!g) return '';
  if (!isPlaceholderTitle(g.steamTitle)) {
    return g.steamTitle.trim();
  }
  if (g.cleanTitle && g.cleanTitle.trim() !== '') {
    return g.cleanTitle.trim();
  }
  return cleanTorrentTitle(g.rawName || '');
}

/**
 * Strips editorial/press metadata, author watermarks, and source tags from compilation titles
 */
export function cleanCompilationTitle(rawTitle: string | null | undefined): string {
  if (!rawTitle) return '';
  let s = rawTitle.trim();

  s = s
    .replace(/\s*[\(\[\{]?\s*(?:по\s+версии|по\s+мнению|от\s+редакции|выбор\s+редакции|редакция|выбор)?\s*stopgame(?:\.ru)?\s*[\)\]\}]?/gi, ' ')
    .replace(/\s*[\-–—|•:]\s*stopgame(?:\.ru)?.*$/gi, ' ')
    .replace(/^stopgame(?:\.ru)?\s*[\-–—|•:]\s*/gi, ' ')
    .replace(/^(?:подборка|от\s+редакции|пресса|выбор\s+редакции)\s*:\s*/gi, ' ')
    .replace(/\bstopgame(?:\.ru)?\b/gi, ' ');

  s = s.replace(/^[\s\-–—|•:.,]+|[\s\-–—|•:.,]+$/g, '');
  s = s.replace(/\s+/g, ' ').trim();

  return s || rawTitle.trim();
}
