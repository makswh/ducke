import { describe, it, expect } from 'vitest';
import {
  prepareStorefrontPool,
  pickFromPrepared,
  pickCategoryFromPrepared,
  filterGamesByCategory,
  isGamepadFriendly
} from './storefrontHelpers';
import type { GameEntity } from '../types/game';

const sampleGames: GameEntity[] = [
  {
    id: 1,
    rawName: 'RPG Legend',
    cleanTitle: 'RPG Legend',
    searchTitle: 'rpg legend',
    remotePath: '',
    sizeBytes: 5 * 1024 * 1024 * 1024,
    sizeDisplay: '5 GB',
    isDirectory: false,
    isCollection: false,
    parentPath: '',
    steamAppId: 1001,
    steamSynced: true,
    genres: ['RPG'],
    tags: ['Story Rich'],
    controllerSupport: 'full',
    reviewPercent: 95,
    totalReviews: 5000,
    uploadDate: '2026-02-01'
  },
  {
    id: 2,
    rawName: 'Action Hero',
    cleanTitle: 'Action Hero',
    searchTitle: 'action hero',
    remotePath: '',
    sizeBytes: 25 * 1024 * 1024 * 1024,
    sizeDisplay: '25 GB',
    isDirectory: false,
    isCollection: false,
    parentPath: '',
    steamAppId: 1002,
    steamSynced: true,
    genres: ['Action'],
    tags: ['Shooter'],
    controllerSupport: 'none',
    reviewPercent: 88,
    totalReviews: 2000,
    uploadDate: '2026-01-15'
  }
];

describe('storefrontHelpers', () => {
  it('prepares buckets and picks deduplicated slices', () => {
    const pool = prepareStorefrontPool(sampleGames);
    expect(pool.items.length).toBe(2);
    expect(pool.byGamepad.length).toBe(1);
    expect(pool.byCompact.length).toBe(1);

    const seenIds = new Set<number>();
    const top = pickFromPrepared(pool.byQuality, 1, seenIds, new Set());
    expect(top.map((g) => g.id)).toEqual([1]);

    const next = pickFromPrepared(pool.byQuality, 2, seenIds, new Set());
    expect(next.map((g) => g.id)).toEqual([2]);
  });

  it('filters categories and detects gamepad friendliness', () => {
    const pool = prepareStorefrontPool(sampleGames);
    expect(pickCategoryFromPrepared(pool, ['rpg'], 10).map((g) => g.id)).toEqual([1]);
    expect(filterGamesByCategory(sampleGames, 'action').games.map((g) => g.id)).toEqual([2]);
    expect(isGamepadFriendly(sampleGames[0])).toBe(true);
    expect(isGamepadFriendly(sampleGames[1])).toBe(false);
  });
});
