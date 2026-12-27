export const QUALITY_NOTICE_LABELS: Record<string, string> = {
  vote: 'Оценки',
  review: 'Отзывы',
  reply: 'Ответы',
  report: 'Жалобы',
  appeal: 'Апелляции',
  taking: 'Рассмотрение',
  result: 'Решения',
  audit: 'Меры'
};

export const QUALITY_MEASURE_LABELS: Record<string, string> = {
  hide: 'Текст скрыт',
  exclude: 'Голос исключён',
  restore: 'Мера отменена'
};

export function formatTraitLabel(tag: string): string {
  return tag.startsWith('+') || tag.startsWith('-') ? tag.slice(1) : tag;
}

export function isNegativeTrait(tag: string, traits: readonly string[] = []): boolean {
  const index = traits.indexOf(tag);
  return index >= 0 && index < 10 ? index % 2 === 1 : tag.startsWith('-');
}

export function formatRating(value: number, digits = 1): string {
  return value.toFixed(digits).replace('.', ',');
}

export function formatVotesCount(count: number): string {
  const mod100 = Math.abs(count) % 100;
  const mod10 = mod100 % 10;
  if (mod100 >= 11 && mod100 <= 14) return `${count} оценок`;
  if (mod10 === 1) return `${count} оценка`;
  if (mod10 >= 2 && mod10 <= 4) return `${count} оценки`;
  return `${count} оценок`;
}

export function isVoteTarget(target: string): boolean {
  return target.startsWith('["vote",');
}
