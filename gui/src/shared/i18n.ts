import { createElement, Fragment, ReactNode, useSyncExternalStore } from 'react';
// One dictionary for the shell, the API and these pages: internal/i18n/locales/<lang>/<namespace>.json.
// To add words: put the key in the namespace file of BOTH languages, then t('<namespace>.<key>').
// A new namespace file also needs a line in each of the two objects below.
import zhCommon from '../../../internal/i18n/locales/zh-TW/common.json';
import zhApp from '../../../internal/i18n/locales/zh-TW/app.json';
import zhReview from '../../../internal/i18n/locales/zh-TW/review.json';
import zhEditors from '../../../internal/i18n/locales/zh-TW/editors.json';
import zhScoreio from '../../../internal/i18n/locales/zh-TW/scoreio.json';
import zhExport from '../../../internal/i18n/locales/zh-TW/export.json';
import zhShared from '../../../internal/i18n/locales/zh-TW/shared.json';
import zhTimeline from '../../../internal/i18n/locales/zh-TW/timeline.json';
import zhCorrections from '../../../internal/i18n/locales/zh-TW/corrections.json';
import zhPlayalong from '../../../internal/i18n/locales/zh-TW/playalong.json';
import zhArrange from '../../../internal/i18n/locales/zh-TW/arrange.json';
import zhChords from '../../../internal/i18n/locales/zh-TW/chords.json';
import zhCommunity from '../../../internal/i18n/locales/zh-TW/community.json';
import enCommon from '../../../internal/i18n/locales/en/common.json';
import enApp from '../../../internal/i18n/locales/en/app.json';
import enReview from '../../../internal/i18n/locales/en/review.json';
import enEditors from '../../../internal/i18n/locales/en/editors.json';
import enScoreio from '../../../internal/i18n/locales/en/scoreio.json';
import enExport from '../../../internal/i18n/locales/en/export.json';
import enShared from '../../../internal/i18n/locales/en/shared.json';
import enTimeline from '../../../internal/i18n/locales/en/timeline.json';
import enCorrections from '../../../internal/i18n/locales/en/corrections.json';
import enPlayalong from '../../../internal/i18n/locales/en/playalong.json';
import enArrange from '../../../internal/i18n/locales/en/arrange.json';
import enChords from '../../../internal/i18n/locales/en/chords.json';
import enCommunity from '../../../internal/i18n/locales/en/community.json';

const zh = {
  common: zhCommon, app: zhApp, review: zhReview, editors: zhEditors,
  scoreio: zhScoreio, export: zhExport, shared: zhShared, timeline: zhTimeline, corrections: zhCorrections, playalong: zhPlayalong,
  arrange: zhArrange, chords: zhChords, community: zhCommunity,
};
type Dict = typeof zh;
// English must have the same namespaces; a key missing there falls back to 繁中 (the CJK scan catches it).
const en: { [N in keyof Dict]: Partial<Record<keyof Dict[N], string>> } = {
  common: enCommon, app: enApp, review: enReview, editors: enEditors,
  scoreio: enScoreio, export: enExport, shared: enShared, timeline: enTimeline, corrections: enCorrections, playalong: enPlayalong,
  arrange: enArrange, chords: enChords, community: enCommunity,
};

export type Key = { [N in keyof Dict]: `${N & string}.${keyof Dict[N] & string}` }[keyof Dict];
export type Lang = 'zh-TW' | 'en';
type Args = Record<string, string | number>;

const STORAGE = 'bs.lang';
const COOKIE = 'bandscribe-lang';

export function normalizeLang(tag: string | null | undefined): Lang | null {
  if (!tag) return null;
  return tag.toLowerCase().startsWith('zh') ? 'zh-TW' : 'en';
}

// The browser shell's saved choice ('' = follow the system); the desktop shell sends its own.
export function savedLangChoice(): '' | Lang {
  try { return normalizeLang(localStorage.getItem(STORAGE)) ?? ''; } catch { return ''; }
}

function initialLang(): Lang {
  const params = new URLSearchParams(location.search);
  return normalizeLang(params.get('lang')) ?? normalizeLang(savedLangChoice())
    ?? normalizeLang(navigator.language) ?? 'zh-TW';
}

let lang: Lang = initialLang();
const listeners = new Set<() => void>();

function apply() {
  document.documentElement.lang = lang;
  // The backend translates its error messages from this cookie (or the X-BandScribe-Lang header).
  document.cookie = `${COOKIE}=${lang}; path=/; SameSite=Strict`;
}
apply();

export const currentLang = () => lang;

/** Switch the language now; `remember` keeps the browser shell's choice ('' = system). */
export function setLang(next: Lang, remember?: '' | Lang) {
  if (remember !== undefined) {
    try { if (remember) localStorage.setItem(STORAGE, remember); else localStorage.removeItem(STORAGE); } catch { /* storage off */ }
  }
  if (next === lang) return;
  lang = next;
  apply();
  listeners.forEach((listener) => listener());
}

/** Re-render on a language switch; call once near the root. */
export function useLang(): Lang {
  return useSyncExternalStore((listener) => {
    listeners.add(listener);
    return () => { listeners.delete(listener); };
  }, () => lang);
}

function lookup(key: string, args?: Args): string {
  const dot = key.indexOf('.');
  const ns = key.slice(0, dot) as keyof Dict;
  const name = key.slice(dot + 1);
  const table = (lang === 'en' ? en[ns] : zh[ns]) as Record<string, string> | undefined;
  const fallback = zh[ns] as Record<string, string> | undefined;
  const one = args?.count === 1 ? table?.[`${name}_one`] : undefined;
  return one ?? table?.[name] ?? fallback?.[name] ?? key;
}

/** The text for key in the current language; {name} placeholders filled from args. */
export function t(key: Key, args?: Args): string {
  const text = lookup(key, args);
  if (!args) return text;
  return text.replace(/\{(\w+)\}/g, (match, name: string) => (name in args ? String(args[name]) : match));
}

/** Like t, but placeholders may be elements: tn('review.hint', { key: <kbd>R</kbd> }). */
export function tn(key: Key, args: Record<string, ReactNode>): ReactNode {
  const parts = lookup(key, args as Args).split(/\{(\w+)\}/);
  return createElement(Fragment, null, ...parts.map((part, i) => (i % 2 ? (args[part] ?? `{${part}}`) : part)));
}
