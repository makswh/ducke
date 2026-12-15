/**
 * Utility functions for parsing and comparing dates across Ducke catalogs,
 * favorites, download histories, and game variants.
 */

/**
 * Parses date string or number into Unix epoch milliseconds.
 * Handles ISO-8601, SQLite DATETIME ('YYYY-MM-DD HH:MM:SS'), DD.MM.YYYY / DD/MM/YYYY,
 * Unix epoch, and Steam textual dates ('12 Oct, 2023', 'Oct 2023', '2023').
 */
export function parseDateToMs(dateStr?: string | number | null): number {
  if (dateStr === undefined || dateStr === null || dateStr === '') return 0;

  if (typeof dateStr === 'number') {
    return dateStr < 1e11 ? dateStr * 1000 : dateStr;
  }

  const s = String(dateStr).trim();
  if (!s) return 0;

  // Handle SQLite standard format "YYYY-MM-DD HH:MM:SS" (stored in UTC)
  if (/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/.test(s)) {
    const t = Date.parse(s.replace(' ', 'T') + 'Z');
    if (!isNaN(t)) return t;
  }

  // Handle DD.MM.YYYY or DD/MM/YYYY or DD-MM-YYYY
  const dmy = s.match(/^(\d{2})[./-](\d{2})[./-](\d{4})(?:\s+(\d{2}):(\d{2})(?::(\d{2}))?)?$/);
  if (dmy) {
    const day = parseInt(dmy[1], 10);
    const month = parseInt(dmy[2], 10) - 1;
    const year = parseInt(dmy[3], 10);
    const hour = dmy[4] ? parseInt(dmy[4], 10) : 0;
    const min = dmy[5] ? parseInt(dmy[5], 10) : 0;
    const sec = dmy[6] ? parseInt(dmy[6], 10) : 0;
    const t = Date.UTC(year, month, day, hour, min, sec);
    if (!isNaN(t)) return t;
  }

  // Handle standard ISO or RFC formats
  const parsed = Date.parse(s);
  if (!isNaN(parsed)) return parsed;

  // Fallback: extract 4-digit year (1970 - 2035)
  const yearMatch = s.match(/\b(19\d\d|20\d\d)\b/);
  if (yearMatch) {
    return new Date(parseInt(yearMatch[1], 10), 0, 1).getTime();
  }

  return 0;
}

function getMaxUploadTimeMs(g: any): number {
  let maxUpload = parseDateToMs(g?.uploadDate);
  if (Array.isArray(g?.variants)) {
    for (const v of g.variants) {
      const vt = parseDateToMs(v?.uploadDate);
      if (vt > maxUpload) maxUpload = vt;
    }
  }
  return maxUpload;
}

function getMaxCreatedTimeMs(g: any): number {
  let maxCreated = parseDateToMs(g?.createdAt);
  if (Array.isArray(g?.variants)) {
    for (const v of g.variants) {
      const vt = parseDateToMs(v?.createdAt);
      if (vt > maxCreated) maxCreated = vt;
    }
  }
  return maxCreated;
}

/**
 * Returns the timestamp of when the game was added/published in its source.
 * Prioritizes source uploadDate (including merged variants) so initial DB import timestamps
 * do not flatten historical dates, then falls back to DB createdAt and game id.
 */
export function getGameAddedTime(g: any): number {
  if (!g) return 0;
  const maxUpload = getMaxUploadTimeMs(g);
  if (maxUpload > 0) return maxUpload;

  const maxCreated = getMaxCreatedTimeMs(g);
  if (maxCreated > 0) return maxCreated;

  return Number(g.id) || 0;
}

/**
 * Returns the timestamp of the latest release/update in the JSON/remote source.
 * Intentionally ignores DB internal updatedAt (which gets bumped on metadata sync & bulk upserts)
 * so older games enriched later do not jump ahead of genuinely recent JSON source updates.
 */
export function getGameUpdatedTime(g: any): number {
  if (!g) return 0;
  const maxUpload = getMaxUploadTimeMs(g);
  if (maxUpload > 0) return maxUpload;

  const maxCreated = getMaxCreatedTimeMs(g);
  if (maxCreated > 0) return maxCreated;

  return Number(g.id) || 0;
}

/**
 * Returns the timestamp or year of the Steam official release date.
 */
export function getGameReleaseTime(g: any): number {
  if (!g) return 0;
  if (g._releaseYear !== undefined && g._releaseYear !== null) {
    return new Date(g._releaseYear, 0, 1).getTime();
  }
  return parseDateToMs(g.releaseDate);
}
