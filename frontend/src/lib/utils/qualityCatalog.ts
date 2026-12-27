import type { ShareDTO } from '../types/community';
import type { Score } from './quality';

export function pickSources(
  shares: ShareDTO[],
  scores: Record<string, Score>,
  sort: string,
  threshold: number,
  trait: string
) {
  const grouped = new Map<string, ShareDTO>();
  for (const share of shares) {
    const score = scores[share.shareId];
    if (threshold && (!score?.Count || score.Stars < threshold)) continue;
    if (trait && !score?.Traits?.[trait]) continue;
    const key = share.manifestHash || share.shareId;
    const prior = grouped.get(key);
    if (!prior || (score?.Rank ?? 0) > (scores[prior.shareId]?.Rank ?? 0)) {
      grouped.set(key, share);
    }
  }

  const result = [...grouped.values()];
  if (!sort) return result;
  const value = (s?: Score) => s?.Count ? (sort === 'quality' ? s.Quality : s.Count) : -1;
  return result.sort((a, b) => {
    const x = scores[a.shareId], y = scores[b.shareId];
    return value(y) - value(x) || (y?.Count || 0) - (x?.Count || 0) || a.shareId.localeCompare(b.shareId);
  });
}
