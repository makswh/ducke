import { describe, it, expect } from 'vitest';
import {
  computeFixedVirtualRange,
  computeVirtualGridRange,
  computeVariableVirtualRange
} from './virtualList';

describe('virtualList', () => {
  it('returns empty range for empty fixed list', () => {
    expect(computeFixedVirtualRange(0, 40, 0, 400)).toEqual({
      startIndex: 0,
      endIndex: 0,
      offsetY: 0,
      totalHeight: 0
    });
  });

  it('computes fixed virtual slice with overscan clamping', () => {
    const r = computeFixedVirtualRange(100, 50, 500, 200, 2);
    expect(r.startIndex).toBe(8);
    expect(r.endIndex).toBe(16);
    expect(r.offsetY).toBe(400);
    expect(r.totalHeight).toBe(5000);
  });

  it('computes uniform virtual grid slice', () => {
    const r = computeVirtualGridRange(25, 4, 200, 10, 210, 420, 1);
    expect(r.rowTotalHeight).toBe(210);
    expect(r.startRow).toBe(0);
    expect(r.endRow).toBe(4);
    expect(r.startIndex).toBe(0);
    expect(r.endIndex).toBe(20);
    expect(r.totalHeight).toBe(7 * 210 - 10);
  });

  it('computes variable-height slice accurately', () => {
    const heights = [50, 100, 150, 200, 50];
    const r = computeVariableVirtualRange(heights.length, (i) => heights[i], 160, 120, 0);
    // offsets: [0, 50, 150, 300, 500, 550] -> viewport [160..280] touches only item 2
    expect(r.startIndex).toBe(2);
    expect(r.endIndex).toBe(3);
    expect(r.offsetY).toBe(150);
    expect(r.totalHeight).toBe(550);
  });
});
