/**
 * Shared download telemetry and formatting helpers for Desktop and Big Picture views.
 */

export function formatSpeedRu(bytesPerSec: number): string {
  if (bytesPerSec <= 0) return '0 байт/с';
  const mb = bytesPerSec / (1024 * 1024);
  if (mb >= 1.0) {
    return `${mb.toFixed(1).replace('.', ',')} МБ/с`;
  }
  const kb = bytesPerSec / 1024;
  return `${kb.toFixed(1).replace('.', ',')} КБ/с`;
}

export function formatBytesRu(bytes: number): string {
  if (bytes <= 0) return '0 Б';
  const gb = bytes / (1024 * 1024 * 1024);
  if (gb >= 1.0) {
    return `${gb.toFixed(1).replace('.', ',')} ГБ`;
  }
  const mb = bytes / (1024 * 1024);
  if (mb >= 1.0) {
    return `${mb.toFixed(1).replace('.', ',')} МБ`;
  }
  const kb = bytes / 1024;
  return `${kb.toFixed(0)} КБ`;
}

export function formatDownloadDate(timestamp: number): string {
  if (!timestamp) return '';
  const d = new Date(timestamp * 1000);
  const now = new Date();
  const isToday = d.toDateString() === now.toDateString();
  const timeStr = d.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' });
  if (isToday) {
    return `Сегодня, ${timeStr}`;
  }
  const yesterday = new Date(now);
  yesterday.setDate(yesterday.getDate() - 1);
  if (d.toDateString() === yesterday.toDateString()) {
    return `Вчера, ${timeStr}`;
  }
  return d.toLocaleDateString('ru-RU', { day: 'numeric', month: 'short' }) + `, ${timeStr}`;
}

export function formatEta(seconds: number): string {
  if (seconds <= 0) return '--';
  const hrs = Math.floor(seconds / 3600);
  const mins = Math.floor((seconds % 3600) / 60);
  const secs = seconds % 60;
  const mStr = mins < 10 ? `0${mins}` : `${mins}`;
  const sStr = secs < 10 ? `0${secs}` : `${secs}`;
  return hrs > 0 ? `${hrs}:${mStr}:${sStr}` : `${mStr}:${sStr}`;
}
