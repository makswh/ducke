/**
 * Strongly-typed window UI event bus replacing ad-hoc stringly-typed `app:*` CustomEvents.
 */
export interface UIEventMap {
  'app:modal-opened': undefined;
  'app:modal-closed': undefined;
  'app:modal-close': undefined;
  'app:gamepad-dir': 'UP' | 'DOWN' | 'LEFT' | 'RIGHT';
  'app:subtab-prev': undefined;
  'app:subtab-next': undefined;
  'app:go-back': undefined;
  'app:btn-x': undefined;
  'app:btn-y': undefined;
  'app:trigger-lt': undefined;
  'app:trigger-rt': undefined;
  'app:gallery-next': undefined;
  'app:gallery-prev': undefined;
  'app:toggle-search': undefined;
  'app:navigate': { tab: string };
  'app:scroll-page': { dir: 'UP' | 'DOWN'; amount?: number };
  'app:show-toast': { message: string };
}

export type UIEventName = keyof UIEventMap;

/**
 * Dispatches a typed UI CustomEvent on `window` (cancelable so modal/back listeners can preventDefault).
 */
export function emitUIEvent<K extends UIEventName>(
  name: K,
  ...args: UIEventMap[K] extends undefined ? [detail?: undefined] : [detail: UIEventMap[K]]
): CustomEvent<UIEventMap[K]> {
  const evt = new CustomEvent<UIEventMap[K]>(name, {
    cancelable: true,
    detail: args[0] as UIEventMap[K]
  });
  if (typeof window !== 'undefined') {
    window.dispatchEvent(evt);
  }
  return evt;
}

/**
 * Subscribes to a typed UI CustomEvent on `window` and returns an unsubscribe cleanup function.
 */
export function onUIEvent<K extends UIEventName>(
  name: K,
  handler: (detail: UIEventMap[K], rawEvent: CustomEvent<UIEventMap[K]>) => void
): () => void {
  if (typeof window === 'undefined') {
    return () => {};
  }
  const listener = (e: Event) => {
    const ce = e as CustomEvent<UIEventMap[K]>;
    handler(ce.detail, ce);
  };
  window.addEventListener(name, listener);
  return () => window.removeEventListener(name, listener);
}
