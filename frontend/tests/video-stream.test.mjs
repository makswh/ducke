import test from 'node:test';
import assert from 'node:assert/strict';
import { isVideoFilePath, formatPlayerTime } from '../src/lib/utils/videoStream.ts';

test('isVideoFilePath matches supported extensions case-insensitively', () => {
  assert.equal(isVideoFilePath('movies/Dune.2024.MKV'), true);
  assert.equal(isVideoFilePath('show/S01E01.mp4'), true);
  assert.equal(isVideoFilePath('clip.webm'), true);
  assert.equal(isVideoFilePath('subs.srt'), false);
  assert.equal(isVideoFilePath('setup.exe'), false);
});

test('formatPlayerTime formats minutes and hours cleanly', () => {
  assert.equal(formatPlayerTime(0), '0:00');
  assert.equal(formatPlayerTime(75), '1:15');
  assert.equal(formatPlayerTime(3661), '1:01:01');
  assert.equal(formatPlayerTime(NaN), '0:00');
});
