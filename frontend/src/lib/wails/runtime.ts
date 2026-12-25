import {
  Application,
  Browser,
  Events,
  Window as WailsWindow
} from '@wailsio/runtime';
import { SetWindowTheme } from '../../../bindings/gamevault/app';

const eventUnsubs = new Map<string, Array<() => void>>();
const fileDropUnsubs: Array<() => void> = [];

/**
 * Subscribes to a Wails v3 event and unwraps `ev.data` to match the v2 callback signature.
 */
export function EventsOn(eventName: string, callback: (...data: any[]) => void): () => void {
  const unsub = Events.On(eventName, (ev: any) => {
    const payload = ev?.data;
    if (payload === undefined || payload === null) {
      callback();
    } else {
      callback(payload);
    }
  });

  const list = eventUnsubs.get(eventName) ?? [];
  list.push(unsub);
  eventUnsubs.set(eventName, list);

  return () => {
    unsub();
    const cur = eventUnsubs.get(eventName);
    if (cur) {
      const idx = cur.indexOf(unsub);
      if (idx !== -1) cur.splice(idx, 1);
      if (cur.length === 0) eventUnsubs.delete(eventName);
    }
  };
}

export function EventsOff(...eventNames: string[]): void {
  if (eventNames.length === 0) return;
  Events.Off(...(eventNames as [string, ...string[]]));
  for (const name of eventNames) {
    eventUnsubs.delete(name);
  }
}

export function BrowserOpenURL(url: string): void {
  void Browser.OpenURL(url);
}

export function Quit(): void {
  void Application.Quit();
}

export function WindowClose(): void {
  void WailsWindow.Close();
}

export function WindowMinimise(): void {
  void WailsWindow.Minimise();
}

export function WindowToggleMaximise(): void {
  void WailsWindow.ToggleMaximise();
}

export function WindowIsMaximised(): Promise<boolean> {
  return WailsWindow.IsMaximised();
}

export function WindowFullscreen(): void {
  void WailsWindow.Fullscreen();
}

export function WindowUnfullscreen(): void {
  void WailsWindow.UnFullscreen();
}

export function WindowIsFullscreen(): Promise<boolean> {
  return WailsWindow.IsFullscreen();
}

export async function WindowGetSize(): Promise<{ w: number; h: number }> {
  const size = await WailsWindow.Size();
  return { w: size.width, h: size.height };
}

export function WindowSetSize(width: number, height: number): void {
  void WailsWindow.SetSize(width, height);
}

export function WindowSetBackgroundColour(r: number, g: number, b: number, a: number): void {
  void WailsWindow.SetBackgroundColour(r, g, b, a);
}

export function WindowSetDarkTheme(): void {
  void SetWindowTheme('dark');
}

export function WindowSetLightTheme(): void {
  void SetWindowTheme('light');
}

export function WindowSetSystemDefaultTheme(): void {
  void SetWindowTheme('system');
}

export function OnFileDrop(
  callback: (x: number, y: number, paths: string[]) => void,
  _useDropTarget = true
): void {
  const unsub = Events.On('wails:file-drop', (ev: any) => {
    const raw = ev?.data;
    const paths = Array.isArray(raw) ? raw : [];
    callback(0, 0, paths);
  });
  fileDropUnsubs.push(unsub);
}

export function OnFileDropOff(): void {
  while (fileDropUnsubs.length > 0) {
    const unsub = fileDropUnsubs.pop();
    try {
      unsub?.();
    } catch {
      // ignore
    }
  }
}
