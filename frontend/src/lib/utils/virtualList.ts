export interface VirtualLinearRange {
  startIndex: number;
  endIndex: number;
  offsetY: number;
  totalHeight: number;
}

export interface VirtualGridRange {
  startRow: number;
  endRow: number;
  startIndex: number;
  endIndex: number;
  offsetY: number;
  totalHeight: number;
  rowTotalHeight: number;
}

/**
 * Computes the visible slice for a fixed-height vertical virtual list.
 */
export function computeFixedVirtualRange(
  totalItems: number,
  itemHeight: number,
  scrollTop: number,
  viewportHeight: number,
  overscan = 6
): VirtualLinearRange {
  if (totalItems <= 0 || itemHeight <= 0) {
    return { startIndex: 0, endIndex: 0, offsetY: 0, totalHeight: 0 };
  }
  const safeScroll = Math.max(0, scrollTop);
  const safeViewport = Math.max(1, viewportHeight);
  const safeOverscan = Math.max(0, Math.floor(overscan));

  const startIndex = Math.max(0, Math.floor(safeScroll / itemHeight) - safeOverscan);
  const endIndex = Math.min(totalItems, Math.ceil((safeScroll + safeViewport) / itemHeight) + safeOverscan);

  return {
    startIndex,
    endIndex,
    offsetY: startIndex * itemHeight,
    totalHeight: totalItems * itemHeight
  };
}

/**
 * Computes the visible row and item slice for a uniform virtual CSS grid.
 */
export function computeVirtualGridRange(
  totalItems: number,
  columnCount: number,
  cardHeight: number,
  gap: number,
  scrollTop: number,
  viewportHeight: number,
  overscanRows = 3
): VirtualGridRange {
  const cols = Math.max(1, Math.floor(columnCount));
  const safeGap = Math.max(0, gap);
  const safeCardHeight = Math.max(1, cardHeight);
  const rowTotalHeight = safeCardHeight + safeGap;

  if (totalItems <= 0) {
    return {
      startRow: 0,
      endRow: -1,
      startIndex: 0,
      endIndex: 0,
      offsetY: 0,
      totalHeight: 0,
      rowTotalHeight
    };
  }

  const totalRows = Math.ceil(totalItems / cols);
  const totalHeight = totalRows * rowTotalHeight - safeGap;
  const safeScroll = Math.max(0, scrollTop);
  const safeViewport = Math.max(1, viewportHeight);
  const safeOverscan = Math.max(0, Math.floor(overscanRows));

  const startRow = Math.max(0, Math.floor(safeScroll / rowTotalHeight) - safeOverscan);
  const endRow = Math.min(
    totalRows - 1,
    Math.ceil((safeScroll + safeViewport) / rowTotalHeight) + safeOverscan
  );

  return {
    startRow,
    endRow,
    startIndex: startRow * cols,
    endIndex: Math.min(totalItems, (endRow + 1) * cols),
    offsetY: startRow * rowTotalHeight,
    totalHeight,
    rowTotalHeight
  };
}

/**
 * Computes the visible slice for a variable-height vertical virtual list.
 */
export function computeVariableVirtualRange(
  totalItems: number,
  getHeight: (index: number) => number,
  scrollTop: number,
  viewportHeight: number,
  overscan = 5
): VirtualLinearRange {
  if (totalItems <= 0) {
    return { startIndex: 0, endIndex: 0, offsetY: 0, totalHeight: 0 };
  }

  const safeScroll = Math.max(0, scrollTop);
  const safeViewport = Math.max(1, viewportHeight);
  const viewportBottom = safeScroll + safeViewport;
  const safeOverscan = Math.max(0, Math.floor(overscan));

  const offsets = new Float64Array(totalItems + 1);
  for (let i = 0; i < totalItems; i++) {
    offsets[i + 1] = offsets[i] + Math.max(1, getHeight(i));
  }
  const totalHeight = offsets[totalItems];

  // Binary search for the first item whose bottom >= safeScroll
  let lo = 0;
  let hi = totalItems - 1;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (offsets[mid + 1] < safeScroll) lo = mid + 1;
    else hi = mid;
  }
  const firstVisible = lo;

  // Binary search for the last item whose top <= viewportBottom
  lo = firstVisible;
  hi = totalItems - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (offsets[mid] <= viewportBottom) lo = mid;
    else hi = mid - 1;
  }
  const lastVisible = lo;

  const startIndex = Math.max(0, firstVisible - safeOverscan);
  const endIndex = Math.min(totalItems, lastVisible + 1 + safeOverscan);

  return {
    startIndex,
    endIndex,
    offsetY: offsets[startIndex],
    totalHeight
  };
}
