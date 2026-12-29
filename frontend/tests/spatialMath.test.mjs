import test from 'node:test';
import assert from 'node:assert/strict';
import { pickBestSpatialCandidate } from '../src/lib/navigation/spatialMath.ts';

function rect(left, top, width = 100, height = 40) {
  return { left, top, width, height };
}

test('pickBestSpatialCandidate selects nearest aligned item in each direction', () => {
  const current = rect(200, 200);
  const candidates = [
    { id: 'up', rect: rect(200, 100), sameZone: true },
    { id: 'up-offset', rect: rect(360, 110), sameZone: true },
    { id: 'down', rect: rect(200, 300), sameZone: true },
    { id: 'left', rect: rect(60, 200), sameZone: true },
    { id: 'right', rect: rect(360, 200), sameZone: true }
  ];

  assert.equal(pickBestSpatialCandidate(current, candidates, 'UP'), 'up');
  assert.equal(pickBestSpatialCandidate(current, candidates, 'DOWN'), 'down');
  assert.equal(pickBestSpatialCandidate(current, candidates, 'LEFT'), 'left');
  assert.equal(pickBestSpatialCandidate(current, candidates, 'RIGHT'), 'right');
});

test('pickBestSpatialCandidate prefers staying in the same zone when distances are close', () => {
  const current = rect(300, 100);
  const candidates = [
    { id: 'other-zone', rect: rect(190, 100), sameZone: false },
    { id: 'same-zone', rect: rect(165, 100), sameZone: true }
  ];
  assert.equal(pickBestSpatialCandidate(current, candidates, 'LEFT'), 'same-zone');
});

test('pickBestSpatialCandidate crosses columns cleanly when nothing remains in zone', () => {
  const current = rect(300, 120, 120, 40);
  const sidebar = [
    { id: 'cat-1', rect: rect(20, 60, 200, 40), sameZone: false },
    { id: 'cat-2', rect: rect(20, 120, 200, 40), sameZone: false },
    { id: 'cat-3', rect: rect(20, 180, 200, 40), sameZone: false }
  ];
  assert.equal(pickBestSpatialCandidate(current, sidebar, 'LEFT'), 'cat-2');
});

test('pickBestSpatialCandidate escapes horizontal shelf vertically', () => {
  const current = rect(100, 220, 160, 220);
  const outside = [
    { id: 'header-search', rect: rect(40, 16, 260, 36), sameZone: false },
    { id: 'lower-tab-1', rect: rect(40, 500, 90, 32), sameZone: true },
    { id: 'lower-tab-2', rect: rect(150, 500, 90, 32), sameZone: true }
  ];
  assert.equal(pickBestSpatialCandidate(current, outside, 'UP'), 'header-search');
  assert.equal(pickBestSpatialCandidate(current, outside, 'DOWN'), 'lower-tab-2');
});

test('pickBestSpatialCandidate returns null when no candidate exists in direction', () => {
  const current = rect(200, 200);
  assert.equal(pickBestSpatialCandidate(current, [{ id: 'right', rect: rect(400, 200), sameZone: true }], 'LEFT'), null);
});
