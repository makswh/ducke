export type InputDeviceKind = 'xbox' | 'playstation' | 'steamdeck' | 'keyboard';

export type ButtonAction =
  | 'confirm'
  | 'back'
  | 'action_x'
  | 'action_y'
  | 'lb'
  | 'rb'
  | 'bumper_lr'
  | 'lt'
  | 'rt'
  | 'trigger_lr'
  | 'menu'
  | 'qam'
  | 'dpad'
  | 'move_lr'
  | 'move_ud';

const XBOX_RE = /xbox|045e|xinput/i;
const PLAYSTATION_RE = /dualsense|dualshock|054c|wireless controller|ps4|ps5|playstation/i;
const STEAMDECK_RE = /steam|valve|28de|deck/i;

const GLYPH_LABELS: Record<InputDeviceKind, Record<ButtonAction, string>> = {
  xbox: {
    confirm: 'A',
    back: 'B',
    action_x: 'X',
    action_y: 'Y',
    lb: 'LB',
    rb: 'RB',
    bumper_lr: 'LB / RB',
    lt: 'LT',
    rt: 'RT',
    trigger_lr: 'LT / RT',
    menu: 'MENU',
    qam: 'VIEW',
    dpad: 'D-PAD',
    move_lr: '←/→',
    move_ud: '↑/↓'
  },
  playstation: {
    confirm: '✕',
    back: '○',
    action_x: '□',
    action_y: '△',
    lb: 'L1',
    rb: 'R1',
    bumper_lr: 'L1 / R1',
    lt: 'L2',
    rt: 'R2',
    trigger_lr: 'L2 / R2',
    menu: 'OPT',
    qam: 'SHARE',
    dpad: 'D-PAD',
    move_lr: '←/→',
    move_ud: '↑/↓'
  },
  steamdeck: {
    confirm: 'A',
    back: 'B',
    action_x: 'X',
    action_y: 'Y',
    lb: 'L1',
    rb: 'R1',
    bumper_lr: 'L1 / R1',
    lt: 'L2',
    rt: 'R2',
    trigger_lr: 'L2 / R2',
    menu: 'STEAM',
    qam: '⋯',
    dpad: 'D-PAD',
    move_lr: '←/→',
    move_ud: '↑/↓'
  },
  keyboard: {
    confirm: 'Enter',
    back: 'Esc',
    action_x: 'X',
    action_y: 'Y',
    lb: 'Q',
    rb: 'E',
    bumper_lr: 'Q / E',
    lt: 'PgUp',
    rt: 'PgDn',
    trigger_lr: 'PgUp / PgDn',
    menu: 'Tab',
    qam: 'Ctrl+Q',
    dpad: 'Стрелки',
    move_lr: '←/→',
    move_ud: '↑/↓'
  }
};

/**
 * Classifies a browser Gamepad.id string into a controller glyph family.
 */
export function detectGamepadKind(id: string): 'xbox' | 'playstation' | 'steamdeck' {
  if (!id) return 'xbox';
  if (XBOX_RE.test(id)) return 'xbox';
  if (PLAYSTATION_RE.test(id)) return 'playstation';
  if (STEAMDECK_RE.test(id)) return 'steamdeck';
  return 'xbox';
}

/**
 * Returns the concise button glyph text for a logical action and active input device.
 */
export function getGlyphLabel(action: ButtonAction, kind: InputDeviceKind): string {
  return GLYPH_LABELS[kind]?.[action] ?? GLYPH_LABELS.xbox[action];
}
