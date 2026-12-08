import { reactive, watch } from 'vue';

export type RightClickMode = 'paste' | 'menu';
export type AppTheme = 'dark' | 'warm';

export interface TerminalPreferences {
  theme: AppTheme;
  fontSize: number;
  copyOnSelect: boolean;
  ctrlVPaste: boolean;
  rightClickMode: RightClickMode;
  sidebarWidth: number;
  quickBarOpen: boolean;
}

const STORAGE_KEY = 'netops_terminal_prefs';
export const DEFAULT_FONT_SIZE = 13.5;
export const MIN_FONT_SIZE = 10;
export const MAX_FONT_SIZE = 28;
export const MIN_SIDEBAR_WIDTH = 200;
export const MAX_SIDEBAR_WIDTH = 520;

function loadPrefs(): TerminalPreferences {
  const defaults: TerminalPreferences = {
    theme: 'dark',
    fontSize: DEFAULT_FONT_SIZE,
    copyOnSelect: true,
    ctrlVPaste: true,
    rightClickMode: 'paste',
    sidebarWidth: 280,
    quickBarOpen: true,
  };
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return defaults;
    const parsed = JSON.parse(raw) as Partial<TerminalPreferences> & { rightClickPaste?: boolean };

    let rcMode: RightClickMode = defaults.rightClickMode;
    if (parsed.rightClickMode === 'paste' || parsed.rightClickMode === 'menu') {
      rcMode = parsed.rightClickMode;
    } else if (typeof parsed.rightClickPaste === 'boolean') {
      rcMode = parsed.rightClickPaste ? 'paste' : 'menu';
    }

    const theme: AppTheme = parsed.theme === 'warm' || parsed.theme === 'dark' ? parsed.theme : defaults.theme;

    return {
      theme,
      fontSize:
        typeof parsed.fontSize === 'number' && parsed.fontSize >= MIN_FONT_SIZE && parsed.fontSize <= MAX_FONT_SIZE
          ? parsed.fontSize
          : defaults.fontSize,
      copyOnSelect: typeof parsed.copyOnSelect === 'boolean' ? parsed.copyOnSelect : defaults.copyOnSelect,
      ctrlVPaste: typeof parsed.ctrlVPaste === 'boolean' ? parsed.ctrlVPaste : defaults.ctrlVPaste,
      rightClickMode: rcMode,
      sidebarWidth:
        typeof parsed.sidebarWidth === 'number' &&
        parsed.sidebarWidth >= MIN_SIDEBAR_WIDTH &&
        parsed.sidebarWidth <= MAX_SIDEBAR_WIDTH
          ? parsed.sidebarWidth
          : defaults.sidebarWidth,
      quickBarOpen: typeof parsed.quickBarOpen === 'boolean' ? parsed.quickBarOpen : defaults.quickBarOpen,
    };
  } catch {
    return defaults;
  }
}

export const terminalPrefs = reactive<TerminalPreferences>(loadPrefs());

function applyDomTheme(theme: AppTheme) {
  if (typeof document !== 'undefined') {
    document.documentElement.setAttribute('data-theme', theme);
  }
}

applyDomTheme(terminalPrefs.theme);

watch(
  () => terminalPrefs.theme,
  (theme) => {
    applyDomTheme(theme);
  },
  { immediate: true },
);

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

export function setAppTheme(theme: AppTheme): void {
  terminalPrefs.theme = theme;
}

export function toggleAppTheme(): AppTheme {
  terminalPrefs.theme = terminalPrefs.theme === 'warm' ? 'dark' : 'warm';
  return terminalPrefs.theme;
}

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
