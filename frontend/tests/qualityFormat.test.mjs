import assert from 'node:assert/strict';
import test from 'node:test';
import {
  formatRating,
  formatTraitLabel,
  formatVotesCount,
  isNegativeTrait,
  isVoteTarget
} from '../src/lib/utils/qualityFormat.ts';

test('formatTraitLabel strips leading +/- markers only', () => {
  assert.equal(formatTraitLabel('+Быстрая загрузка'), 'Быстрая загрузка');
  assert.equal(formatTraitLabel('-Долгая установка'), 'Долгая установка');
  assert.equal(formatTraitLabel('Русская озвучка'), 'Русская озвучка');
});

test('isNegativeTrait handles standard pairs and custom prefixes', () => {
  const traits = ['ok', 'bad', 'easy', 'hard'];
  assert.equal(isNegativeTrait('ok', traits), false);
  assert.equal(isNegativeTrait('bad', traits), true);
  assert.equal(isNegativeTrait('-custom', traits), true);
  assert.equal(isNegativeTrait('+custom', traits), false);
});

test('formatRating uses comma decimal separator', () => {
  assert.equal(formatRating(4.5, 1), '4,5');
  assert.equal(formatRating(4.256, 2), '4,26');
});

test('formatVotesCount applies Russian plural rules', () => {
  assert.equal(formatVotesCount(1), '1 оценка');
  assert.equal(formatVotesCount(2), '2 оценки');
  assert.equal(formatVotesCount(5), '5 оценок');
  assert.equal(formatVotesCount(11), '11 оценок');
  assert.equal(formatVotesCount(21), '21 оценка');
  assert.equal(formatVotesCount(22), '22 оценки');
  assert.equal(formatVotesCount(25), '25 оценок');
});

test('isVoteTarget matches vote keys only, not share IDs containing vote', () => {
  assert.equal(isVoteTarget('["vote","share-1","hash","peer"]'), true);
  assert.equal(isVoteTarget('["review","vote-share","hash","peer"]'), false);
  assert.equal(isVoteTarget(''), false);
});
