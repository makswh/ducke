import { describe, it, expect } from 'vitest';
import {
  splitTextWithMentions,
  splitTextWithLinks,
  isEmojiOnly,
  formatDayDivider,
  isArchiveExt,
  isCodeOrConfigExt,
  isTextExt,
  fileEffectiveRisk
} from './chatMessageHelpers';

describe('chatMessageHelpers', () => {
  describe('splitTextWithMentions', () => {
    const known = new Set(['alice', 'bob', 'all', 'everyone', 'все']);

    it('highlights known mentions and self / @все', () => {
      const parts = splitTextWithMentions('Привет @Bob, @все и @Alice!', true, 'Alice', known);
      expect(parts).toEqual([
        { kind: 'text', value: 'Привет ' },
        { kind: 'mention', value: '@Bob' },
        { kind: 'text', value: ', ' },
        { kind: 'self', value: '@все' },
        { kind: 'text', value: ' и ' },
        { kind: 'self', value: '@Alice' },
        { kind: 'text', value: '!' }
      ]);
    });

    it('ignores emails and unknown handles', () => {
      expect(splitTextWithMentions('mail alice@example.com @ghost', true, 'Alice', known)).toEqual([
        { kind: 'text', value: 'mail alice@example.com @ghost' }
      ]);
    });

    it('returns raw text when disabled (DM mode)', () => {
      expect(splitTextWithMentions('@Alice hi', false, 'Alice', known)).toEqual([
        { kind: 'text', value: '@Alice hi' }
      ]);
    });
  });

  describe('splitTextWithLinks', () => {
    it('splits http and https URLs accurately', () => {
      expect(splitTextWithLinks('See https://example.com/a and http://foo.bar')).toEqual([
        { isUrl: false, value: 'See ' },
        { isUrl: true, value: 'https://example.com/a' },
        { isUrl: false, value: ' and ' },
        { isUrl: true, value: 'http://foo.bar' }
      ]);
    });
  });

  describe('isEmojiOnly', () => {
    it('accepts up to 4 emojis and rejects text', () => {
      expect(isEmojiOnly('🔥')).toBe(true);
      expect(isEmojiOnly('😀 😃 😄')).toBe(true);
      expect(isEmojiOnly('привет 🔥')).toBe(false);
      expect(isEmojiOnly('   ')).toBe(false);
    });
  });

  describe('formatDayDivider', () => {
    it('returns Сегодня and Вчера for current and previous day', () => {
      const nowSec = Math.floor(Date.now() / 1000);
      expect(formatDayDivider(nowSec)).toBe('Сегодня');
      expect(formatDayDivider(nowSec - 86400)).toBe('Вчера');
    });
  });

  describe('extension classifiers & fileEffectiveRisk', () => {
    it('classifies archives, code/config, and text documents', () => {
      expect(isArchiveExt('game.7z')).toBe(true);
      expect(isArchiveExt('readme.txt')).toBe(false);
      expect(isCodeOrConfigExt('settings.json')).toBe(true);
      expect(isTextExt('notes.pdf')).toBe(true);
    });

    it('prefers live chatFileStatuses risk over attachment fallback', () => {
      const att = { fileId: 'f1', name: 'a.exe', riskLevel: 'warning' } as any;
      expect(fileEffectiveRisk(att, {})).toEqual({ level: 'warning', reason: '' });
      expect(
        fileEffectiveRisk(att, {
          f1: { fileId: 'f1', riskLevel: 'blocked', riskReason: 'unsafe' } as any
        })
      ).toEqual({ level: 'blocked', reason: 'unsafe' });
    });
  });
});
