import {
  Application,
  Browser,
  Events,
  Window as WailsWindow
} from '@wailsio/runtime';
import { SetWindowTheme } from '../../../bindings/gamevault/app';

const eventUnsubs = new Map<string, Array<() => void>>();
const fileDropUnsubs: Array<() => void> = [];

function ignoreRejection(promise: Promise<unknown>): void {
  void promise.catch(() => {});
}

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

/**
 * Removes only listeners registered through this module's `EventsOn` helper for the
 * given event names, avoiding Wails v3 `Events.Off()` wiping unrelated listeners.
 */
export function EventsOff(...eventNames: string[]): void {
  for (const name of eventNames) {
    const list = eventUnsubs.get(name);
    if (!list) continue;
    eventUnsubs.delete(name);
    for (const unsub of list) {
      try {
        unsub();
      } catch {
        // ignore
      }
    }
  }
}

export function BrowserOpenURL(url: string): void {
  ignoreRejection(Browser.OpenURL(url));
}

export function Quit(): void {
  ignoreRejection(Application.Quit());
}

export function WindowClose(): void {
  ignoreRejection(WailsWindow.Close());
}

export function WindowMinimise(): void {
  ignoreRejection(WailsWindow.Minimise());
}

export function WindowToggleMaximise(): void {
  ignoreRejection(WailsWindow.ToggleMaximise());
}

export function WindowIsMaximised(): Promise<boolean> {
  return WailsWindow.IsMaximised();
}

export function WindowFullscreen(): void {
  ignoreRejection(WailsWindow.Fullscreen());
}

export function WindowUnfullscreen(): void {
  ignoreRejection(WailsWindow.UnFullscreen());
}

export function WindowIsFullscreen(): Promise<boolean> {
  return WailsWindow.IsFullscreen();
}

export async function WindowGetSize(): Promise<{ w: number; h: number }> {
  const size = await WailsWindow.Size();
  return { w: size.width, h: size.height };
}

export function WindowSetSize(width: number, height: number): void {
  ignoreRejection(WailsWindow.SetSize(width, height));
}

export function WindowSetBackgroundColour(r: number, g: number, b: number, a: number): void {
  ignoreRejection(WailsWindow.SetBackgroundColour(r, g, b, a));
}

export function WindowSetDarkTheme(): void {
  ignoreRejection(SetWindowTheme('dark'));
}

export function WindowSetLightTheme(): void {
  ignoreRejection(SetWindowTheme('light'));
}

export function WindowSetSystemDefaultTheme(): void {
  ignoreRejection(SetWindowTheme('system'));
}

export function OnFileDrop(
  callback: (x: number, y: number, paths: string[]) => void,
  _useDropTarget = true
): () => void {
  const unsub = Events.On('wails:file-drop', (ev: any) => {
    const raw = ev?.data;
    const paths = Array.isArray(raw) ? raw : [];
    callback(0, 0, paths);
  });
  fileDropUnsubs.push(unsub);
  return () => {
    const idx = fileDropUnsubs.indexOf(unsub);
    if (idx !== -1) fileDropUnsubs.splice(idx, 1);
    try {
      unsub();
    } catch {
      // ignore
    }
  };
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
