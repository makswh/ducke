import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

vi.mock('./audio', () => ({
  sound: {
    playFocus: vi.fn(),
    playSelect: vi.fn(),
    playBack: vi.fn(),
    playTab: vi.fn(),
    playMove: vi.fn()
  }
}));

vi.mock('./inputStore.svelte', () => ({
  inputStore: {
    setGamepadConnected: vi.fn(),
    markGamepadActivity: vi.fn(),
    markKeyboardActivity: vi.fn()
  }
}));

vi.mock('../../../bindings/gamevault/app', () => ({
  TriggerSteamOSKeyboard: vi.fn(async () => {})
}));

function createEventTarget() {
  const listeners = new Map<string, Set<EventListener>>();
  return {
    addEventListener(type: string, fn: EventListener) {
      let set = listeners.get(type);
      if (!set) {
        set = new Set();
        listeners.set(type, set);
      }
      set.add(fn);
    },
    removeEventListener(type: string, fn: EventListener) {
      listeners.get(type)?.delete(fn);
    },
    dispatchEvent(ev: Event) {
      const set = listeners.get(ev.type);
      if (set) {
        for (const fn of set) fn(ev);
      }
      return true;
    }
  };
}

describe('GamepadEngine RAF lifecycle', () => {
  let mockWin: ReturnType<typeof createEventTarget> & {
    getGamepads?: () => any[];
    setTimeout: typeof setTimeout;
  };
  let mockDoc: ReturnType<typeof createEventTarget> & {
    hidden: boolean;
    body: { contains: () => boolean };
    querySelector: () => null;
    querySelectorAll: () => any[];
  };
  let rafCallbacks: Array<FrameRequestCallback>;
  let nextRafId: number;
  let rafSpy: ReturnType<typeof vi.fn>;
  let cancelRafSpy: ReturnType<typeof vi.fn>;
  let connectedPads: any[];

  beforeEach(() => {
    vi.resetModules();
    rafCallbacks = [];
    nextRafId = 1;
    connectedPads = [];

    mockWin = Object.assign(createEventTarget(), {
      setTimeout
    });
    mockDoc = Object.assign(createEventTarget(), {
      hidden: false,
      body: { contains: () => false },
      querySelector: () => null,
      querySelectorAll: () => []
    });

    rafSpy = vi.fn((cb: FrameRequestCallback) => {
      rafCallbacks.push(cb);
      return nextRafId++;
    });
    cancelRafSpy = vi.fn();

    vi.stubGlobal('window', mockWin);
    vi.stubGlobal('document', mockDoc);
    vi.stubGlobal('navigator', { getGamepads: () => connectedPads });
    vi.stubGlobal('requestAnimationFrame', rafSpy);
    vi.stubGlobal('cancelAnimationFrame', cancelRafSpy);
    vi.stubGlobal('CustomEvent', class CustomEvent extends Event {
      detail: any;
      constructor(type: string, init?: CustomEventInit) {
        super(type, init);
        this.detail = init?.detail;
      }
    });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('does not start RAF when no gamepad is connected, starts on connect, pauses when hidden, stops on disconnect', async () => {
    const { GamepadEngine } = await import('./gamepad');
    const engine = new GamepadEngine();

    engine.start();
    expect(rafSpy).not.toHaveBeenCalled();

    // Connect a gamepad -> RAF starts
    const pad = { id: 'Xbox Controller', index: 0, connected: true, buttons: [], axes: [] };
    connectedPads = [pad];
    mockWin.dispatchEvent(Object.assign(new Event('gamepadconnected'), { gamepad: pad }));
    expect(rafSpy).toHaveBeenCalledTimes(1);

    // Hide document -> RAF cancelled
    mockDoc.hidden = true;
    mockDoc.dispatchEvent(new Event('visibilitychange'));
    expect(cancelRafSpy).toHaveBeenCalledTimes(1);

    // Show document -> RAF resumes
    mockDoc.hidden = false;
    mockDoc.dispatchEvent(new Event('visibilitychange'));
    expect(rafSpy).toHaveBeenCalledTimes(2);

    // Disconnect last gamepad -> RAF cancelled
    connectedPads = [];
    mockWin.dispatchEvent(Object.assign(new Event('gamepaddisconnected'), { gamepad: pad }));
    expect(cancelRafSpy).toHaveBeenCalledTimes(2);

    engine.stop();
  });
});
