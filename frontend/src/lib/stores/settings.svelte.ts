import type { AppSettings } from '../../../bindings/gamevault/pkg/config/models';
import {
  GetSettings,
  SaveSettings,
  UpdateDownloadPath,
  UpdateSpeedLimit
} from '../../../bindings/gamevault/app';
import { onAppEvent } from '../wails/events';

class SettingsStore {
  data = $state<AppSettings | null>(null);
  loaded = $state(false);

  private initialized = false;
  private unsub: (() => void) | null = null;

  get downloadPath(): string {
    return this.data?.downloadPath || 'C:\\Ducke';
  }

  get hasFtpServers(): boolean {
    const s = this.data;
    if (!s) return false;
    const hasSaved = Array.isArray(s.savedServers) && s.savedServers.some((srv) => srv && srv.host && srv.host.trim() !== '');
    const hasActive = Boolean(s.activeServer && s.activeServer.host && s.activeServer.host.trim() !== '');
    return hasSaved || hasActive;
  }

  get hasTorrentSources(): boolean {
    const s = this.data;
    if (!s || !Array.isArray(s.torrentSources)) return false;
    return s.torrentSources.some((src) => src && src.enabled);
  }

  setData(next: AppSettings | null): void {
    this.data = next;
    if (next) this.loaded = true;
  }

  init(): void {
    if (this.initialized) return;
    this.initialized = true;
    this.unsub = onAppEvent('settings:updated', (next: AppSettings) => {
      if (next) {
        this.data = next;
        this.loaded = true;
      }
    });
    void this.refresh();
  }

  async refresh(): Promise<AppSettings | null> {
    try {
      const next = await GetSettings();
      if (next) {
        this.data = next;
        this.loaded = true;
      }
      return this.data;
    } catch {
      return this.data;
    }
  }

  async save(next: AppSettings): Promise<void> {
    await SaveSettings(next);
    this.data = next;
    this.loaded = true;
  }

  async updateDownloadPath(newPath: string): Promise<string> {
    let normalized = newPath;
    if (/^[a-zA-Z]:\\?$/.test(normalized)) {
      normalized = `${normalized[0].toUpperCase()}:\\Ducke`;
    }
    await UpdateDownloadPath(normalized);
    await this.refresh();
    return normalized;
  }

  async updateSpeedLimit(kbps: number): Promise<void> {
    await UpdateSpeedLimit(kbps);
    if (this.data) {
      this.data = { ...this.data, maxSpeedKBps: kbps } as AppSettings;
    }
  }

  destroy(): void {
    if (this.unsub) {
      this.unsub();
      this.unsub = null;
    }
    this.initialized = false;
  }
}

export const settingsStore = new SettingsStore();
