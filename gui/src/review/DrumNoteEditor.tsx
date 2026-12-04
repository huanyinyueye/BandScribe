import { useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { json, request } from '../shared/api';
import { I } from '../shared/icons';
import { t } from '../shared/i18n';
import { D, PieceGlyph } from './drumIcons';
import type { ReviewVersion } from './reviewApi';
import './DrumNoteEditor.css';

/** One kit piece as served by GET …/review/score/drums (internal/drumkit). */
export type DrumPiece = {
  id: string; pitch: number; name: string; group: string; limb: 'hand' | 'foot';
  staff_line: number; notehead: string; choke_id?: number;
};
export type DrumPieceCount = DrumPiece & {
  hits: number; ghost: number; accent: number; flam: number; choke: number; low_confidence: number;
};
export type DrumSummary = ReviewVersion & {
  kit: DrumPiece[];
  tracks: { track_id: string; name: string; pieces: DrumPieceCount[] }[];
};
type Accent = '' | 'accent' | 'marcato';
export type DrumMarks = { ghost: boolean; accent: Accent; flam: boolean; choke: boolean };

/** The selected hit, straight from the score JSON (score.Note). */
export type DrumNote = { index: number; pitch: number; flags?: string[]; techniques?: { kind: string }[]; low_conf?: boolean };

type Props = {
  projectId: string;
  version: ReviewVersion;
  trackId: string;
  /** A selected hit: change its piece and articulations. */
  note?: DrumNote;
  /** Selected bars (zero-based, inclusive): replace one piece with another inside them. */
  selection?: { first: number; last: number };
  disabled?: boolean;
  onBusy?: (busy: boolean) => void;
  onSaved: () => void;
};

const aliases: Record<number, number> = { 40: 38, 41: 43, 59: 51 };

export function drumMarks(note: DrumNote): DrumMarks {
  const flags = note.flags ?? [];
  return {
    ghost: !!note.techniques?.some((technique) => technique.kind === 'ghost_note'),
    accent: flags.includes('marcato') ? 'marcato' : flags.includes('accent') ? 'accent' : '',
    flam: flags.includes('flam'),
    choke: flags.includes('choke'),
  };
}

export const drumApi = {
  summary: (projectId: string, trackId: string, signal?: AbortSignal) =>
    request<DrumSummary>(`/api/projects/${encodeURIComponent(projectId)}/review/score/drums?track_id=${encodeURIComponent(trackId)}`, { signal }),
  edit: (projectId: string, version: ReviewVersion, options: Record<string, unknown>) =>
    request<ReviewVersion>(`/api/projects/${encodeURIComponent(projectId)}/review/score/edit`, json({
      score_hash: version.score_hash, revision: version.revision, operation: 'set-drum-note', options,
    })),
};

export default function DrumNoteEditor({ projectId, version, trackId, note, selection, disabled, onBusy, onSaved }: Props) {
  const [summary, setSummary] = useState<DrumSummary>();
  const [loadError, setLoadError] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [from, setFrom] = useState<string>();

  useEffect(() => {
    const abort = new AbortController();
    setLoadError(false);
    drumApi.summary(projectId, trackId, abort.signal)
      .then(setSummary)
      .catch((err) => { if (!abort.signal.aborted) { setLoadError(true); console.error(err); } });
    return () => abort.abort();
  }, [projectId, trackId, version.score_hash, version.revision]);

  useEffect(() => setFrom(undefined), [selection?.first, selection?.last, note?.index]);

  if (loadError) return <div className="drum-editor msg bad" role="alert"><I.error />{t('corrections.drumLoadFailed')}</div>;
  if (!summary) return <div className="drum-editor dim small" aria-busy="true">{t('corrections.drumLoading')}</div>;

  const counts = new Map(summary.tracks[0]?.pieces.map((piece) => [piece.id, piece]) ?? []);
  const current = note ? summary.kit.find((piece) => piece.pitch === (aliases[note.pitch] ?? note.pitch)) : undefined;
  const marks = note ? drumMarks(note) : undefined;
  const range = !note && selection;

  async function save(options: Record<string, unknown>) {
    setBusy(true);
    onBusy?.(true);
    setError('');
    try {
      const target = note ? { note_index: note.index } : { first_bar: selection!.first, last_bar: selection!.last };
      await drumApi.edit(projectId, version, { track: trackId, ...target, ...options });
      onSaved();
    } catch (err) {
      console.error(err);
      setError(t(note ? 'corrections.drumHitFailed' : 'corrections.drumRangeEmpty'));
    } finally {
      setBusy(false);
      onBusy?.(false);
    }
  }

  function pick(piece: DrumPiece) {
    if (note) {
      if (piece.id !== current?.id) void save({ piece: piece.id });
    } else if (range) {
      if (!from) setFrom(piece.id);
      else if (piece.id === from) setFrom(undefined);
      else void save({ from_piece: from, piece: piece.id });
    }
  }

  const chokeable = !!current?.choke_id;
  const off = disabled || busy || (!note && !range);
  const rangeHint = range ? (from ? t('corrections.replaceWith', { name: summary.kit.find((p) => p.id === from)?.name ?? from })
    : t('corrections.pickDrumToReplace')) : '';

  return (
    <div className="drum-editor" aria-busy={busy}>
      <div className="drum-kit" role="group" aria-label={range ? t('corrections.replaceInBars', { first: selection!.first + 1, last: selection!.last + 1 }) : t('corrections.drumPiece')}>
        {summary.kit.map((piece) => {
          const count = counts.get(piece.id);
          const who = { name: piece.name, limb: t(piece.limb === 'foot' ? 'corrections.foot' : 'corrections.hand') };
          const title = !count?.hits ? t('corrections.pieceTitle', who)
            : count.low_confidence ? t('corrections.pieceUsageLow', { ...who, count: count.hits, low: count.low_confidence })
              : t('corrections.pieceUsage', { ...who, count: count.hits });
          const on = note ? piece.id === current?.id : piece.id === from;
          return (
            <button key={piece.id} type="button" className={`tbtn drum-piece ${on ? 'on' : ''}`} aria-pressed={on}
              disabled={off} onClick={() => pick(piece)}
              title={title} aria-label={piece.name}>
              <PieceGlyph staffLine={piece.staff_line} notehead={piece.notehead} foot={piece.limb === 'foot'} />
            </button>
          );
        })}
      </div>
      {range && <p className="dim small drum-hint"><D.swap />{rangeHint}</p>}
      {note && marks && (
        <div className="drum-marks" role="group" aria-label={t('corrections.drumArticulations')}>
          <Toggle on={marks.ghost} disabled={off} title={t('corrections.ghostTip')} icon={<D.ghost />}
            onClick={() => void save(marks.ghost ? { ghost: false } : { ghost: true, accent: '' })} />
          <Toggle on={marks.accent === 'accent'} disabled={off} title={t('corrections.accent')} icon={<D.accent />}
            onClick={() => void save(marks.accent === 'accent' ? { accent: '' } : { accent: 'accent', ghost: false })} />
          <Toggle on={marks.accent === 'marcato'} disabled={off} title={t('corrections.marcato')} icon={<D.marcato />}
            onClick={() => void save(marks.accent === 'marcato' ? { accent: '' } : { accent: 'marcato', ghost: false })} />
          <Toggle on={marks.flam} disabled={off} title={t('corrections.flamTip')} icon={<D.flam />}
            onClick={() => void save({ flam: !marks.flam })} />
          <Toggle on={marks.choke} disabled={off || !chokeable} title={t(chokeable ? 'corrections.chokeTip' : 'corrections.chokeUnavailable')}
            icon={<D.choke />} onClick={() => void save({ choke: !marks.choke })} />
        </div>
      )}
      {error && <p className="msg bad small" role="alert"><I.error />{error}</p>}
    </div>
  );
}

function Toggle({ on, disabled, title, icon, onClick }: { on: boolean; disabled: boolean; title: string; icon: ReactNode; onClick: () => void }) {
  return (
    <button type="button" className={`tbtn ${on ? 'on' : ''}`} aria-pressed={on} disabled={disabled} title={title} aria-label={title} onClick={onClick}>
      {icon}
    </button>
  );
}
