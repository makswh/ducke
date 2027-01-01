import { describe, it, expect } from 'vitest';
import {
  formatGameSizeDisplay,
  formatReviewsCountRu,
  getContrastTextColor,
  cleanSourceDisplayName
} from './gameDetailHelpers';

describe('gameDetailHelpers', () => {
  it('formats sizes from sizeDisplay or sizeBytes', () => {
    expect(formatGameSizeDisplay(null)).toBe('');
    expect(formatGameSizeDisplay({ sizeDisplay: '42.5 GB' } as any)).toBe('42.5 GB');
    expect(formatGameSizeDisplay({ sizeBytes: 2 * 1024 * 1024 * 1024 } as any)).toBe('2.0 GB');
    expect(formatGameSizeDisplay({ sizeBytes: 512 * 1024 * 1024 } as any)).toBe('512 MB');
  });

  it('pluralizes Russian review counts properly', () => {
    expect(formatReviewsCountRu(0)).toBe('0 обзоров');
    expect(formatReviewsCountRu(1)).toBe('1 обзор');
    expect(formatReviewsCountRu(3)).toBe('3 обзора');
    expect(formatReviewsCountRu(5)).toBe('5 обзоров');
    expect(formatReviewsCountRu(11)).toBe('11 обзоров');
    expect(formatReviewsCountRu(21)).toBe('21 обзор');
  });

  it('picks readable contrast text color', () => {
    expect(getContrastTextColor('#ffffff')).toBe('#000000');
    expect(getContrastTextColor('#07080a')).toBe('#ffffff');
    expect(getContrastTextColor('rgb(255, 255, 255)')).toBe('#000000');
    expect(getContrastTextColor('rgb(0, 0, 0)')).toBe('#ffffff');
  });

  it('cleans pipe-separated source names', () => {
    expect(cleanSourceDisplayName('FitGirl | Magnet')).toBe('FitGirl');
    expect(cleanSourceDisplayName('')).toBe('');
  });
});
