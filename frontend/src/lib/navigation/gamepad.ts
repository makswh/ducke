import { sound } from './audio';
import { inputStore } from './inputStore.svelte';
import { pickBestSpatialCandidate, type NavDirection } from './spatialMath';
import { TriggerSteamOSKeyboard } from '../../../bindings/gamevault/app';

export type NavZone = 'sidebar' | 'list' | 'detail' | 'modal' | 'header' | 'grid';
type Direction = NavDirection;

export interface GamepadState {
  connected: boolean;
  id: string;
  activeZone: NavZone;
  focusedElementIndex: number;
}

export class GamepadEngine {
  private isRunning: boolean = false;
  private rafId: number | null = null;
  private currentFocusedEl: HTMLElement | null = null;
  private lastButtonsState: boolean[] = [];
  private focusStack: HTMLElement[] = [];
  private activeZone: NavZone = 'list';
  private zoneMemory: Map<NavZone, HTMLElement> = new Map();
  private shelfMemory: WeakMap<HTMLElement, HTMLElement> = new WeakMap();

  // Console timing parameters (with hold acceleration)
  private static readonly INITIAL_REPEAT_DELAY_MS = 260;
  private static readonly REPEAT_INTERVAL_MS = 95;
  private static readonly FAST_REPEAT_AFTER_MS = 850;
  private static readonly FAST_REPEAT_INTERVAL_MS = 55;

  // Analog stick hysteresis (eliminates drift jitter)
  private static readonly STICK_ENGAGE_THRESHOLD = 0.38;
  private static readonly STICK_RELEASE_THRESHOLD = 0.22;
  private static readonly SCROLL_DEADZONE = 0.20;
  private lastStickDir: Direction | null = null;

  // Directional hold tracking
  private heldDirection: Direction | null = null;
  private heldStartTime: number = 0;
  private lastStepTime: number = 0;

  // Controller tracking
  private lastActiveGamepadIndex: number = 0;
  private connectedGamepadIds: Set<string> = new Set();

  // Keyboard navigation mode (enabled inside Big Picture)
  private keyboardNavEnabled: boolean = false;

  // Public Callbacks
  public onTabChange?: (direction: 'PREV' | 'NEXT') => void;
  public onBack?: () => void;
  public onSearch?: () => void;
  public onFilter?: () => void;
  public onControllerStateChange?: (connected: boolean, id: string) => void;
  public onZoneChange?: (zone: NavZone) => void;

  constructor() {
    if (typeof window === 'undefined') return;

    window.addEventListener('gamepadconnected', (e: GamepadEvent) => {
      console.log('[Ducke Gamepad] Connected:', e.gamepad.id, 'index:', e.gamepad.index);
      this.connectedGamepadIds.add(e.gamepad.id);
      this.lastActiveGamepadIndex = e.gamepad.index;
      inputStore.setGamepadConnected(true, e.gamepad.id);
      this.onControllerStateChange?.(true, e.gamepad.id);

      setTimeout(() => {
        if (!this.currentFocusedEl || !document.body.contains(this.currentFocusedEl)) {
          this.focusFirstInZone('grid') || this.focusFirstInZone('list') || this.focusFirstInZone('detail');
        }
      }, 220);
      this.syncPollingLoop();
    });

    window.addEventListener('gamepaddisconnected', (e: GamepadEvent) => {
      console.log('[Ducke Gamepad] Disconnected:', e.gamepad.id);
      this.connectedGamepadIds.delete(e.gamepad.id);

      const remaining = this.getConnectedGamepads();
      const anyRemaining = remaining.length > 0;
      const nextId = anyRemaining ? remaining[0].id : '';
      inputStore.setGamepadConnected(anyRemaining, nextId);
      this.onControllerStateChange?.(anyRemaining, nextId);

      if (!anyRemaining && this.currentFocusedEl) {
        this.currentFocusedEl.classList.remove('gamepad-focused');
      }
      this.syncPollingLoop();
    });

    window.addEventListener('app:modal-opened', () => {
      if (this.currentFocusedEl) {
        this.focusStack.push(this.currentFocusedEl);
      }
      setTimeout(() => {
        const root = this.getActiveScopeRoot();
        if (root) {
          const defaultEl = root.querySelector<HTMLElement>('[data-nav-default]:not([disabled])');
          if (defaultEl && this.isElementVisible(defaultEl)) {
            this.setFocus(defaultEl);
            return;
          }
          const items = this.getNavItems();
          if (items.length > 0) {
            this.setFocus(items[0]);
            return;
          }
        }
        this.focusFirstInZone('modal');
      }, 50);
    });

    window.addEventListener('app:modal-closed', () => {
      setTimeout(() => {
        // If another modal is still open underneath, focus inside it.
        const root = this.getActiveScopeRoot();
        if (root) {
          const prev = this.focusStack.pop();
          if (prev && root.contains(prev) && this.isElementVisible(prev)) {
            this.setFocus(prev);
            return;
          }
          const items = this.getNavItems();
          if (items.length > 0) {
            this.setFocus(items[0]);
          }
          return;
        }
        const prev = this.focusStack.pop();
        if (prev && document.body.contains(prev) && this.isElementVisible(prev)) {
          this.setFocus(prev);
        } else {
          this.focusFirstInZone('grid') || this.focusFirstInZone('detail') || this.focusFirstInZone('list');
        }
      }, 30);
    });
  }

  private handleVisibilityChange = () => {
    this.syncPollingLoop();
  };

  private syncPollingLoop() {
    const shouldPoll =
      this.isRunning &&
      (typeof document === 'undefined' || !document.hidden) &&
      this.getConnectedGamepads().length > 0;

    if (shouldPoll) {
      if (this.rafId === null) {
        this.rafId = requestAnimationFrame(this.loop);
      }
    } else {
      if (this.rafId !== null) {
        cancelAnimationFrame(this.rafId);
        this.rafId = null;
      }
      this.heldDirection = null;
      this.lastStickDir = null;
    }
  }

  public start() {
    if (this.isRunning) return;
    this.isRunning = true;
    if (typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', this.handleVisibilityChange);
    }
    const existing = this.getConnectedGamepads();
    if (existing.length > 0) {
      inputStore.setGamepadConnected(true, existing[0].id);
      this.onControllerStateChange?.(true, existing[0].id);
    }
    this.syncPollingLoop();
  }

  public stop() {
    this.isRunning = false;
    if (typeof document !== 'undefined') {
      document.removeEventListener('visibilitychange', this.handleVisibilityChange);
    }
    if (this.rafId !== null) {
      cancelAnimationFrame(this.rafId);
      this.rafId = null;
    }
    this.heldDirection = null;
    this.lastStickDir = null;
    this.enableKeyboardNav(false);
  }

  public enableKeyboardNav(enabled: boolean) {
    if (typeof window === 'undefined') return;
    if (this.keyboardNavEnabled === enabled) return;
    this.keyboardNavEnabled = enabled;
    if (enabled) {
      window.addEventListener('keydown', this.handleKeyboardNav);
    } else {
      window.removeEventListener('keydown', this.handleKeyboardNav);
    }
  }

  private handleKeyboardNav = (e: KeyboardEvent) => {
    if (!this.keyboardNavEnabled || e.defaultPrevented) return;

    const target = e.target as HTMLElement | null;
    const tag = target?.tagName || '';
    const isTextInput = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target?.isContentEditable;

    // Escape always closes active modal/drawer or triggers back.
    if (e.key === 'Escape') {
      inputStore.markKeyboardActivity();
      sound.playBack();
      if (this.isModalActive()) {
        window.dispatchEvent(new CustomEvent('app:modal-close', { cancelable: true }));
      } else {
        this.dispatchBack();
      }
      e.preventDefault();
      return;
    }

    // Inside search/text inputs, allow ArrowDown to jump straight into results.
    if (isTextInput) {
      if (e.key === 'ArrowDown' && this.isModalActive()) {
        const items = this.getNavItems();
        const curIdx = target ? items.indexOf(target) : -1;
        if (curIdx >= 0 && curIdx + 1 < items.length) {
          inputStore.markKeyboardActivity();
          this.setFocus(items[curIdx + 1]);
          e.preventDefault();
        }
      }
      return;
    }

    // Ctrl+Q toggles SteamOS Quick Access Menu
    if ((e.key === 'q' || e.key === 'Q' || e.key === 'й' || e.key === 'Й') && e.ctrlKey && !e.altKey) {
      inputStore.markKeyboardActivity();
      sound.playTab();
      window.dispatchEvent(new CustomEvent('app:toggle-qam'));
      e.preventDefault();
      return;
    }

    // Tab toggles SteamOS Left Main Menu
    if (e.key === 'Tab' && !e.ctrlKey && !e.altKey) {
      inputStore.markKeyboardActivity();
      sound.playTab();
      window.dispatchEvent(new CustomEvent('app:toggle-menu'));
      e.preventDefault();
      return;
    }

    if (e.ctrlKey || e.altKey || e.metaKey) return;

    let dir: Direction | null = null;
    if (e.key === 'ArrowUp') dir = 'UP';
    else if (e.key === 'ArrowDown') dir = 'DOWN';
    else if (e.key === 'ArrowLeft') dir = 'LEFT';
    else if (e.key === 'ArrowRight') dir = 'RIGHT';

    if (dir) {
      inputStore.markKeyboardActivity();
      const ev = new CustomEvent('app:gamepad-dir', { detail: { dir }, cancelable: true });
      const notCancelled = window.dispatchEvent(ev);
      if (notCancelled) {
        this.navigateSpatial(dir, e.repeat);
      }
      e.preventDefault();
      return;
    }

    if (e.key === 'Enter') {
      inputStore.markKeyboardActivity();
      // If a native button/link has DOM focus without being intercepted, let Enter work naturally
      // only if no app:btn-a handler cancels it.
      const ev = new CustomEvent('app:btn-a', { cancelable: true });
      const notCancelled = window.dispatchEvent(ev);
      if (!notCancelled) {
        e.preventDefault();
        return;
      }
      if (this.currentFocusedEl && document.body.contains(this.currentFocusedEl)) {
        if (document.activeElement !== this.currentFocusedEl) {
          sound.playSelect();
          this.currentFocusedEl.click();
          e.preventDefault();
        }
      }
      return;
    }

    if (e.key === 'Backspace') {
      inputStore.markKeyboardActivity();
      sound.playBack();
      if (this.isModalActive()) {
        window.dispatchEvent(new CustomEvent('app:modal-close', { cancelable: true }));
      } else {
        this.dispatchBack();
      }
      e.preventDefault();
      return;
    }

    if (e.key === 'q' || e.key === 'Q' || e.key === 'й' || e.key === 'Й') {
      inputStore.markKeyboardActivity();
      sound.playTab();
      const ev = new CustomEvent('app:subtab-prev', { cancelable: true });
      if (window.dispatchEvent(ev)) {
        this.onTabChange?.('PREV');
      }
      e.preventDefault();
      return;
    }

    if (e.key === 'e' || e.key === 'E' || e.key === 'у' || e.key === 'У') {
      inputStore.markKeyboardActivity();
      sound.playTab();
      const ev = new CustomEvent('app:subtab-next', { cancelable: true });
      if (window.dispatchEvent(ev)) {
        this.onTabChange?.('NEXT');
      }
      e.preventDefault();
      return;
    }

    if (e.key === 'PageUp') {
      inputStore.markKeyboardActivity();
      const ev = new CustomEvent('app:trigger-lt', { cancelable: true });
      if (window.dispatchEvent(ev)) {
        sound.playMove();
        this.pageScrollActivePanel(-1);
      }
      e.preventDefault();
      return;
    }

    if (e.key === 'PageDown') {
      inputStore.markKeyboardActivity();
      const ev = new CustomEvent('app:trigger-rt', { cancelable: true });
      if (window.dispatchEvent(ev)) {
        sound.playMove();
        this.pageScrollActivePanel(1);
      }
      e.preventDefault();
      return;
    }

    if (e.key === '/') {
      inputStore.markKeyboardActivity();
      sound.playSelect();
      window.dispatchEvent(new CustomEvent('app:toggle-search'));
      e.preventDefault();
      return;
    }

    if (e.key === 'x' || e.key === 'X' || e.key === 'ч' || e.key === 'Ч') {
      inputStore.markKeyboardActivity();
      sound.playSelect();
      const ev = new CustomEvent('app:btn-x', { cancelable: true });
      if (window.dispatchEvent(ev)) {
        window.dispatchEvent(new CustomEvent('app:toggle-search'));
        this.focusSearchInput();
        this.onSearch?.();
      }
      e.preventDefault();
      return;
    }

    if (e.key === 'y' || e.key === 'Y' || e.key === 'н' || e.key === 'Н') {
      inputStore.markKeyboardActivity();
      sound.playSelect();
      const ev = new CustomEvent('app:btn-y', { cancelable: true });
      if (window.dispatchEvent(ev)) {
        window.dispatchEvent(new CustomEvent('app:toggle-filter'));
        this.focusFilterSelect();
        this.onFilter?.();
      }
      e.preventDefault();
    }
  };

  private dispatchBack() {
    const ev = new CustomEvent('app:go-back', { cancelable: true });
    if (window.dispatchEvent(ev)) {
      if (this.activeZone === 'detail') {
        this.focusFirstInZone('grid') || this.focusFirstInZone('sidebar') || this.focusFirstInZone('list');
      } else if (this.activeZone === 'list' || this.activeZone === 'grid') {
        this.focusFirstInZone('sidebar') || this.focusFirstInZone('header');
      }
      this.onBack?.();
    }
  }

  private loop = () => {
    this.rafId = null;
    if (!this.isRunning) return;
    if (typeof document !== 'undefined' && document.hidden) return;
    if (!this.pollGamepad()) return;
    if (this.isRunning && (typeof document === 'undefined' || !document.hidden)) {
      this.rafId = requestAnimationFrame(this.loop);
    }
  };

  private getConnectedGamepads(): Gamepad[] {
    const raw = navigator.getGamepads ? navigator.getGamepads() : [];
    const list: Gamepad[] = [];
    for (let i = 0; i < raw.length; i++) {
      const g = raw[i];
      if (g && g.connected) list.push(g);
    }
    return list;
  }

  private getActiveGamepad(): Gamepad | null {
    const gamepads = this.getConnectedGamepads();
    if (gamepads.length === 0) return null;

    for (const gp of gamepads) {
      const hasButton = gp.buttons.some((b) => b && (b.pressed || b.value > 0.3));
      const hasAxis = gp.axes.some((a) => Math.abs(a) > GamepadEngine.STICK_ENGAGE_THRESHOLD);
      if (hasButton || hasAxis) {
        this.lastActiveGamepadIndex = gp.index;
        return gp;
      }
    }

    const remembered = gamepads.find((g) => g.index === this.lastActiveGamepadIndex);
    return remembered || gamepads[0] || null;
  }

  private readDpadDirection(gp: Gamepad): Direction | null {
    if (gp.buttons[12]?.pressed) return 'UP';
    if (gp.buttons[13]?.pressed) return 'DOWN';
    if (gp.buttons[14]?.pressed) return 'LEFT';
    if (gp.buttons[15]?.pressed) return 'RIGHT';

    // Linux / SteamOS non-standard D-pad hat mapped to axes[6] / axes[7]
    if (gp.axes.length >= 8) {
      const hatX = gp.axes[6] || 0;
      const hatY = gp.axes[7] || 0;
      if (hatY < -0.5) return 'UP';
      if (hatY > 0.5) return 'DOWN';
      if (hatX < -0.5) return 'LEFT';
      if (hatX > 0.5) return 'RIGHT';
    }
    return null;
  }

  private readStickDirection(gp: Gamepad): Direction | null {
    const axisX = gp.axes[0] || 0;
    const axisY = gp.axes[1] || 0;
    const absX = Math.abs(axisX);
    const absY = Math.abs(axisY);

    const threshold = this.lastStickDir
      ? GamepadEngine.STICK_RELEASE_THRESHOLD
      : GamepadEngine.STICK_ENGAGE_THRESHOLD;

    if (absX > threshold || absY > threshold) {
      const next: Direction = absX > absY ? (axisX > 0 ? 'RIGHT' : 'LEFT') : (axisY > 0 ? 'DOWN' : 'UP');
      this.lastStickDir = next;
      return next;
    }
    this.lastStickDir = null;
    return null;
  }

  private pollGamepad(): boolean {
    const gp = this.getActiveGamepad();
    if (!gp) {
      this.heldDirection = null;
      this.lastStickDir = null;
      this.syncPollingLoop();
      return false;
    }

    const now = Date.now();

    // 1. Right Stick Analog Scrolling
    const rightAxisY = gp.axes[3] || 0;
    if (Math.abs(rightAxisY) > GamepadEngine.SCROLL_DEADZONE) {
      inputStore.markGamepadActivity(gp.id);
      const sign = rightAxisY > 0 ? 1 : -1;
      const normalized = (Math.abs(rightAxisY) - GamepadEngine.SCROLL_DEADZONE) / (1.0 - GamepadEngine.SCROLL_DEADZONE);
      const scrollSpeed = sign * Math.pow(normalized, 1.4) * 26;
      this.scrollActivePanel(scrollSpeed);
    }

    // 2. D-Pad (with Linux hat fallback) & Left Stick (with hysteresis)
    const dpadDir = this.readDpadDirection(gp);
    const stickDir = this.readStickDirection(gp);
    const currentDir: Direction | null = dpadDir || stickDir;

    if (currentDir) {
      inputStore.markGamepadActivity(gp.id);

      // Handle range slider adjustment directly
      if (this.currentFocusedEl instanceof HTMLInputElement && this.currentFocusedEl.type === 'range') {
        if (currentDir === 'LEFT' || currentDir === 'RIGHT') {
          const holdDuration = now - this.heldStartTime;
          const interval = holdDuration >= GamepadEngine.FAST_REPEAT_AFTER_MS
            ? GamepadEngine.FAST_REPEAT_INTERVAL_MS
            : GamepadEngine.REPEAT_INTERVAL_MS;
          if (
            this.heldDirection !== currentDir ||
            (holdDuration >= GamepadEngine.INITIAL_REPEAT_DELAY_MS && now - this.lastStepTime >= interval)
          ) {
            if (currentDir === 'LEFT') this.currentFocusedEl.stepDown();
            else this.currentFocusedEl.stepUp();
            this.currentFocusedEl.dispatchEvent(new Event('input', { bubbles: true }));
            this.currentFocusedEl.dispatchEvent(new Event('change', { bubbles: true }));
            sound.playFocus();
            if (this.heldDirection !== currentDir) this.heldStartTime = now;
            this.heldDirection = currentDir;
            this.lastStepTime = now;
          }
          return true;
        }
      }

      if (this.heldDirection !== currentDir) {
        this.heldDirection = currentDir;
        this.heldStartTime = now;
        this.lastStepTime = now;
        const ev = new CustomEvent('app:gamepad-dir', { detail: { dir: currentDir }, cancelable: true });
        if (window.dispatchEvent(ev)) {
          this.navigateSpatial(currentDir, false);
        }
      } else {
        const holdDuration = now - this.heldStartTime;
        const interval = holdDuration >= GamepadEngine.FAST_REPEAT_AFTER_MS
          ? GamepadEngine.FAST_REPEAT_INTERVAL_MS
          : GamepadEngine.REPEAT_INTERVAL_MS;
        if (holdDuration >= GamepadEngine.INITIAL_REPEAT_DELAY_MS && now - this.lastStepTime >= interval) {
          this.lastStepTime = now;
          const ev = new CustomEvent('app:gamepad-dir', { detail: { dir: currentDir }, cancelable: true });
          if (window.dispatchEvent(ev)) {
            this.navigateSpatial(currentDir, true);
          }
        }
      }
    } else {
      this.heldDirection = null;
      this.heldStartTime = 0;
      this.lastStepTime = 0;
    }

    // 3. Action Buttons
    // A (0): Confirm / Activate
    this.handleButtonPress(gp, 0, () => {
      inputStore.markGamepadActivity(gp.id);
      sound.playSelect();
      const ev = new CustomEvent('app:btn-a', { cancelable: true });
      if (window.dispatchEvent(ev) && this.currentFocusedEl) {
        this.currentFocusedEl.click();
        if (this.currentFocusedEl instanceof HTMLInputElement || this.currentFocusedEl instanceof HTMLTextAreaElement) {
          TriggerSteamOSKeyboard().catch(() => {});
        }
      }
    });

    // B (1): Back / Close Modal
    this.handleButtonPress(gp, 1, () => {
      inputStore.markGamepadActivity(gp.id);
      sound.playBack();
      if (this.isModalActive()) {
        window.dispatchEvent(new CustomEvent('app:modal-close', { cancelable: true }));
      } else {
        this.dispatchBack();
      }
    });

    // X (2): Quick Action / Search
    this.handleButtonPress(gp, 2, () => {
      inputStore.markGamepadActivity(gp.id);
      sound.playSelect();
      const ev = new CustomEvent('app:btn-x', { cancelable: true });
      if (window.dispatchEvent(ev)) {
        window.dispatchEvent(new CustomEvent('app:toggle-search'));
        this.focusSearchInput();
        this.onSearch?.();
      }
    });

    // Y (3): Filter / Sort / Favorite
    this.handleButtonPress(gp, 3, () => {
      inputStore.markGamepadActivity(gp.id);
      sound.playSelect();
      const ev = new CustomEvent('app:btn-y', { cancelable: true });
      if (window.dispatchEvent(ev)) {
        window.dispatchEvent(new CustomEvent('app:toggle-filter'));
        this.focusFilterSelect();
        this.onFilter?.();
      }
    });

    // LB (4): Previous Tab / Sub-tab
    this.handleButtonPress(gp, 4, () => {
      inputStore.markGamepadActivity(gp.id);
      sound.playTab();
      const ev = new CustomEvent('app:subtab-prev', { cancelable: true });
      if (!window.dispatchEvent(ev)) return;
      if (this.isModalActive()) {
        window.dispatchEvent(new CustomEvent('app:gallery-prev'));
      } else {
        this.onTabChange?.('PREV');
      }
    });

    // RB (5): Next Tab / Sub-tab
    this.handleButtonPress(gp, 5, () => {
      inputStore.markGamepadActivity(gp.id);
      sound.playTab();
      const ev = new CustomEvent('app:subtab-next', { cancelable: true });
      if (!window.dispatchEvent(ev)) return;
      if (this.isModalActive()) {
        window.dispatchEvent(new CustomEvent('app:gallery-next'));
      } else {
        this.onTabChange?.('NEXT');
      }
    });

    // LT (6): Page Up
    this.handleButtonPress(gp, 6, () => {
      inputStore.markGamepadActivity(gp.id);
      const ev = new CustomEvent('app:trigger-lt', { cancelable: true });
      if (window.dispatchEvent(ev)) {
        sound.playMove();
        this.pageScrollActivePanel(-1);
      }
    });

    // RT (7): Page Down
    this.handleButtonPress(gp, 7, () => {
      inputStore.markGamepadActivity(gp.id);
      const ev = new CustomEvent('app:trigger-rt', { cancelable: true });
      if (window.dispatchEvent(ev)) {
        sound.playMove();
        this.pageScrollActivePanel(1);
      }
    });

    // Select / View (8): SteamOS Quick Access Menu (⋯)
    this.handleButtonPress(gp, 8, () => {
      inputStore.markGamepadActivity(gp.id);
      sound.playTab();
      window.dispatchEvent(new CustomEvent('app:toggle-qam'));
    });

    // Start / Menu (9): SteamOS Left Main Menu
    this.handleButtonPress(gp, 9, () => {
      inputStore.markGamepadActivity(gp.id);
      sound.playTab();
      window.dispatchEvent(new CustomEvent('app:toggle-menu'));
    });
    return true;
  }

  private handleButtonPress(gp: Gamepad, index: number, callback: () => void) {
    const isPressed = gp.buttons[index]?.pressed || false;
    const wasPressed = this.lastButtonsState[index] || false;
    if (isPressed && !wasPressed) {
      callback();
    }
    this.lastButtonsState[index] = isPressed;
  }

  public getFocusedElement(): HTMLElement | null {
    return this.currentFocusedEl;
  }

  /**
   * Returns the topmost visible modal/drawer scope root containing navigable items.
   */
  public getActiveScopeRoot(): HTMLElement | null {
    const modals = Array.from(document.querySelectorAll<HTMLElement>('[data-nav-zone="modal"]'));
    for (let i = modals.length - 1; i >= 0; i--) {
      const m = modals[i];
      if (!this.isElementVisible(m)) continue;
      const items = Array.from(
        m.querySelectorAll<HTMLElement>('[data-nav-item]:not([disabled]):not([style*="display: none"])')
      ).filter((el) => this.isElementVisible(el));
      if (items.length > 0) return m;
    }
    return null;
  }

  public isModalActive(): boolean {
    return this.getActiveScopeRoot() !== null;
  }

  public getNavItems(zone?: NavZone): HTMLElement[] {
    const modalRoot = this.getActiveScopeRoot();
    if (modalRoot) {
      return Array.from(
        modalRoot.querySelectorAll<HTMLElement>('[data-nav-item]:not([disabled]):not([style*="display: none"])')
      ).filter((el) => this.isElementVisible(el));
    }

    let selector = '[data-nav-item]:not([disabled]):not([style*="display: none"])';
    if (zone) {
      selector = `[data-nav-zone="${zone}"] [data-nav-item]:not([disabled]):not([style*="display: none"]), [data-nav-zone="${zone}"][data-nav-item]:not([disabled]):not([style*="display: none"])`;
    }
    return Array.from(document.querySelectorAll<HTMLElement>(selector)).filter((el) => this.isElementVisible(el));
  }

  public setFocus(el: HTMLElement | null, isRepeat = false) {
    if (this.currentFocusedEl && this.currentFocusedEl !== el) {
      this.currentFocusedEl.classList.remove('gamepad-focused');
    }

    this.currentFocusedEl = el;

    if (this.currentFocusedEl) {
      this.currentFocusedEl.classList.add('gamepad-focused');
      this.currentFocusedEl.focus({ preventScroll: true });
      sound.playFocus();

      const zoneEl = this.currentFocusedEl.closest<HTMLElement>('[data-nav-zone]');
      const zone = (zoneEl?.getAttribute('data-nav-zone') as NavZone) || 'list';
      this.activeZone = zone;
      this.zoneMemory.set(zone, this.currentFocusedEl);
      this.onZoneChange?.(zone);

      const shelf = this.currentFocusedEl.closest<HTMLElement>('[data-nav-orientation]');
      if (shelf) {
        this.shelfMemory.set(shelf, this.currentFocusedEl);
      }

      this.currentFocusedEl.scrollIntoView({
        block: zone === 'list' ? 'center' : 'nearest',
        inline: 'nearest',
        behavior: isRepeat ? 'auto' : 'smooth'
      });
    }
  }

  public focusFirstInZone(zone: NavZone): boolean {
    const modalRoot = this.getActiveScopeRoot();
    if (modalRoot && zone !== 'modal') {
      const modalItems = this.getNavItems();
      if (modalItems.length > 0) {
        this.setFocus(modalItems[0]);
        return true;
      }
      return false;
    }

    const remembered = this.zoneMemory.get(zone);
    if (remembered && document.body.contains(remembered) && this.isElementVisible(remembered)) {
      if (!modalRoot || modalRoot.contains(remembered)) {
        this.setFocus(remembered);
        return true;
      }
    }

    const items = this.getNavItems(zone);
    if (items.length > 0) {
      this.setFocus(items[0]);
      return true;
    }
    return false;
  }

  public retryFocusZone(zone: NavZone, maxAttempts = 6, intervalMs = 45): void {
    let attempts = 0;
    const tryFocus = () => {
      attempts++;
      if (this.focusFirstInZone(zone)) return;
      if (attempts < maxAttempts) {
        setTimeout(tryFocus, intervalMs);
      }
    };
    tryFocus();
  }

  public getActiveZones(): NavZone[] {
    const preferredOrder: NavZone[] = ['header', 'sidebar', 'list', 'grid', 'detail'];
    const activeOnScreen = new Set<NavZone>();

    const zoneElements = document.querySelectorAll<HTMLElement>('[data-nav-zone]');
    for (const el of Array.from(zoneElements)) {
      const zone = el.getAttribute('data-nav-zone') as NavZone;
      if (!zone || zone === 'modal') continue;
      const rect = el.getBoundingClientRect();
      if (rect.width > 0 && rect.height > 0 && el.querySelector('[data-nav-item]') !== null) {
        activeOnScreen.add(zone);
      }
    }
    return preferredOrder.filter((z) => activeOnScreen.has(z));
  }

  private focusSearchInput() {
    const input = document.querySelector<HTMLInputElement>('input[placeholder*="Поиск"], [data-nav-search]');
    if (input) {
      this.setFocus(input);
      input.select();
      TriggerSteamOSKeyboard().catch(() => {});
    }
  }

  private focusFilterSelect() {
    const select = document.querySelector<HTMLSelectElement>('select, [data-nav-filter]');
    if (select) {
      this.setFocus(select);
    }
  }

  private scrollActivePanel(amount: number) {
    if (this.currentFocusedEl) {
      let parent: HTMLElement | null = this.currentFocusedEl.parentElement;
      while (parent && parent !== document.body) {
        const overflowY = window.getComputedStyle(parent).overflowY;
        if ((overflowY === 'auto' || overflowY === 'scroll') && parent.scrollHeight > parent.clientHeight + 20) {
          parent.scrollTop += amount;
          return;
        }
        parent = parent.parentElement;
      }
    }
    const detailPanel = document.querySelector<HTMLElement>('[data-nav-zone="detail"], main');
    if (detailPanel) {
      detailPanel.scrollTop += amount;
      return;
    }
    window.scrollBy({ top: amount });
  }

  private pageScrollActivePanel(direction: -1 | 1) {
    const pageSize = Math.round(window.innerHeight * 0.65) * direction;
    this.scrollActivePanel(pageSize);

    setTimeout(() => {
      const items = this.getNavItems();
      if (items.length === 0) return;
      const viewCenterY = window.innerHeight / 2;
      const viewCenterX = window.innerWidth / 2;
      let bestItem: HTMLElement | null = null;
      let bestDist = Infinity;

      for (const item of items) {
        const rect = item.getBoundingClientRect();
        if (rect.bottom > 80 && rect.top < window.innerHeight - 80 && rect.right > 0 && rect.left < window.innerWidth) {
          const dist = Math.hypot(rect.left + rect.width / 2 - viewCenterX, rect.top + rect.height / 2 - viewCenterY);
          if (dist < bestDist) {
            bestDist = dist;
            bestItem = item;
          }
        }
      }
      if (bestItem && bestItem !== this.currentFocusedEl) {
        this.setFocus(bestItem, true);
      }
    }, 60);
  }

  private isElementVisible(el: HTMLElement): boolean {
    const rect = el.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return false;
    const style = window.getComputedStyle(el);
    return style.visibility !== 'hidden' && style.display !== 'none' && style.opacity !== '0';
  }

  private navigateSpatial(direction: Direction, isRepeat = false) {
    const items = this.getNavItems();
    if (items.length === 0) return;

    if (!this.currentFocusedEl || !document.body.contains(this.currentFocusedEl) || !items.includes(this.currentFocusedEl)) {
      const viewCenterY = window.innerHeight / 2;
      const viewCenterX = window.innerWidth / 2;
      let bestItem: HTMLElement = items[0];
      let bestDist = Infinity;

      for (const item of items) {
        const rect = item.getBoundingClientRect();
        if (rect.bottom > 0 && rect.top < window.innerHeight && rect.right > 0 && rect.left < window.innerWidth) {
          const dist = Math.hypot(rect.left + rect.width / 2 - viewCenterX, rect.top + rect.height / 2 - viewCenterY);
          if (dist < bestDist) {
            bestDist = dist;
            bestItem = item;
          }
        }
      }
      this.setFocus(bestItem, isRepeat);
      return;
    }

    const current = this.currentFocusedEl;
    const group = current.closest<HTMLElement>('[data-nav-orientation]');
    const orientation = group?.getAttribute('data-nav-orientation');

    // Shelf / row strict horizontal navigation
    if (group && orientation === 'horizontal') {
      const groupItems = items.filter((el) => group.contains(el));
      const idx = groupItems.indexOf(current);
      if (direction === 'LEFT') {
        if (idx > 0) this.setFocus(groupItems[idx - 1], isRepeat);
        return;
      }
      if (direction === 'RIGHT') {
        if (idx >= 0 && idx < groupItems.length - 1) this.setFocus(groupItems[idx + 1], isRepeat);
        return;
      }
      // UP / DOWN: jump strictly outside this horizontal shelf, preferring remembered shelf item.
      const outside = items.filter((el) => !group.contains(el));
      const target = this.pickSpatialCandidate(current, outside, direction);
      if (target) {
        const targetGroup = target.closest<HTMLElement>('[data-nav-orientation="horizontal"]');
        if (targetGroup) {
          const remembered = this.shelfMemory.get(targetGroup);
          if (remembered && outside.includes(remembered) && this.isElementVisible(remembered)) {
            this.setFocus(remembered, isRepeat);
            return;
          }
        }
        this.setFocus(target, isRepeat);
      } else if (direction === 'DOWN') {
        this.scrollActivePanel(240);
      } else if (direction === 'UP') {
        this.scrollActivePanel(-240);
      }
      return;
    }

    // Strict vertical list navigation
    if (group && orientation === 'vertical') {
      const groupItems = items.filter((el) => group.contains(el));
      const idx = groupItems.indexOf(current);
      if (direction === 'UP' && idx > 0) {
        this.setFocus(groupItems[idx - 1], isRepeat);
        return;
      }
      if (direction === 'DOWN' && idx >= 0 && idx < groupItems.length - 1) {
        this.setFocus(groupItems[idx + 1], isRepeat);
        return;
      }
    }

    const best = this.pickSpatialCandidate(current, items, direction);
    if (best) {
      const targetGroup = best.closest<HTMLElement>('[data-nav-orientation="horizontal"]');
      if (targetGroup && (direction === 'UP' || direction === 'DOWN') && !targetGroup.contains(current)) {
        const remembered = this.shelfMemory.get(targetGroup);
        if (remembered && items.includes(remembered) && this.isElementVisible(remembered)) {
          this.setFocus(remembered, isRepeat);
          return;
        }
      }
      this.setFocus(best, isRepeat);
    } else if (direction === 'DOWN') {
      this.scrollActivePanel(220);
    } else if (direction === 'UP') {
      this.scrollActivePanel(-220);
    }
  }

  /**
   * Returns true if another visible nav item exists in the given direction
   * inside the specified zone relative to the currently focused element.
   */
  public hasSpatialCandidateInZone(direction: Direction, zone: NavZone): boolean {
    if (!this.currentFocusedEl || !document.body.contains(this.currentFocusedEl)) return false;
    const hGroup = this.currentFocusedEl.closest<HTMLElement>('[data-nav-orientation="horizontal"]');
    if (hGroup && (direction === 'LEFT' || direction === 'RIGHT')) {
      const groupItems = this.getNavItems(zone).filter((el) => hGroup.contains(el));
      const idx = groupItems.indexOf(this.currentFocusedEl);
      if (idx >= 0) {
        return direction === 'LEFT' ? idx > 0 : idx < groupItems.length - 1;
      }
    }
    const pool = this.getNavItems(zone).filter((el) => el !== this.currentFocusedEl);
    if (pool.length === 0) return false;
    return this.pickSpatialCandidate(this.currentFocusedEl, pool, direction) !== null;
  }

  private pickSpatialCandidate(current: HTMLElement, pool: HTMLElement[], direction: Direction): HTMLElement | null {
    const currentRect = current.getBoundingClientRect();
    const currentZone = current.closest('[data-nav-zone]');
    const map = new Map<string, HTMLElement>();
    const candidates = [];

    for (let i = 0; i < pool.length; i++) {
      const item = pool[i];
      if (item === current) continue;
      const id = String(i);
      map.set(id, item);
      candidates.push({
        id,
        rect: item.getBoundingClientRect(),
        sameZone: item.closest('[data-nav-zone]') === currentZone
      });
    }

    const bestId = pickBestSpatialCandidate(currentRect, candidates, direction);
    return bestId !== null ? map.get(bestId) ?? null : null;
  }
}

export const gamepad = new GamepadEngine();
