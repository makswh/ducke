export type NavDirection = 'UP' | 'DOWN' | 'LEFT' | 'RIGHT';

export interface SpatialRect {
  left: number;
  top: number;
  width: number;
  height: number;
}

export interface SpatialCandidate {
  id: string;
  rect: SpatialRect;
  sameZone: boolean;
}

/**
 * Pure spatial navigation scorer for directional D-pad / arrow movement.
 * Weights perpendicular drift higher (2.2x) so focus stays aligned along
 * rows/columns, and slightly prefers staying inside the current nav zone (0.72x).
 */
export function pickBestSpatialCandidate(
  currentRect: SpatialRect,
  candidates: SpatialCandidate[],
  direction: NavDirection
): string | null {
  const cx = currentRect.left + currentRect.width / 2;
  const cy = currentRect.top + currentRect.height / 2;

  let bestId: string | null = null;
  let minDistance = Infinity;

  for (const candidate of candidates) {
    const { rect, sameZone, id } = candidate;
    const dx = rect.left + rect.width / 2 - cx;
    const dy = rect.top + rect.height / 2 - cy;

    let isCandidate = false;
    switch (direction) {
      case 'UP':
        isCandidate = dy < -4;
        break;
      case 'DOWN':
        isCandidate = dy > 4;
        break;
      case 'LEFT':
        isCandidate = dx < -4;
        break;
      case 'RIGHT':
        isCandidate = dx > 4;
        break;
    }
    if (!isCandidate) continue;

    let distance =
      direction === 'UP' || direction === 'DOWN'
        ? Math.abs(dy) + Math.abs(dx) * 2.2
        : Math.abs(dx) + Math.abs(dy) * 2.2;

    if (sameZone) {
      distance *= 0.72;
    }

    if (distance < minDistance) {
      minDistance = distance;
      bestId = id;
    }
  }

  return bestId;
}
