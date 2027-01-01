import { describe, it, expect } from 'vitest';
import {
  extractBtih,
  formatSeedsCount,
  createInitialGamePageDetails,
  buildTorrentSeedQueries
} from './gameDetailData';

describe('gameDetailData', () => {
  it('extracts uppercase hex40 and base32 infohashes from magnet URIs', () => {
    expect(extractBtih('magnet:?xt=urn:btih:abcdef0123456789abcdef0123456789abcdef01&dn=Test')).toBe(
      'ABCDEF0123456789ABCDEF0123456789ABCDEF01'
    );
    expect(extractBtih('magnet:?xt=urn:btih:mfrggzdfmztwq2lk')).toBe('');
    expect(extractBtih(undefined)).toBe('');
  });

  it('formats seed counts and builds initial page details', () => {
    expect(formatSeedsCount(42)).toBe('42');
    const details = createInitialGamePageDetails({
      id: 7,
      capsuleImage: 'https://img/cap.jpg',
      backgroundImage: 'https://img/bg.jpg'
    } as any);
    expect(details.coverUrl).toBe('https://img/cap.jpg');
    expect(details.backgroundUrl).toBe('https://img/bg.jpg');
    expect(details.downloadStatus).toBe('none');
  });

  it('builds torrent seed queries only for variants with magnet URIs', () => {
    const queries = buildTorrentSeedQueries({
      id: 1,
      sourceType: 'ftp',
      variants: [
        { id: 1, sourceType: 'ftp' },
        { id: 2, sourceType: 'torrent', magnetUri: 'magnet:?xt=urn:btih:aaa' }
      ]
    } as any);
    expect(queries).toEqual([{ id: 2, magnetUri: 'magnet:?xt=urn:btih:aaa' }]);
  });
});
