/**
 * Lightweight persisted UI preferences for Big Picture mode.
 * Synchronizes sound effects mute state with navigation/audio.ts.
 */
import { sound } from '../navigation/audio';

const STORAGE_KEY_SOUND = 'ducke_bp_sound_enabled';
const STORAGE_KEY_AMBIENT = 'ducke_bp_ambient_trailers';

function readBoolPref(key: string, defaultVal: boolean): boolean {
  if (typeof window === 'undefined') return defaultVal;
  try {
    const raw = window.localStorage.getItem(key);
    if (raw === null) return defaultVal;
    return raw === 'true';
  } catch {
    return defaultVal;
  }
}

function writeBoolPref(key: string, value: boolean) {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(key, String(value));
  } catch {
    // ignore quota errors
  }
}

class BpPreferencesStore {
  soundEnabled = $state<boolean>(readBoolPref(STORAGE_KEY_SOUND, true));
  ambientTrailersEnabled = $state<boolean>(readBoolPref(STORAGE_KEY_AMBIENT, true));

  constructor() {
    sound.isMuted = !this.soundEnabled;
  }

  setSoundEnabled(enabled: boolean) {
    this.soundEnabled = enabled;
    sound.isMuted = !enabled;
    writeBoolPref(STORAGE_KEY_SOUND, enabled);
    if (enabled) sound.playSelect();
  }

  setAmbientTrailersEnabled(enabled: boolean) {
    this.ambientTrailersEnabled = enabled;
    writeBoolPref(STORAGE_KEY_AMBIENT, enabled);
  }
}

export const bpPreferences = new BpPreferencesStore();
