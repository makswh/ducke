import type { Component } from 'svelte';

export interface LazyView<T extends Component<any>> {
  readonly component: T | null;
  readonly loading: boolean;
  readonly error: string;
  load: () => Promise<void>;
}

/**
 * Reactive Svelte 5 lazy component loader that fetches a view chunk once on
 * demand and caches it for instant subsequent tab switches.
 */
export function createLazyView<T extends Component<any>>(
  loader: () => Promise<{ default: T }>
): LazyView<T> {
  let component = $state.raw<T | null>(null);
  let loading = $state(false);
  let error = $state('');
  let inflight: Promise<void> | null = null;

  async function load(): Promise<void> {
    if (component) return;
    if (inflight) return inflight;
    loading = true;
    error = '';
    inflight = loader()
      .then((mod) => {
        component = mod.default;
      })
      .catch((err: unknown) => {
        error = err instanceof Error ? err.message : String(err);
      })
      .finally(() => {
        loading = false;
        inflight = null;
      });
    return inflight;
  }

  return {
    get component() {
      return component;
    },
    get loading() {
      return loading;
    },
    get error() {
      return error;
    },
    load
  };
}
