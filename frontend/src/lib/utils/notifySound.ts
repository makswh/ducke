import { STICKER_CODE_MAP } from './retroStickers';

let audioCtx: AudioContext | null = null;
let lastSoundAt = 0;

function ensureAudioContext(): AudioContext | null {
  if (typeof window === 'undefined') return null;
  const Ctor = (window as any).AudioContext || (window as any).webkitAudioContext;
  if (!Ctor) return null;
  if (!audioCtx) {
    try {
      audioCtx = new Ctor();
    } catch {
      return null;
    }
  }
  return audioCtx;
}

export function unlockNotificationAudio() {
  const ctx = ensureAudioContext();
  if (ctx && ctx.state === 'suspended') {
    ctx.resume().catch(() => {});
  }
}

function playTone(
  ctx: AudioContext,
  freq: number,
  startOffset: number,
  duration: number,
  gainPeak: number
) {
  const now = ctx.currentTime + startOffset;
  const osc = ctx.createOscillator();
  const gain = ctx.createGain();
  osc.type = 'triangle';
  osc.frequency.setValueAtTime(freq, now);

  gain.gain.setValueAtTime(0.0001, now);
  gain.gain.linearRampToValueAtTime(gainPeak, now + 0.012);
  gain.gain.exponentialRampToValueAtTime(0.0001, now + duration);

  osc.connect(gain);
  gain.connect(ctx.destination);
  osc.start(now);
  osc.stop(now + duration + 0.02);
}

export function playMessageSound(kind: 'room' | 'dm' = 'room') {
  const now = Date.now();
  if (now - lastSoundAt < 600) return;
  lastSoundAt = now;

  const ctx = ensureAudioContext();
  if (!ctx) return;
  if (ctx.state === 'suspended') {
    ctx.resume().catch(() => {});
  }
  try {
    if (kind === 'dm') {
      playTone(ctx, 659.25, 0, 0.12, 0.18);
      playTone(ctx, 987.77, 0.085, 0.16, 0.14);
    } else {
      playTone(ctx, 880, 0, 0.09, 0.14);
      playTone(ctx, 1174.66, 0.075, 0.14, 0.12);
    }
  } catch {}
}

const STICKER_TOKEN_RE = /(:[a-z0-9_+-]+:|\*[A-Z][A-Z ]{0,12}\*)/gi;

export function formatNotificationBody(body: string): string {
  if (!body) return '';
  return body.replace(STICKER_TOKEN_RE, (raw) => {
    const key = raw.startsWith('*') ? raw.toUpperCase() : raw.toLowerCase();
    const sticker = STICKER_CODE_MAP[key];
    return sticker ? `[${sticker.label}]` : raw;
  });
}
