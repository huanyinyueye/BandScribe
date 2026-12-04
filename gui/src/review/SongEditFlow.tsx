import { useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { ApiError } from '../shared/api';
import { I } from '../shared/icons';
import { SI } from './songIcons';
import type { ReviewVersion } from './reviewApi';
import { beatLabel, pitchName, songScoreApi } from './songScoreApi';
import type { Chord, NoteTarget, SongDetails, SongEdit, SongPreview, Technique, TechniqueKind, TrackPreview } from './songScoreApi';
import './SongEditFlow.css';
import { t } from '../shared/i18n';
import type { Key } from '../shared/i18n';

// Preview → apply → undo, shared by the song and technique editors. A preview belongs to the
// revision and the editor target (context) it was computed for; once either moves on it is
// dropped instead of applied.
export function useSongEdit(projectId: string, version: ReviewVersion & { can_undo?: boolean }, context: string,
  onChanged: () => void | Promise<void>, onBusy?: (busy: boolean) => void) {
  const versionKey = `${projectId}/${version.score_hash}/${version.revision}/${context}`;
  const [pending, setPending] = useState<{ key: string; edit: SongEdit; result: SongPreview }>();
  const [busy, setBusy] = useState<'preview' | 'apply' | 'undo'>();
  const [status, setStatus] = useState<{ message: string; error?: boolean }>();

  async function step(kind: 'preview' | 'apply' | 'undo', work: () => Promise<void>) {
    setBusy(kind);
    onBusy?.(true);
    setStatus(undefined);
    try {
      await work();
    } catch (error) {
      setStatus({ message: error instanceof Error ? error.message : String(error), error: true });
      if (error instanceof ApiError && error.status === 409 && kind !== 'preview') {
        setPending(undefined);
        try { await onChanged(); } catch { /* the conflict message stays */ }
      }
    } finally {
      setBusy(undefined);
      onBusy?.(false);
    }
  }

  return {
    busy,
    status,
    preview: pending?.key === versionKey ? pending : undefined,
    canUndo: version.can_undo ?? version.revision > 0,
    clear: () => { setPending(undefined); setStatus(undefined); },
    requestPreview: (edit: SongEdit) => step('preview', async () => {
      setPending(undefined);
      const result = await songScoreApi.preview(projectId, version, edit);
      setPending({ key: versionKey, edit, result });
    }),
    apply: () => step('apply', async () => {
      if (!pending || pending.key !== versionKey) return;
      await songScoreApi.apply(projectId, version, pending.edit);
      setPending(undefined);
      await onChanged();
      setStatus({ message: t('editors.flowApplied') });
    }),
    // For edits with nothing note-level to preview (the key): apply at once, undo reverts it.
    applyNow: (edit: SongEdit) => step('apply', async () => {
      setPending(undefined);
      await songScoreApi.apply(projectId, version, edit);
      await onChanged();
      setStatus({ message: t('editors.flowApplied') });
    }),
    undo: () => step('undo', async () => {
      setPending(undefined);
      await songScoreApi.undo(projectId, version);
      await onChanged();
      setStatus({ message: t('editors.flowUndone') });
    }),
  };
}

export type SongEditFlow = ReturnType<typeof useSongEdit>;

const techniqueNames: Record<TechniqueKind, Key> = {
  bend: 'editors.techBend', bend_release: 'editors.techBendRelease', pre_bend: 'editors.techPreBend',
  pre_bend_release: 'editors.techPreBendRelease', slide_up: 'editors.techSlideUp', slide_down: 'editors.techSlideDown',
  slide_in_below: 'editors.techSlideInBelow', slide_in_above: 'editors.techSlideInAbove',
  slide_out_up: 'editors.techSlideOutUp', slide_out_down: 'editors.techSlideOutDown', hammer_on: 'editors.techHammerOn',
  pull_off: 'editors.techPullOff', natural_harmonic: 'editors.techNaturalHarmonic',
  artificial_harmonic: 'editors.techArtificialHarmonic', vibrato: 'editors.techVibrato', wide_vibrato: 'editors.techWideVibrato',
  palm_mute: 'editors.techPalmMute', ghost_note: 'editors.techGhostNote', let_ring: 'editors.techLetRing',
  dead_note: 'editors.techDeadNote', tap: 'editors.techTap',
};

const bendAmounts: Record<number, Key> = {
  1: 'editors.bendQuarter', 2: 'editors.bendHalf', 4: 'editors.bendFull', 6: 'editors.bendOneHalf', 8: 'editors.bendTwo',
};

export const bendAmount = (quarterTones: number) =>
  bendAmounts[quarterTones] ? t(bendAmounts[quarterTones]) : t('editors.bendSemitones', { n: quarterTones / 2 });

export function techniqueName({ kind, quarter_tones }: Technique) {
  const name = t(techniqueNames[kind]);
  return quarter_tones ? t('editors.techWithAmount', { name, amount: bendAmount(quarter_tones) }) : name;
}

function describeNote(note: NoteTarget) {
  const parts = [pitchName(note.pitch)];
  if (note.string != null && note.fret != null) parts.push(t('editors.noteString', { string: note.string, fret: note.fret }));
  if (note.techniques.length) parts.push(note.techniques.map(techniqueName).join(t('editors.listSep')));
  if (note.lyric) parts.push(t('editors.noteLyric', { text: note.lyric.text }));
  return parts.join(' · ');
}

const chordPlace = (chord: Chord) => t('editors.chordPlace', { bar: (chord.bar ?? 0) + 1, beat: beatLabel(chord.pos_q) });

function TrackChanges({ change }: { change: TrackPreview }) {
  const stats: [ReactNode, Key, number][] = [
    [<I.note key="p" />, 'editors.flowPitchChanged', change.pitch_changed],
    [<SI.tuning key="f" />, 'editors.flowFingeringChanged', change.fingering_changed],
    [<SI.bend key="t" />, 'editors.flowTechniquesChanged', change.techniques_changed],
    [<SI.lyrics key="l" />, 'editors.flowLyricsChanged', change.lyrics_changed],
  ];
  const chords = [
    ...(change.chords_added ?? []).map((chord) => t('editors.flowChordAdded', { name: chord.name, place: chordPlace(chord) })),
    ...(change.chords_changed ?? []).map(({ before, after }) => before.name === after.name
      ? t('editors.flowChordDiagram', { name: after.name, place: chordPlace(after) })
      : t('editors.flowChordRenamed', { before: before.name, after: after.name, place: chordPlace(after) })),
    ...(change.chords_removed ?? []).map((chord) => t('editors.flowChordRemoved', { name: chord.name, place: chordPlace(chord) })),
  ];
  return <div className="song-preview-track">
    <div className="song-preview-name">{change.name}</div>
    {change.tuning && <p className="song-preview-line" title={t('editors.flowTuningTitle')}>
      <SI.capo />{t('editors.flowTuningChange', {
        before: change.tuning.before.map(pitchName).join(' '), capoBefore: change.tuning.capo_before,
        after: change.tuning.after.map(pitchName).join(' '), capoAfter: change.tuning.capo_after,
      })}
    </p>}
    {stats.filter(([, , count]) => count > 0).map(([icon, key, count]) =>
      <p key={key} className="song-preview-line">{icon}{t(key, { count })}</p>)}
    {change.shortened > 0 && <p className="song-preview-line" role="status">
      <I.info />{t('editors.flowShortened', { count: change.shortened })}</p>}
    {change.new_low_confidence > 0 && <p className="song-preview-line warn" role="status">
      <I.warn />{t('editors.flowOutOfReach', { count: change.new_low_confidence })}</p>}
    {chords.length > 0 && <div className="song-preview-line"><SI.chord /><span>
      {chords.length > 8
        ? t('editors.flowMoreChords', { list: chords.slice(0, 8).join(t('editors.listSep')), count: chords.length - 8 })
        : chords.join(t('editors.listSep'))}</span></div>}
    {!!change.samples?.length && <ul className="song-preview-samples" aria-label={t('editors.flowSamplesAria', { track: change.name })}>
      {change.samples.map((sample) => <li key={sample.note_index}>
        <span className="mono">{t('common.barN', { n: sample.bar + 1 })}</span>
        <span>{describeNote(sample.before)}</span><I.right size={12} /><span>{describeNote(sample.after)}</span>
      </li>)}
    </ul>}
  </div>;
}

export function SongEditPreview({ flow, disabled }: { flow: SongEditFlow; disabled?: boolean }) {
  const { preview, busy, status } = flow;
  return <>
    {preview && <section className="song-preview" aria-label={t('editors.flowPreviewAria')}>
      {preview.result.track_changes.length === 0
        ? <p className="al-state">{t('editors.flowNoChange')}</p>
        : preview.result.track_changes.map((change) => <TrackChanges key={change.track_id} change={change} />)}
      <div className="review-actions">
        <button type="button" className="btn primary" disabled={disabled || !!busy || preview.result.track_changes.length === 0}
          onClick={() => void flow.apply()} title={t('editors.flowApplyTip')}>
          <I.check />{busy === 'apply' ? t('editors.flowApplying') : t('common.apply')}
        </button>
        <button type="button" className="btn" disabled={!!busy} onClick={flow.clear} title={t('editors.flowDiscardTip')}>
          <I.close />{t('common.cancel')}
        </button>
      </div>
    </section>}
    {status && <p className={`msg${status.error ? ' bad' : ''}`} role={status.error ? 'alert' : 'status'}>
      {status.error ? <I.error /> : <I.ok />}{status.message}</p>}
  </>;
}

export function UndoButton({ flow, disabled }: { flow: SongEditFlow; disabled?: boolean }) {
  return <button type="button" className="tbtn" disabled={disabled || !flow.canUndo || !!flow.busy}
    onClick={() => void flow.undo()} title={t('editors.flowUndoTip')} aria-label={t('editors.flowUndoTip')}><I.undo /></button>;
}

// The chord slots, lyric targets and notes of one bar, reloaded whenever the revision changes.
export function useSongDetails(projectId: string, version: ReviewVersion, trackId: string | undefined, bar: number) {
  const key = `${projectId}/${version.score_hash}/${version.revision}/${trackId}/${bar}`;
  const [state, setState] = useState<{ key: string; data?: SongDetails; error?: string }>();
  const { score_hash, revision } = version;
  useEffect(() => {
    if (!trackId || bar < 0) return;
    const controller = new AbortController();
    songScoreApi.query(projectId, { score_hash, revision }, trackId, bar, controller.signal).then((data) => {
      if (!controller.signal.aborted) setState({ key, data });
    }, (error: unknown) => {
      if (!controller.signal.aborted) setState({ key, error: error instanceof Error ? error.message : t('editors.flowBarLoadFailed') });
    });
    return () => controller.abort();
  }, [bar, key, projectId, revision, score_hash, trackId]);
  const current = state?.key === key ? state : undefined;
  return { key, details: current?.data, error: current?.error, loading: !!trackId && !current };
}
