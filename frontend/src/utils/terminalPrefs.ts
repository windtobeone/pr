import { reactive, watch } from 'vue';

export interface TerminalPreferences {
  fontSize: number;
  copyOnSelect: boolean;
  ctrlVPaste: boolean;
  rightClickPaste: boolean;
}

const STORAGE_KEY = 'netops_terminal_prefs';
export const DEFAULT_FONT_SIZE = 13.5;
export const MIN_FONT_SIZE = 10;
export const MAX_FONT_SIZE = 28;

function loadPrefs(): TerminalPreferences {
  const defaults: TerminalPreferences = {
    fontSize: DEFAULT_FONT_SIZE,
    copyOnSelect: true,
    ctrlVPaste: true,
    rightClickPaste: true,
  };
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return defaults;
    const parsed = JSON.parse(raw) as Partial<TerminalPreferences>;
    return {
      fontSize:
        typeof parsed.fontSize === 'number' && parsed.fontSize >= MIN_FONT_SIZE && parsed.fontSize <= MAX_FONT_SIZE
          ? parsed.fontSize
          : defaults.fontSize,
      copyOnSelect: typeof parsed.copyOnSelect === 'boolean' ? parsed.copyOnSelect : defaults.copyOnSelect,
      ctrlVPaste: typeof parsed.ctrlVPaste === 'boolean' ? parsed.ctrlVPaste : defaults.ctrlVPaste,
      rightClickPaste: typeof parsed.rightClickPaste === 'boolean' ? parsed.rightClickPaste : defaults.rightClickPaste,
    };
  } catch {
    return defaults;
  }
}

export const terminalPrefs = reactive<TerminalPreferences>(loadPrefs());

watch(
  terminalPrefs,
  (val) => {
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(val));
    } catch {
      // Ignore storage quota errors
    }
  },
  { deep: true },
);

export function adjustFontSize(delta: number): number {
  const next = Math.round((terminalPrefs.fontSize + delta) * 2) / 2;
  terminalPrefs.fontSize = Math.min(MAX_FONT_SIZE, Math.max(MIN_FONT_SIZE, next));
  return terminalPrefs.fontSize;
}

export function resetFontSize(): number {
  terminalPrefs.fontSize = DEFAULT_FONT_SIZE;
  return terminalPrefs.fontSize;
}

export async function copyTextToClipboard(text: string): Promise<boolean> {
  if (!text) return false;
  if (navigator.clipboard && navigator.clipboard.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Fallback for non-HTTPS contexts
    }
  }
  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.left = '-9999px';
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}

export async function readTextFromClipboard(): Promise<{
  ok: boolean;
  text: string;
  blockedByHttp: boolean;
}> {
  if (!navigator.clipboard || !navigator.clipboard.readText) {
    return { ok: false, text: '', blockedByHttp: !window.isSecureContext };
  }
  try {
    const text = await navigator.clipboard.readText();
    return { ok: true, text, blockedByHttp: false };
  } catch {
    return { ok: false, text: '', blockedByHttp: !window.isSecureContext };
  }
}

