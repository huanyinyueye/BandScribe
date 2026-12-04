import { useSyncExternalStore } from 'react';
import type { Key } from './i18n';

// What the review and stems pages show. Everything starts on; the choice is kept in this
// browser profile (the desktop WebView keeps one per Windows user).
export type ShowKey = 'roll' | 'rollWave' | 'timeline' | 'stemWaves' | 'practice';
export type Show = Record<ShowKey, boolean>;

// label is a dictionary key, looked up at render time.
export const SHOW_ITEMS: { key: ShowKey; label: Key }[] = [
  { key: 'roll', label: 'shared.showRoll' },
  { key: 'rollWave', label: 'shared.showRollWave' },
  { key: 'timeline', label: 'shared.showTimeline' },
  { key: 'stemWaves', label: 'shared.showStemWaves' },
  { key: 'practice', label: 'shared.showPractice' },
];

const KEY = 'bs.show';
const DEFAULTS: Show = { roll: true, rollWave: true, timeline: true, stemWaves: true, practice: true };
const listeners = new Set<() => void>();

function read(): Show {
  try {
    const saved = JSON.parse(localStorage.getItem(KEY) ?? '{}');
    return { ...DEFAULTS, ...(saved && typeof saved === 'object' ? saved : {}) };
  } catch {
    return DEFAULTS;
  }
}

let current = read();

export function setShow(key: ShowKey, on: boolean) {
  current = { ...current, [key]: on };
  try { localStorage.setItem(KEY, JSON.stringify(current)); } catch { /* storage off: keep for this session */ }
  listeners.forEach((listener) => listener());
}

const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
};

export function useShow(): Show {
  return useSyncExternalStore(subscribe, () => current);
}

// 進階模式: the rarer, powerful tools. Off by default. The desktop shell owns the switch
// (設定) and sends it with the panel state; the browser shell keeps its own here.
const ADVANCED_KEY = 'bs.advanced';
const advancedListeners = new Set<() => void>();
let advanced = (() => { try { return localStorage.getItem(ADVANCED_KEY) === '1'; } catch { return false; } })();

export function setAdvanced(on: boolean) {
  if (on === advanced) return;
  advanced = on;
  try { localStorage.setItem(ADVANCED_KEY, on ? '1' : '0'); } catch { /* storage off: keep for this session */ }
  advancedListeners.forEach((listener) => listener());
}

export function useAdvanced(): boolean {
  return useSyncExternalStore((listener) => {
    advancedListeners.add(listener);
    return () => { advancedListeners.delete(listener); };
  }, () => advanced);
}
