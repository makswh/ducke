import { describe, it, expect } from 'vitest';
import {
  buildGameSearchIndex,
  prepareSearchQuery,
  scoreGameSearch
} from './searchEngine';

describe('searchEngine', () => {
  const games = [
    {
      id: 1,
      cleanTitle: 'The Witcher III: Wild Hunt',
      steamTitle: 'The Witcher 3: Wild Hunt',
      genres: ['RPG'],
      tags: ['Open World', 'Story Rich']
    },
    {
      id: 2,
      cleanTitle: 'Cyberpunk 2077',
      genres: ['RPG'],
      tags: ['Cyberpunk', 'Sci-fi']
    },
    {
      id: 3,
      cleanTitle: 'Grand Theft Auto V',
      genres: ['Action'],
      tags: ['Open World']
    }
  ].map((g) => ({ game: g, index: buildGameSearchIndex(g) }));

  const findIds = (query: string) => {
    const pq = prepareSearchQuery(query);
    if (!pq) return [];
    return games
      .map((entry) => ({ id: entry.game.id, score: scoreGameSearch(entry.index, pq) }))
      .filter((r) => r.score > 0)
      .sort((a, b) => b.score - a.score)
      .map((r) => r.id);
  };

  it('matches Russian aliases, keyboard layout swaps, acronyms, Roman numerals, and typos', () => {
    expect(findIds('ведьмак')).toContain(1);
    expect(findIds('сниукзгтл')).toContain(2);
    expect(findIds('gta')).toContain(3);
    expect(findIds('witcher 3')).toContain(1);
    expect(findIds('cybrepunk')).toContain(2);
  });

  it('ranks exact title matches above fuzzy matches', () => {
    const pqExact = prepareSearchQuery('Cyberpunk 2077')!;
    const pqFuzzy = prepareSearchQuery('cybrepunk')!;
    expect(scoreGameSearch(games[1].index, pqExact)).toBeGreaterThan(
      scoreGameSearch(games[1].index, pqFuzzy)
    );
  });
});
