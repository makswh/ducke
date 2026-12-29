import {
  WindowSetDarkTheme,
  WindowSetLightTheme,
  WindowSetSystemDefaultTheme,
  WindowSetBackgroundColour
} from '../wails/runtime';

export type ThemeMode = 'dark' | 'light' | 'system';
export type ResolvedTheme = 'dark' | 'light';

export interface AccentPreset {
  id: string;
  label: string;
  dark: string;
  darkHover: string;
  darkFg: string;
  light: string;
  lightHover: string;
  lightFg: string;
}

export const ACCENT_PRESETS: AccentPreset[] = [
  {
    id: 'steam',
    label: 'Steam',
    dark: '#66c0f4',
    darkHover: '#7ccbf8',
    darkFg: '#07080a',
    light: '#0369a1',
    lightHover: '#075985',
    lightFg: '#ffffff'
  },
  {
    id: 'cobalt',
    label: 'Кобальт',
    dark: '#60a5fa',
    darkHover: '#93c5fd',
    darkFg: '#07080a',
    light: '#2563eb',
    lightHover: '#1d4ed8',
    lightFg: '#ffffff'
  },
  {
    id: 'emerald',
    label: 'Изумруд',
    dark: '#34d399',
    darkHover: '#6ee7b7',
    darkFg: '#07080a',
    light: '#059669',
    lightHover: '#047857',
    lightFg: '#ffffff'
  },
  {
    id: 'teal',
    label: 'Бирюза',
    dark: '#2dd4bf',
    darkHover: '#5eead4',
    darkFg: '#07080a',
    light: '#0d9488',
    lightHover: '#0f766e',
    lightFg: '#ffffff'
  },
  {
    id: 'amber',
    label: 'Янтарь',
    dark: '#fbbf24',
    darkHover: '#fcd34d',
    darkFg: '#07080a',
    light: '#b45309',
    lightHover: '#92400e',
    lightFg: '#ffffff'
  },
  {
    id: 'rose',
    label: 'Кармин',
    dark: '#fb7185',
    darkHover: '#fda4af',
    darkFg: '#07080a',
    light: '#e11d48',
    lightHover: '#be123c',
    lightFg: '#ffffff'
  },
  {
    id: 'violet',
    label: 'Аметист',
    dark: '#a78bfa',
    darkHover: '#c4b5fd',
    darkFg: '#07080a',
    light: '#7c3aed',
    lightHover: '#6d28d9',
    lightFg: '#ffffff'
  },
  {
    id: 'slate',
    label: 'Монохром',
    dark: '#cbd5e1',
    darkHover: '#e2e8f0',
    darkFg: '#07080a',
    light: '#334155',
    lightHover: '#1e293b',
    lightFg: '#ffffff'
  }
];

const STORAGE_THEME_KEY = 'ducke_theme';
const STORAGE_ACCENT_KEY = 'ducke_accent';
const PRESET_MAP = new Map(ACCENT_PRESETS.map((p) => [p.id, p]));
const HEX_RE = /^#[0-9a-f]{6}$/;

function normalizeMode(raw: unknown): ThemeMode {
  const val = String(raw || '').trim().toLowerCase();
  if (val === 'light' || val === 'system' || val === 'dark') return val;
  return 'dark';
}

export function normalizeAccent(raw: unknown): string {
  const val = String(raw || '').trim().toLowerCase();
  if (PRESET_MAP.has(val) || HEX_RE.test(val)) return val;
  return 'steam';
}

function hexToRgb(hex: string): [number, number, number] {
  const h = hex.replace('#', '');
  return [
    parseInt(h.slice(0, 2), 16),
    parseInt(h.slice(2, 4), 16),
    parseInt(h.slice(4, 6), 16)
  ];
}

function rgbToHex(r: number, g: number, b: number): string {
  const clamp = (n: number) => Math.max(0, Math.min(255, Math.round(n)));
  return (
    '#' +
    [clamp(r), clamp(g), clamp(b)]
      .map((n) => n.toString(16).padStart(2, '0'))
      .join('')
  );
}

function rgbToHsl(r: number, g: number, b: number): [number, number, number] {
  r /= 255;
  g /= 255;
  b /= 255;
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  let h = 0;
  let s = 0;
  const l = (max + min) / 2;

  if (max !== min) {
    const d = max - min;
    s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
    switch (max) {
      case r:
        h = (g - b) / d + (g < b ? 6 : 0);
        break;
      case g:
        h = (b - r) / d + 2;
        break;
      case b:
        h = (r - g) / d + 4;
        break;
    }
    h /= 6;
  }
  return [h, s, l];
}

function hslToRgb(h: number, s: number, l: number): [number, number, number] {
  if (s === 0) {
    const v = l * 255;
    return [v, v, v];
  }
  const hue2rgb = (p: number, q: number, t: number) => {
    if (t < 0) t += 1;
    if (t > 1) t -= 1;
    if (t < 1 / 6) return p + (q - p) * 6 * t;
    if (t < 1 / 2) return q;
    if (t < 2 / 3) return p + (q - p) * (2 / 3 - t) * 6;
    return p;
  };
  const q = l < 0.5 ? l * (1 + s) : l + s - l * s;
  const p = 2 * l - q;
  return [
    hue2rgb(p, q, h + 1 / 3) * 255,
    hue2rgb(p, q, h) * 255,
    hue2rgb(p, q, h - 1 / 3) * 255
  ];
}

function relativeLuminance(hex: string): number {
  const [r, g, b] = hexToRgb(hex).map((c) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function getContrastFg(bgHex: string): string {
  return relativeLuminance(bgHex) > 0.36 ? '#07080a' : '#ffffff';
}

function deriveCustomShades(hex: string): {
  dark: string;
  darkHover: string;
  darkFg: string;
  light: string;
  lightHover: string;
  lightFg: string;
} {
  const [r, g, b] = hexToRgb(hex);
  const [h, s, l] = rgbToHsl(r, g, b);

  // Ensure readable lightness on dark surfaces
  const darkL = Math.max(0.58, Math.min(0.76, l));
  const darkHex = rgbToHex(...hslToRgb(h, s, darkL));
  const darkHoverHex = rgbToHex(...hslToRgb(h, s, Math.min(0.86, darkL + 0.08)));

  // Ensure readable contrast on light surfaces
  const lightL = Math.max(0.28, Math.min(0.46, l));
  const lightHex = rgbToHex(...hslToRgb(h, s, lightL));
  const lightHoverHex = rgbToHex(...hslToRgb(h, s, Math.max(0.2, lightL - 0.08)));

  return {
    dark: darkHex,
    darkHover: darkHoverHex,
    darkFg: getContrastFg(darkHex),
    light: lightHex,
    lightHover: lightHoverHex,
    lightFg: getContrastFg(lightHex)
  };
}

export function resolveAccentShades(accent: string) {
  const normalized = normalizeAccent(accent);
  const preset = PRESET_MAP.get(normalized);
  if (preset) {
    return {
      dark: preset.dark,
      darkHover: preset.darkHover,
      darkFg: preset.darkFg,
      light: preset.light,
      lightHover: preset.lightHover,
      lightFg: preset.lightFg
    };
  }
  return deriveCustomShades(normalized);
}

export function getAccentLabel(accent: string): string {
  const normalized = normalizeAccent(accent);
  const preset = PRESET_MAP.get(normalized);
  return preset ? preset.label : normalized.toUpperCase();
}

export function getPresetSwatchColor(preset: AccentPreset, resolved: ResolvedTheme): string {
  return resolved === 'light' ? preset.light : preset.dark;
}

class ThemeStore {
  mode = $state<ThemeMode>('dark');
  accent = $state<string>('steam');
  systemPrefersLight = $state<boolean>(false);
  forceDark = $state<boolean>(false);

  resolvedTheme = $derived<ResolvedTheme>(
    this.forceDark
      ? 'dark'
      : this.mode === 'system'
        ? this.systemPrefersLight
          ? 'light'
          : 'dark'
        : this.mode
  );

  accentHex = $derived.by<string>(() => {
    const shades = resolveAccentShades(this.accent);
    return this.resolvedTheme === 'light' ? shades.light : shades.dark;
  });

  accentDarkHex = $derived.by<string>(() => resolveAccentShades(this.accent).dark);

  private mediaQuery: MediaQueryList | null = null;
  private mediaListener: ((e: MediaQueryListEvent) => void) | null = null;

  constructor() {
    if (typeof window === 'undefined') return;
    try {
      this.mode = normalizeMode(window.localStorage.getItem(STORAGE_THEME_KEY));
      this.accent = normalizeAccent(window.localStorage.getItem(STORAGE_ACCENT_KEY));
    } catch {
      // ignore storage errors
    }

    if (typeof window.matchMedia === 'function') {
      this.mediaQuery = window.matchMedia('(prefers-color-scheme: light)');
      this.systemPrefersLight = this.mediaQuery.matches;
      this.mediaListener = (e: MediaQueryListEvent) => {
        this.systemPrefersLight = e.matches;
        if (this.mode === 'system') {
          this.applyDomAndWindow();
        }
      };
      this.mediaQuery.addEventListener?.('change', this.mediaListener);
    }

    this.applyDomAndWindow(false);
  }

  private applyDomAndWindow(syncWails = true) {
    if (typeof document === 'undefined') return;
    const resolved = this.resolvedTheme;
    const shades = resolveAccentShades(this.accent);
    const active = resolved === 'light' ? shades.light : shades.dark;
    const activeHover = resolved === 'light' ? shades.lightHover : shades.darkHover;
    const activeFg = resolved === 'light' ? shades.lightFg : shades.darkFg;

    const root = document.documentElement;
    root.dataset.theme = resolved;
    root.style.setProperty('--color-accent', active);
    root.style.setProperty('--color-accent-hover', activeHover);
    root.style.setProperty('--color-accent-fg', activeFg);
    root.style.setProperty('--color-accent-dark', shades.dark);
    root.style.setProperty('--color-accent-dark-hover', shades.darkHover);
    root.style.setProperty('--color-accent-dark-fg', shades.darkFg);
    root.style.setProperty('--accent-primary', active);
    root.style.setProperty('--color-sky-300', activeHover);
    root.style.setProperty('--color-sky-400', active);
    root.style.setProperty('--color-sky-500', active);
    root.style.setProperty('--color-sky-600', activeHover);

    if (syncWails) {
      try {
        if (this.forceDark) {
          WindowSetDarkTheme();
          WindowSetBackgroundColour(7, 8, 10, 255);
        } else if (this.mode === 'light') {
          WindowSetLightTheme();
          WindowSetBackgroundColour(242, 244, 247, 255);
        } else if (this.mode === 'system') {
          WindowSetSystemDefaultTheme();
          if (resolved === 'light') {
            WindowSetBackgroundColour(242, 244, 247, 255);
          } else {
            WindowSetBackgroundColour(7, 8, 10, 255);
          }
        } else {
          WindowSetDarkTheme();
          WindowSetBackgroundColour(7, 8, 10, 255);
        }
      } catch {
        // ignore when running outside Wails webview
      }
    }
  }

  /**
   * Forces dark theme while console Big Picture mode is active,
   * without overwriting the user's saved Desktop theme preference.
   */
  setForceDark(forced: boolean) {
    if (this.forceDark === forced) return;
    this.forceDark = forced;
    this.applyDomAndWindow(true);
  }

  apply(mode?: ThemeMode | string, accent?: string) {
    if (mode !== undefined) {
      this.mode = normalizeMode(mode);
    }
    if (accent !== undefined) {
      this.accent = normalizeAccent(accent);
    }

    if (typeof window !== 'undefined') {
      try {
        window.localStorage.setItem(STORAGE_THEME_KEY, this.mode);
        window.localStorage.setItem(STORAGE_ACCENT_KEY, this.accent);
      } catch {
        // ignore storage errors
      }
    }

    this.applyDomAndWindow(true);
  }

  syncFromSettings(settings: { theme?: string; accentColor?: string } | null | undefined) {
    if (!settings) return;
    const nextMode = normalizeMode(settings.theme);
    const nextAccent = normalizeAccent(settings.accentColor);
    const changed = nextMode !== this.mode || nextAccent !== this.accent;
    this.mode = nextMode;
    this.accent = nextAccent;

    if (typeof window !== 'undefined') {
      try {
        window.localStorage.setItem(STORAGE_THEME_KEY, this.mode);
        window.localStorage.setItem(STORAGE_ACCENT_KEY, this.accent);
      } catch {
        // ignore storage errors
      }
    }

    this.applyDomAndWindow(changed);
  }

  isCustomHex(accent?: string): boolean {
    const val = normalizeAccent(accent ?? this.accent);
    return !PRESET_MAP.has(val) && HEX_RE.test(val);
  }

  destroy() {
    if (this.mediaQuery && this.mediaListener) {
      this.mediaQuery.removeEventListener?.('change', this.mediaListener);
      this.mediaListener = null;
    }
  }
}

export const themeStore = new ThemeStore();
