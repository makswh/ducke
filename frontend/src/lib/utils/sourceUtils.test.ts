import { describe, it, expect } from 'vitest';
import {
  isGameDDL,
  isGameTorrent,
  matchesSourceFilter,
  matchesDownloadRecordSource
} from './sourceUtils';

describe('sourceUtils', () => {
  it('detects torrent, DDL, and FTP sources across primary and variants', () => {
    const torrentWithDDLVariant = {
      sourceType: 'torrent',
      variants: [
        { sourceType: 'torrent' },
        { sourceType: 'ddl', hosters: ['PixelDrain'] }
      ]
    };
    expect(isGameTorrent(torrentWithDDLVariant)).toBe(true);
    expect(isGameDDL(torrentWithDDLVariant)).toBe(false);
    expect(matchesSourceFilter(torrentWithDDLVariant, 'torrent')).toBe(true);
    expect(matchesSourceFilter(torrentWithDDLVariant, 'ddl')).toBe(true);
    expect(matchesSourceFilter(torrentWithDDLVariant, 'ftp')).toBe(false);
  });

  it('matches download record source filters', () => {
    expect(matchesDownloadRecordSource({ isDdl: true, isTorrent: false }, 'ddl')).toBe(true);
    expect(matchesDownloadRecordSource({ isDdl: false, isTorrent: true }, 'torrent')).toBe(true);
    expect(matchesDownloadRecordSource({ isDdl: false, isTorrent: false }, 'ftp')).toBe(true);
    expect(matchesDownloadRecordSource({ isDdl: false, isTorrent: true }, 'ddl')).toBe(false);
  });
});
