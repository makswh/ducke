import test from 'node:test';
import assert from 'node:assert/strict';
import { detectGamepadKind, getGlyphLabel } from '../src/lib/navigation/controllerGlyphs.ts';

test('detectGamepadKind identifies PlayStation, Steam Deck, and Xbox', () => {
  assert.equal(detectGamepadKind('DualSense Wireless Controller (STANDARD GAMEPAD Vendor: 054c Product: 0ce6)'), 'playstation');
  assert.equal(detectGamepadKind('Sony Interactive Entertainment Wireless Controller'), 'playstation');
  assert.equal(detectGamepadKind('Steam Deck Controller (Vendor: 28de Product: 1205)'), 'steamdeck');
  assert.equal(detectGamepadKind('Valve Software Steam Controller'), 'steamdeck');
  assert.equal(detectGamepadKind('Xbox Wireless Controller (STANDARD GAMEPAD Vendor: 045e Product: 02fd)'), 'xbox');
  assert.equal(detectGamepadKind(''), 'xbox');
});

test('getGlyphLabel returns expected symbols for all input device kinds', () => {
  assert.equal(getGlyphLabel('confirm', 'xbox'), 'A');
  assert.equal(getGlyphLabel('back', 'xbox'), 'B');
  assert.equal(getGlyphLabel('lb', 'xbox'), 'LB');
  assert.equal(getGlyphLabel('bumper_lr', 'xbox'), 'LB / RB');
  assert.equal(getGlyphLabel('trigger_lr', 'xbox'), 'LT / RT');

  assert.equal(getGlyphLabel('confirm', 'playstation'), '✕');
  assert.equal(getGlyphLabel('back', 'playstation'), '○');
  assert.equal(getGlyphLabel('action_x', 'playstation'), '□');
  assert.equal(getGlyphLabel('action_y', 'playstation'), '△');
  assert.equal(getGlyphLabel('lb', 'playstation'), 'L1');
  assert.equal(getGlyphLabel('bumper_lr', 'playstation'), 'L1 / R1');
  assert.equal(getGlyphLabel('trigger_lr', 'playstation'), 'L2 / R2');

  assert.equal(getGlyphLabel('menu', 'steamdeck'), 'STEAM');
  assert.equal(getGlyphLabel('qam', 'steamdeck'), '⋯');
  assert.equal(getGlyphLabel('bumper_lr', 'steamdeck'), 'L1 / R1');
  assert.equal(getGlyphLabel('trigger_lr', 'steamdeck'), 'L2 / R2');

  assert.equal(getGlyphLabel('confirm', 'keyboard'), 'Enter');
  assert.equal(getGlyphLabel('back', 'keyboard'), 'Esc');
  assert.equal(getGlyphLabel('lb', 'keyboard'), 'Q');
  assert.equal(getGlyphLabel('rb', 'keyboard'), 'E');
  assert.equal(getGlyphLabel('bumper_lr', 'keyboard'), 'Q / E');
  assert.equal(getGlyphLabel('trigger_lr', 'keyboard'), 'PgUp / PgDn');
  assert.equal(getGlyphLabel('qam', 'keyboard'), 'Ctrl+Q');
});
