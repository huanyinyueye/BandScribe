import { useCallback, useEffect, useLayoutEffect, useMemo, useState } from 'react';
import type { AlphaTabApi } from '@coderline/alphatab';
import { askConfirm } from '../shared/Dialog';
import { currentLang, t } from '../shared/i18n';
import { I } from '../shared/icons';
import { openShareConsent, SHARE_CONSENT_CHANGED } from './SharedConsent';
import { sharedApi, type SharedBar, type SharedChoice, type SharedNote, type SharedOption, type SharedView } from './sharedApi';
import './shared.css';

export type SharedFixes = {
  view: SharedView | null;
  error: string;
  notice: string;
  busy: boolean;
  load: (refresh?: boolean) => Promise<void>;
  apply: (version: { score_hash: string; revision: number }, choices: SharedChoice[], majority?: boolean) => Promise<number>;
  report: (option: SharedOption) => Promise<void>;
  barsAt: (bar: number) => SharedBar[];
};

const message = (failure: unknown) => (failure instanceof Error ? failure.message : t('community.failed'));

/** Other people's corrections of this recording, placed on this project's bars by the backend. */
export function useSharedFixes(projectId: string, scoreVersion: string, enabled: boolean): SharedFixes {
  const [view, setView] = useState<SharedView | null>(null);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [busy, setBusy] = useState(false);

  const load = useCallback(async (refresh = false) => {
    if (!enabled) return;
    setBusy(true);
    setError('');
    try {
      setView(await sharedApi.view(projectId, refresh));
    } catch (failure) {
      setError(message(failure));
    } finally {
      setBusy(false);
    }
  }, [projectId, enabled]);
  // The backend re-places the cached corrections on the current bars after every edit.
  useEffect(() => { void load(); }, [load, scoreVersion]);
  useEffect(() => {
    const reload = () => void load(true);
    window.addEventListener(SHARE_CONSENT_CHANGED, reload);
    return () => window.removeEventListener(SHARE_CONSENT_CHANGED, reload);
  }, [load]);

  const apply = useCallback(async (version: { score_hash: string; revision: number }, choices: SharedChoice[], majority = false) => {
    setBusy(true);
    setError('');
    try {
      const answer = await sharedApi.apply(projectId, version, choices, majority);
      setView(answer.view);
      return answer.applied;
    } catch (failure) {
      setError(message(failure));
      return 0;
    } finally {
      setBusy(false);
    }
  }, [projectId]);

  const report = useCallback(async (option: SharedOption) => {
    if (!await askConfirm({ title: t('community.reportTitle'), body: t('community.reportBody'), confirm: t('community.report'), danger: true })) return;
    try {
      await sharedApi.report(projectId, option.ids);
      setError('');
      setNotice(t('community.reported'));
    } catch (failure) {
      setError(message(failure));
    }
  }, [projectId]);

  const barsAt = useCallback((bar: number) => view?.bars.filter((entry) => entry.bar === bar) ?? [], [view]);
  return { view, error, notice, busy, load, apply, report, barsAt };
}

/** A small icon above each bar someone else corrected; it opens that bar in the editor. */
export function SharedBarMarks({ api, ready, host, view, onOpen }: {
  api: AlphaTabApi | null; ready: boolean; host: HTMLDivElement | null; view: SharedView | null;
  onOpen: (bar: number, track: string) => void;
}) {
  const [marks, setMarks] = useState<{ bar: number; track: string; count: number; left: number; top: number }[]>([]);
  useLayoutEffect(() => {
    const lookup = api?.boundsLookup;
    if (!ready || !lookup || !host || !view?.bars.length) { setMarks([]); return; }
    const byBar = new Map<number, SharedBar[]>();
    for (const entry of view.bars) {
      if (entry.options.some((option) => !option.applied)) byBar.set(entry.bar, [...(byBar.get(entry.bar) ?? []), entry]);
    }
    const next = [];
    for (const [bar, entries] of byBar) {
      const bounds = lookup.findMasterBarByIndex(bar)?.realBounds;
      if (!bounds) continue;
      const count = Math.max(...entries.map((entry) => entry.options.reduce((sum, option) => sum + option.count, 0)));
      next.push({ bar, track: entries[0].track, count, left: host.offsetLeft + bounds.x + bounds.w - 20, top: host.offsetTop + bounds.y - 2 });
    }
    setMarks(next);
  }, [api, ready, host, view]);
  return (
    <>
      {marks.map((mark) => (
        <button key={mark.bar} type="button" className="sh-mark" style={{ left: mark.left, top: mark.top }}
          title={t('community.markTitle', { bar: mark.bar + 1, count: mark.count })}
          aria-label={t('community.markTitle', { bar: mark.bar + 1, count: mark.count })}
          onClick={() => onOpen(mark.bar, mark.track)}><I.people size={15} /></button>
      ))}
    </>
  );
}

const quarters = (text: string) => {
  const [n, d] = text.split('/').map(Number);
  return d ? n / d : 0;
};
const NAMES = ['C', 'C#', 'D', 'D#', 'E', 'F', 'F#', 'G', 'G#', 'A', 'A#', 'B'];
const noteName = (pitch: number) => `${NAMES[pitch % 12]}${Math.floor(pitch / 12) - 1}`;

/** A tiny piano roll of one correction: time across, pitch up. */
function Preview({ notes, length }: { notes: SharedNote[]; length: number }) {
  const W = 180, H = 44;
  const pitches = notes.map((note) => note[2]);
  const low = Math.min(...pitches, 60) - 1, high = Math.max(...pitches, low + 12) + 1;
  const y = (pitch: number) => H - 3 - ((pitch - low) / (high - low)) * (H - 6);
  const label = notes.map((note) => noteName(note[2])).join(' ');
  return (
    <svg className="sh-prev" viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label={t('community.previewLabel', { notes: label })}>
      {Array.from({ length: Math.max(1, Math.round(length)) }, (_, beat) => (
        <line key={beat} className="sh-beat" x1={(beat / length) * W} x2={(beat / length) * W} y1={0} y2={H} />
      ))}
      {notes.map((note, index) => (
        <rect key={index} className="sh-note" x={(quarters(note[0]) / length) * W + 1} y={y(note[2]) - 2}
          width={Math.max(3, (quarters(note[1]) / length) * W - 2)} height={4} rx={1.5}>
          <title>{noteName(note[2])}{note[3] != null ? ` · ${note[3]}/${note[4]}` : ''}{note[6].length ? ` · ${note[6].join(', ')}` : ''}</title>
        </rect>
      ))}
    </svg>
  );
}

/** The editor's "other people's corrections" block for one (track, bar), and the whole-song majority button. */
export function SharedOptions({ shared, track, bar, barLength, version, blocked, onApplied }: {
  shared: SharedFixes; track: string | null; bar: number; barLength: number;
  version: { score_hash: string; revision: number } | null; blocked: boolean; onApplied: (count: number) => void;
}) {
  const { view, error, busy } = shared;
  const entry = useMemo(() => view?.bars.find((item) => item.track === track && item.bar === bar), [view, track, bar]);
  if (!view) return error ? <p className="msg bad sh-msg" role="alert"><I.error />{error}</p> : null;
  const off = view.consent !== 'granted';
  const apply = async (choices: SharedChoice[], majority = false) => {
    if (!version) return;
    const count = await shared.apply(version, choices, majority);
    if (count) onApplied(count);
  };
  return (
    <section className="sh" aria-label={t('community.others')}>
      <div className="sh-h">
        <I.people />
        <span className="sh-t">{t('community.others')}</span>
        <span className="spacer" />
        {!off && !view.opted_out && (
          <button type="button" className="tbtn" disabled={busy} title={view.fetched ? t('community.fetched', { time: new Date(view.fetched).toLocaleString(currentLang()) }) : t('community.refresh')}
            aria-label={t('community.refresh')} onClick={() => void shared.load(true)}><I.refresh /></button>
        )}
      </div>
      {off ? (
        <>
          <p className="sh-note-text">{t('community.othersOff')}</p>
          <button type="button" className="btn" onClick={openShareConsent}><I.people />{t('community.turnOn')}</button>
        </>
      ) : view.opted_out ? (
        <p className="sh-note-text">{t('community.optedOut')}</p>
      ) : !view.song_known && !view.bars.length ? (
        <p className="sh-note-text">{t('community.unknownSong')}</p>
      ) : (
        <>
          {!entry?.options.length && <p className="sh-note-text">{t('community.none')}</p>}
          {blocked && entry?.options.length ? <p className="msg warn"><I.warn />{t('community.draftFirst')}</p> : null}
          {entry?.options.map((option) => (
            <div key={option.variant} className={`sh-opt ${option.applied ? 'applied' : ''}`}>
              <div className="sh-opt-h">
                <span className="sh-count"><I.people size={14} />{t('community.people', { count: option.count })}</span>
                <span className="spacer" />
                <button type="button" className="tbtn sm" title={t('community.report')} aria-label={t('community.report')}
                  onClick={() => void shared.report(option)}><I.flag size={14} /></button>
                <button type="button" className="btn sm primary" disabled={blocked || busy || option.applied || !version}
                  onClick={() => void apply([{ track: entry.track, bar: entry.bar, variant: option.variant }])}>
                  <I.check />{t('community.apply')}</button>
              </div>
              <Preview notes={option.notes} length={barLength} />
              {option.applied && <p className="sh-flag"><I.ok size={14} />{t('community.applied')}</p>}
              {!option.applied && option.model_differs && <p className="sh-flag"><I.info size={14} />{t('community.modelDiffers')}</p>}
              {!option.applied && option.retune && <p className="sh-flag"><I.guitar size={14} />{t('community.retune')}</p>}
            </div>
          ))}
          {view.majority > 0 && (
            <div className="sh-all">
              <button type="button" className="btn" disabled={blocked || busy || !version}
                onClick={() => void apply([], true)}><I.people />{t('community.applyMajority', { count: view.majority })}</button>
              <p className="sh-note-text">{t('community.applyMajorityHint')}</p>
            </div>
          )}
          {view.unaligned > 0 && <p className="sh-note-text">{t('community.unaligned', { count: view.unaligned })}</p>}
        </>
      )}
      {shared.notice && <p className="msg" role="status"><I.ok />{shared.notice}</p>}
      {(error || view.error) && <p className="msg bad" role="alert"><I.error />{error || view.error}</p>}
    </section>
  );
}
