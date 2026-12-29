import test from 'node:test';
import assert from 'node:assert/strict';
import {
  computeFixedVirtualRange,
  computeVirtualGridRange,
  computeVariableVirtualRange
} from '../src/lib/utils/virtualList.ts';

test('computeFixedVirtualRange handles empty, start, scrolled, and end clamping', () => {
  assert.deepEqual(computeFixedVirtualRange(0, 40, 0, 400), {
    startIndex: 0,
    endIndex: 0,
    offsetY: 0,
    totalHeight: 0
  });

  const top = computeFixedVirtualRange(100, 40, 0, 200, 2);
  assert.equal(top.startIndex, 0);
  assert.equal(top.endIndex, 7);
  assert.equal(top.offsetY, 0);
  assert.equal(top.totalHeight, 4000);

  const mid = computeFixedVirtualRange(100, 40, 800, 200, 2);
  assert.equal(mid.startIndex, 18);
  assert.equal(mid.endIndex, 27);
  assert.equal(mid.offsetY, 720);

  const end = computeFixedVirtualRange(20, 40, 9999, 200, 2);
  assert.equal(end.endIndex, 20);
});

test('computeVirtualGridRange computes row windows and total height with gaps', () => {
  const empty = computeVirtualGridRange(0, 4, 200, 16, 0, 600);
  assert.equal(empty.totalHeight, 0);
  assert.equal(empty.endIndex, 0);

  const g = computeVirtualGridRange(100, 5, 200, 16, 432, 432, 1);
  // rowTotalHeight = 216; scrollTop=432 is row 2; overscan=1 -> startRow=1
  assert.equal(g.rowTotalHeight, 216);
  assert.equal(g.startRow, 1);
  assert.equal(g.startIndex, 5);
  assert.equal(g.offsetY, 216);
  assert.equal(g.totalHeight, 20 * 216 - 16);
  assert.equal(g.endRow, 5);
  assert.equal(g.endIndex, 30);
});

test('computeVariableVirtualRange handles mixed heights accurately', () => {
  const heights = [50, 150, 100, 200, 80, 120, 60, 140];
  const empty = computeVariableVirtualRange(0, () => 100, 0, 300);
  assert.equal(empty.totalHeight, 0);

  // offsets: [0, 50, 200, 300, 500, 580, 700, 760, 900]
  const res = computeVariableVirtualRange(heights.length, (i) => heights[i], 250, 260, 1);
  assert.equal(res.totalHeight, 900);
  // firstVisible = index 2 (200..300), lastVisible = index 4 (500..580)
  // overscan 1 -> [1, 6)
  assert.equal(res.startIndex, 1);
  assert.equal(res.endIndex, 6);
  assert.equal(res.offsetY, 50);
});
