import { useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { I } from '../shared/icons';
import { t, type Key } from '../shared/i18n';
import { useAdvanced } from '../shared/show';
import { reviewApi, type Review, type ReviewInstrument } from './reviewApi';
import './InstrumentSwitch.css';

// 換成…: re-arrange one track for another instrument (internal/arrange). Simple mode is one
// choice; 進階模式 adds keeping the original, which line a single-note instrument keeps, and the octave.

const GROUPS = ['guitar', 'bass', 'keys', 'strings', 'woodwind', 'brass', 'voice'] as const;
const groupIcon = (group: string) => {
  switch (group) {
    case 'guitar': return <I.guitar size={14} />;
    case 'bass': return <I.bass size={14} />;
    case 'keys': return <I.piano size={14} />;
    case 'voice': return <I.vocals size={14} />;
    default: return <I.note size={14} />;
  }
};
const camel = (id: string) => id.replace(/-(\w)/g, (_, letter: string) => letter.toUpperCase());
export const instrumentName = (instrument: ReviewInstrument) => {
  const key = `arrange.i_${camel(instrument.id)}` as Key;
  const text = t(key);
  return text === key ? instrument.name : text;
};

export function InstrumentSwitch({ projectId, review, trackId, onClose, onSwitched }: {
  projectId: string;
  review: Review;
  trackId: string;
  onClose: () => void;
  onSwitched: (message: string) => Promise<void> | void;
}) {
  const advanced = useAdvanced();
  const track = review.tracks.find((entry) => entry.id === trackId);
  const current = typeof track?.info?.instrument === 'string' ? track.info.instrument : '';
  const [choice, setChoice] = useState('');
  const [keep, setKeep] = useState(false);
  const [line, setLine] = useState('auto');
  const [octave, setOctave] = useState('auto');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const chosen = review.instruments.find((entry) => entry.id === choice);

  useEffect(() => {
    const key = (event: KeyboardEvent) => { if (event.key === 'Escape' && !busy) onClose(); };
    window.addEventListener('keydown', key);
    return () => window.removeEventListener('keydown', key);
  }, [busy, onClose]);

  if (!track) return null;
  const apply = async () => {
    if (!chosen || busy) return;
    setBusy(true);
    setError('');
    try {
      const name = instrumentName(chosen);
      const options: Record<string, unknown> = { track_id: trackId, instrument: chosen.id, name, keep_original: keep };
      if (advanced && line !== 'auto') options.line = line;
      if (advanced && octave !== 'auto') options.octave = Number(octave);
      await reviewApi.edit(projectId, review, 'switch-instrument', options);
      const latest = await reviewApi.load(projectId);
      const after = keep
        ? latest.tracks.find((entry) => !review.tracks.some((old) => old.id === entry.id))
        : latest.tracks.find((entry) => entry.id === trackId);
      const kept = after?.notes ?? 0;
      const dropped = Math.max(0, track.notes - kept);
      await onSwitched(dropped > 0 ? t('arrange.doneDropped', { name, kept, dropped }) : t('arrange.done', { name, kept }));
      onClose();
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : t('arrange.failed'));
    } finally {
      setBusy(false);
    }
  };

  return createPortal(
    <div className="dlg-scrim" onMouseDown={(event) => { if (event.target === event.currentTarget && !busy) onClose(); }}>
      <div className="dlg isw" role="dialog" aria-modal="true" aria-labelledby="isw-title">
        <h2 id="isw-title">{t('arrange.title', { name: track.name })}</h2>
        <p>{t('arrange.hint')}</p>
        <div className="isw-groups">
          {GROUPS.map((group) => {
            const members = review.instruments.filter((entry) => entry.group === group);
            if (!members.length) return null;
            return (
              <section key={group} className="isw-group" aria-label={t(`arrange.g_${group}` as Key)}>
                <h3>{groupIcon(group)}{t(`arrange.g_${group}` as Key)}</h3>
                <div className="isw-list" role="radiogroup">
                  {members.map((entry) => (
                    <button key={entry.id} type="button" role="radio" aria-checked={choice === entry.id}
                      className={`isw-item ${choice === entry.id ? 'on' : ''}`} disabled={busy || entry.id === current}
                      title={entry.transposition ? t('arrange.transposing', { n: -entry.transposition }) : undefined}
                      onClick={() => setChoice(entry.id)}>
                      {choice === entry.id ? <I.check size={14} /> : <span className="isw-dot" />}
                      {instrumentName(entry)}
                    </button>
                  ))}
                </div>
              </section>
            );
          })}
        </div>
        {advanced && <div className="isw-advanced">
          <label className="isw-check">
            <input type="checkbox" checked={keep} disabled={busy} onChange={(event) => setKeep(event.target.checked)} />
            {t('arrange.keepOriginal')}
          </label>
          <label className="review-field">{t('arrange.line')}
            <select value={line} disabled={busy} onChange={(event) => setLine(event.target.value)}>
              <option value="auto">{t('arrange.lineAuto')}</option>
              <option value="top">{t('arrange.lineTop')}</option>
              <option value="bottom">{t('arrange.lineBottom')}</option>
            </select>
          </label>
          <label className="review-field">{t('arrange.octave')}
            <select value={octave} disabled={busy} onChange={(event) => setOctave(event.target.value)}>
              <option value="auto">{t('arrange.octaveAuto')}</option>
              {[-2, -1, 0, 1, 2].map((n) => <option key={n} value={n}>{t('arrange.octaveN', { n: n > 0 ? `+${n}` : n })}</option>)}
            </select>
          </label>
        </div>}
        {error && <div className="msg bad" role="alert"><I.error />{error}</div>}
        <div className="dlg-acts">
          <button type="button" className="btn text" disabled={busy} onClick={onClose}>{t('common.cancel')}</button>
          <button type="button" className="btn primary" disabled={!chosen || busy} onClick={() => void apply()}>
            {chosen ? t('arrange.apply', { name: instrumentName(chosen) }) : t('arrange.open')}
          </button>
        </div>
      </div>
    </div>,
    document.body,
  );
}

/** The 換成… button on a track row of the review rail. */
export function SwitchButton({ beside, disabled, onClick }: { beside: boolean; disabled: boolean; onClick: () => void }) {
  return (
    <button type="button" className={`tbtn sm trk-switch ${beside ? 'beside' : ''}`} disabled={disabled} onClick={onClick}
      title={t('arrange.openTitle')} aria-label={t('arrange.open')}><SwitchGlyph /></button>
  );
}

/** The small swap glyph for the track rail (two arrows passing each other). */
export function SwitchGlyph({ size = 14 }: { size?: number }) {
  return (
    <svg viewBox="0 0 16 16" width={size} height={size} aria-hidden="true" focusable="false" fill="none"
      stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" strokeLinejoin="round">
      <path d="M3 5.5h9.5M10 3l2.5 2.5L10 8M13 10.5H3.5M6 8l-2.5 2.5L6 13" />
    </svg>
  );
}
