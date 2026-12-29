import test from 'node:test';
import assert from 'node:assert/strict';
import { pickSources } from '../src/lib/utils/qualityCatalog.ts';
import {
  normalizeShareCategory,
  formatShareMetaSummary,
  getShareMetaEntries,
  buildSubcategoryList,
  buildCategoryOverview,
  filterAndSortCatalogShares
} from '../src/lib/utils/communityCatalog.ts';

test('normalizeShareCategory handles explicit, legacy steamAppId, and fallback', () => {
  assert.equal(normalizeShareCategory('video', 0), 'video');
  assert.equal(normalizeShareCategory('SOFTWARE', 0), 'software');
  assert.equal(normalizeShareCategory('', 730), 'game');
  assert.equal(normalizeShareCategory('', 0), 'other');
  assert.equal(normalizeShareCategory('unknown', 0), 'other');
});

test('formatShareMetaSummary prioritizes category-relevant fields', () => {
  assert.equal(
    formatShareMetaSummary({ category: 'video', meta: { year: '2024', quality: '4K', format: 'MKV' } }),
    '2024 · 4K'
  );
  assert.equal(
    formatShareMetaSummary({ category: 'software', meta: { platform: 'Windows', softwareType: 'Portable' } }),
    'Windows · Portable'
  );
  assert.equal(
    formatShareMetaSummary({ category: 'music', meta: { artist: 'Daft Punk', format: 'FLAC' } }),
    'Daft Punk · FLAC'
  );
  assert.equal(
    formatShareMetaSummary({ category: 'other', version: 'v2.1', tags: ['Archive'] }),
    'v2.1 · Archive'
  );
});

test('getShareMetaEntries orders known category fields before extras', () => {
  const entries = getShareMetaEntries({
    category: 'books',
    meta: { note: 'Color scan', format: 'PDF', author: 'Frank Herbert' }
  });
  assert.deepEqual(
    entries.map((e) => e.key),
    ['author', 'format', 'note']
  );
  assert.equal(entries[0].label, 'Автор');
});

test('filterAndSortCatalogShares filters by category, availability, meta search, and sorts', () => {
  const shares = [
    {
      shareId: 'g1',
      roomId: 'r1',
      title: 'Hades II',
      description: '',
      version: 'v1.0',
      tags: ['roguelike'],
      category: 'game',
      steamAppId: 1145350,
      totalBytes: 500,
      onlineSeeders: 3,
      isOwner: true,
      localPath: 'C:/games/hades2',
      updatedAt: 100
    },
    {
      shareId: 'v1',
      roomId: 'r1',
      title: 'Dune Part Two',
      description: 'Sci-fi',
      version: '',
      tags: ['4k'],
      category: 'video',
      meta: { year: '2024', quality: '4K' },
      steamAppId: 0,
      totalBytes: 9000,
      onlineSeeders: 5,
      isOwner: false,
      localPath: '',
      updatedAt: 200
    },
    {
      shareId: 's1',
      roomId: 'r1',
      title: '7-Zip',
      description: 'Archiver',
      version: '24.09',
      tags: ['portable'],
      category: 'software',
      meta: { platform: 'Windows', softwareType: 'Portable' },
      steamAppId: 0,
      totalBytes: 20,
      onlineSeeders: 0,
      isOwner: true,
      localPath: 'C:/tools/7z',
      updatedAt: 300
    }
  ];

  const base = {
    shares,
    scores: {
      g1: { Stars: 4.9, Count: 10, Reviews: 2 },
      v1: { Stars: 4.5, Count: 25, Reviews: 4 }
    },
    category: '',
    availability: 'all',
    selectedTag: '',
    search: '',
    sort: 'newest',
    threshold: 0,
    trait: '',
    qualityPicker: pickSources
  };

  assert.deepEqual(
    filterAndSortCatalogShares({ ...base, category: 'video' }).map((s) => s.shareId),
    ['v1']
  );
  assert.deepEqual(
    filterAndSortCatalogShares({ ...base, availability: 'online' }).map((s) => s.shareId),
    ['v1', 'g1']
  );
  assert.deepEqual(
    filterAndSortCatalogShares({ ...base, availability: 'downloaded' }).map((s) => s.shareId),
    ['s1', 'g1']
  );
  assert.deepEqual(
    filterAndSortCatalogShares({ ...base, availability: 'mine' }).map((s) => s.shareId),
    ['s1', 'g1']
  );
  assert.deepEqual(
    filterAndSortCatalogShares({ ...base, search: 'portable' }).map((s) => s.shareId),
    ['s1']
  );
  assert.deepEqual(
    filterAndSortCatalogShares({ ...base, sort: 'size' }).map((s) => s.shareId),
    ['v1', 'g1', 's1']
  );
  assert.deepEqual(
    filterAndSortCatalogShares({ ...base, sort: 'seeders' }).map((s) => s.shareId),
    ['v1', 'g1', 's1']
  );
  assert.deepEqual(
    filterAndSortCatalogShares({ ...base, sort: 'title' }).map((s) => s.shareId),
    ['s1', 'v1', 'g1']
  );
  assert.deepEqual(
    filterAndSortCatalogShares({ ...base, sort: 'count' }).map((s) => s.shareId),
    ['v1', 'g1', 's1']
  );
});

test('buildCategoryOverview puts non-empty categories first and includes all 7', () => {
  const shares = [
    { shareId: 'v1', category: 'video', totalBytes: 1000, onlineSeeders: 2, meta: { subcategory: 'Фильмы' } },
    { shareId: 'v2', category: 'video', totalBytes: 500, onlineSeeders: 1, meta: { subcategory: 'Сериалы' } },
    { shareId: 'v3', category: 'video', totalBytes: 300, onlineSeeders: 1, meta: { subcategory: 'Авторское' } },
    { shareId: 'b1', category: 'books', totalBytes: 200, onlineSeeders: 1, meta: {} }
  ];

  const overview = buildCategoryOverview(shares);
  assert.equal(overview.length, 7);
  assert.equal(overview[0].def.id, 'video');
  assert.equal(overview[0].count, 3);
  assert.equal(overview[0].totalBytes, 1800);
  assert.equal(overview[0].onlineSeeders, 4);
  assert.deepEqual(
    overview[0].subcategories.map((sc) => sc.name),
    ['Фильмы', 'Сериалы', 'Авторское']
  );
  assert.equal(overview[1].def.id, 'books');
  assert.equal(overview[1].count, 1);
  assert.equal(overview[2].count, 0);

  const subs = buildSubcategoryList(shares, 'video');
  assert.deepEqual(subs.map((sc) => sc.name), ['Фильмы', 'Сериалы', 'Авторское']);

  const filtered = filterAndSortCatalogShares({
    shares,
    scores: {},
    category: 'video',
    subcategory: 'Сериалы',
    availability: 'all',
    selectedTag: '',
    search: '',
    sort: 'newest',
    threshold: 0,
    trait: ''
  });
  assert.deepEqual(filtered.map((s) => s.shareId), ['v2']);
});
