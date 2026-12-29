import { detectGamepadKind, type InputDeviceKind } from './controllerGlyphs';

class InputStore {
  activeInputKind = $state<InputDeviceKind>('keyboard');
  isGamepadConnected = $state<boolean>(false);
  controllerKind = $state<'xbox' | 'playstation' | 'steamdeck'>('xbox');
  controllerName = $state<string>('');

  setGamepadConnected(connected: boolean, id: string) {
    this.isGamepadConnected = connected;
    if (connected) {
      const kind = detectGamepadKind(id);
      this.controllerKind = kind;
      this.controllerName = id || '';
      this.activeInputKind = kind;
    } else {
      this.controllerName = '';
      this.activeInputKind = 'keyboard';
    }
  }

  markGamepadActivity(id?: string) {
    if (id) {
      const kind = detectGamepadKind(id);
      this.controllerKind = kind;
      this.controllerName = id;
    }
    this.isGamepadConnected = true;
    this.activeInputKind = this.controllerKind;
  }

  markKeyboardActivity() {
    this.activeInputKind = 'keyboard';
  }
}

export const inputStore = new InputStore();
