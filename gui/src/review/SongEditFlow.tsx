import { useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { ApiError } from '../shared/api';
import { I } from '../shared/icons';
import { SI } from './songIcons';
import type { ReviewVersion } from './reviewApi';
import { beatLabel, pitchName, songScoreApi } from './songScoreApi';
import type { Chord, NoteTarget, SongDetails, SongEdit, SongPreview, Technique, TechniqueKind, TrackPreview } from './songScoreApi';
import './SongEditFlow.css';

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
      setStatus({ message: '已套用到修訂譜，可用復原撤銷。' });
    }),
    undo: () => step('undo', async () => {
      setPending(undefined);
      await songScoreApi.undo(projectId, version);
      await onChanged();
      setStatus({ message: '已撤銷上一次修訂。' });
    }),
  };
}

export type SongEditFlow = ReturnType<typeof useSongEdit>;

const techniqueNames: Record<TechniqueKind, string> = {
  bend: '推弦', bend_release: '推弦後放弦', pre_bend: '預推', pre_bend_release: '預推後放弦',
  slide_up: '連接上滑', slide_down: '連接下滑', slide_in_below: '從低音滑入', slide_in_above: '從高音滑入',
  slide_out_up: '向高音滑出', slide_out_down: '向低音滑出', hammer_on: '搥弦', pull_off: '勾弦',
  natural_harmonic: '自然泛音', artificial_harmonic: '人工泛音', vibrato: '揉弦', wide_vibrato: '寬幅揉弦',
  palm_mute: '悶音', ghost_note: '鬼音', let_ring: '延續發聲', dead_note: '死音', tap: '點弦',
};

export const bendAmount = (quarterTones: number) =>
  ({ 1: '¼ 音', 2: '半音', 4: '全音', 6: '一個半音', 8: '兩個全音' } as Record<number, string>)[quarterTones]
  ?? `${quarterTones / 2} 個半音`;

export function techniqueName({ kind, quarter_tones }: Technique) {
  return quarter_tones ? `${techniqueNames[kind]}（${bendAmount(quarter_tones)}）` : techniqueNames[kind];
}

function describeNote(note: NoteTarget) {
  const parts = [pitchName(note.pitch)];
  if (note.string != null && note.fret != null) parts.push(`第 ${note.string} 弦 ${note.fret} 格`);
  if (note.techniques.length) parts.push(note.techniques.map(techniqueName).join('、'));
  if (note.lyric) parts.push(`「${note.lyric.text}」`);
  return parts.join(' · ');
}

const chordPlace = (chord: Chord) => `第 ${(chord.bar ?? 0) + 1} 小節${beatLabel(chord.pos_q)}`;

function TrackChanges({ change }: { change: TrackPreview }) {
  const stats: [ReactNode, string, number][] = [
    [<I.note key="p" />, '個音改變音高', change.pitch_changed],
    [<SI.tuning key="f" />, '個音改變指法', change.fingering_changed],
    [<SI.bend key="t" />, '個音改變奏法', change.techniques_changed],
    [<SI.lyrics key="l" />, '個音改變歌詞', change.lyrics_changed],
  ];
  const chords = [
    ...(change.chords_added ?? []).map((chord) => `新增 ${chord.name}（${chordPlace(chord)}）`),
    ...(change.chords_changed ?? []).map(({ before, after }) => before.name === after.name
      ? `${after.name} 更新和弦圖（${chordPlace(after)}）` : `${before.name} 改為 ${after.name}（${chordPlace(after)}）`),
    ...(change.chords_removed ?? []).map((chord) => `移除 ${chord.name}（${chordPlace(chord)}）`),
  ];
  return <div className="song-preview-track">
    <div className="song-preview-name">{change.name}</div>
    {change.tuning && <p className="song-preview-line" title="調弦與移調夾">
      <SI.capo />{change.tuning.before.map(pitchName).join(' ')}（移調夾 {change.tuning.capo_before}）
      → {change.tuning.after.map(pitchName).join(' ')}（移調夾 {change.tuning.capo_after}）
    </p>}
    {stats.filter(([, , count]) => count > 0).map(([icon, text, count]) =>
      <p key={text} className="song-preview-line">{icon}{count} {text}</p>)}
    {change.shortened > 0 && <p className="song-preview-line" role="status">
      <I.info />{change.shortened} 個音被同一條弦上的下一個音截短</p>}
    {change.new_low_confidence > 0 && <p className="song-preview-line warn" role="status">
      <I.warn />{change.new_low_confidence} 個音超出把位，已移八度並標成低信心，套用後請再檢查</p>}
    {chords.length > 0 && <div className="song-preview-line"><SI.chord /><span>
      {chords.slice(0, 8).join('、')}{chords.length > 8 ? `，另有 ${chords.length - 8} 個` : ''}</span></div>}
    {!!change.samples?.length && <ul className="song-preview-samples" aria-label={`${change.name}的變更範例`}>
      {change.samples.map((sample) => <li key={sample.note_index}>
        <span className="mono">第 {sample.bar + 1} 小節</span>
        <span>{describeNote(sample.before)}</span><I.right size={12} /><span>{describeNote(sample.after)}</span>
      </li>)}
    </ul>}
  </div>;
}

export function SongEditPreview({ flow, disabled }: { flow: SongEditFlow; disabled?: boolean }) {
  const { preview, busy, status } = flow;
  return <>
    {preview && <section className="song-preview" aria-label="變更預覽">
      {preview.result.track_changes.length === 0
        ? <p className="al-state">這項修改不會改變樂譜。</p>
        : preview.result.track_changes.map((change) => <TrackChanges key={change.track_id} change={change} />)}
      <div className="review-actions">
        <button type="button" className="btn primary" disabled={disabled || !!busy || preview.result.track_changes.length === 0}
          onClick={() => void flow.apply()} title="存成一個新的修訂，可以復原">
          <I.check />{busy === 'apply' ? '套用中…' : '套用'}
        </button>
        <button type="button" className="btn" disabled={!!busy} onClick={flow.clear} title="放棄這次預覽">
          <I.close />取消
        </button>
      </div>
    </section>}
    {status && <p className={`msg${status.error ? ' bad' : ''}`} role={status.error ? 'alert' : 'status'}>
      {status.error ? <I.error /> : <I.ok />}{status.message}</p>}
  </>;
}

export function UndoButton({ flow, disabled }: { flow: SongEditFlow; disabled?: boolean }) {
  return <button type="button" className="tbtn" disabled={disabled || !flow.canUndo || !!flow.busy}
    onClick={() => void flow.undo()} title="復原上一次修訂" aria-label="復原上一次修訂"><I.undo /></button>;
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
      if (!controller.signal.aborted) setState({ key, error: error instanceof Error ? error.message : '無法載入這個小節。' });
    });
    return () => controller.abort();
  }, [bar, key, projectId, revision, score_hash, trackId]);
  const current = state?.key === key ? state : undefined;
  return { key, details: current?.data, error: current?.error, loading: !!trackId && !current };
}
