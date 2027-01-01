import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { emitUIEvent, onUIEvent } from './uiBus';

describe('uiBus', () => {
  const originalWindow = globalThis.window;

  beforeEach(() => {
    const et = new EventTarget();
    (globalThis as any).window = et;
  });

  afterEach(() => {
    (globalThis as any).window = originalWindow;
  });

  it('emits and receives typed UI events and unsubscribes cleanly', () => {
    const received: Array<'UP' | 'DOWN' | 'LEFT' | 'RIGHT'> = [];
    const unsub = onUIEvent('app:gamepad-dir', (dir) => {
      received.push(dir);
    });

    emitUIEvent('app:gamepad-dir', 'UP');
    emitUIEvent('app:gamepad-dir', 'RIGHT');
    unsub();
    emitUIEvent('app:gamepad-dir', 'DOWN');

    expect(received).toEqual(['UP', 'RIGHT']);
  });

  it('supports cancelable events for modal close negotiation', () => {
    const handler = vi.fn((_d: undefined, evt: CustomEvent<undefined>) => {
      evt.preventDefault();
    });
    const unsub = onUIEvent('app:modal-close', handler);
    const evt = emitUIEvent('app:modal-close');
    unsub();

    expect(handler).toHaveBeenCalledTimes(1);
    expect(evt.defaultPrevented).toBe(true);
  });
});
