import { useState } from 'react';
import { json, request } from './api';
import type { ReviewVersion } from './reviewApi';
import './TechniqueEditor.css';

const groups = [
  { name: '推弦', options: [
    ['bend', '推弦'], ['bend_release', '推弦後放弦'], ['pre_bend', '預推'],
    ['pre_bend_release', '預推後放弦'],
  ] },
  { name: '滑入', options: [['slide_in_below', '從低音滑入'], ['slide_in_above', '從高音滑入']] },
  { name: '滑音', options: [
    ['slide_up', '連接上滑'], ['slide_down', '連接下滑'],
    ['slide_out_up', '向高音滑出'], ['slide_out_down', '向低音滑出'],
  ] },
  { name: '搥勾', options: [['hammer_on', '搥弦'], ['pull_off', '勾弦']] },
  { name: '泛音', options: [['natural_harmonic', '自然泛音'], ['artificial_harmonic', '人工泛音']] },
] as const;
const toggles = [
  ['vibrato', '揉弦'], ['palm_mute', '悶音'], ['ghost_note', '鬼音'],
  ['let_ring', '延續發聲'], ['dead_note', '死音'], ['tap', '點弦'],
] as const;

type Group = typeof groups[number];
type Kind = Group['options'][number][0] | typeof toggles[number][0];
export type Technique = { kind: Kind; quarter_tones?: number };
export type TechniqueCandidate = Technique & { confidence: number; source: string };

type Props = {
  projectId: string;
  version: ReviewVersion;
  trackId: string;
  trackKind: 'tab' | 'staff' | 'drums';
  bar: number;
  barCount: number;
  selection?: { first: number; last: number };
  note?: { index: number; techniques?: Technique[]; technique_candidates?: TechniqueCandidate[] };
  disabled: boolean;
  onBusy: (busy: boolean) => void;
  onSaved: () => void;
};

const label = new Map<Kind, string>([...groups.flatMap((group) => [...group.options]), ...toggles]);
const inGroup = (group: Group, kind: Kind) => group.options.some(([option]) => option === kind);
const isBend = (kind: Kind) => inGroup(groups[0], kind);

export default function TechniqueEditor(props: Props) {
  const { version, trackId, note } = props;
  return <Editor key={`${version.score_hash}/${version.revision}/${trackId}/${props.bar}/${note?.index ?? 'range'}`} {...props} />;
}

function Editor({ projectId, version, trackId, trackKind, bar, barCount, selection, note, disabled, onBusy, onSaved }: Props) {
  const [range, setRange] = useState(!note);
  const [first, setFirst] = useState(selection?.first != null ? selection.first + 1 : bar + 1);
  const [last, setLast] = useState(selection?.last != null ? selection.last + 1 : bar + 1);
  const [edits, setEdits] = useState<Technique[]>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const saved = range ? [] : note?.techniques ?? [];
  const marks = edits ?? saved;
  const supported = trackKind === 'tab' ? toggles : toggles.filter(([kind]) =>
    kind === 'ghost_note' || trackKind !== 'drums' && (kind === 'dead_note' || kind === 'vibrato'));
  const bend = marks.find((mark) => isBend(mark.kind));
  const validBend = !bend || Number.isInteger(bend.quarter_tones) && bend.quarter_tones! >= 1 && bend.quarter_tones! <= 16;
  const validRange = !range || Number.isInteger(first) && Number.isInteger(last) && first >= 1 && first <= last && last <= barCount;
  const dirty = JSON.stringify(marks) !== JSON.stringify(saved);

  function include(mark: Technique) {
    const group = groups.find((item) => inGroup(item, mark.kind));
    setEdits([...marks.filter((item) => group ? !inGroup(group, item.kind) : item.kind !== mark.kind), mark]);
  }

  async function apply(techniques: Technique[]) {
    if ((!range && !note) || !validRange) return;
    setBusy(true);
    onBusy(true);
    setError('');
    try {
      const target = range ? { first_bar: first - 1, last_bar: last - 1 } : { note_index: note!.index };
      await request(`/api/projects/${encodeURIComponent(projectId)}/review/score/edit`, json({
        ...version, operation: 'set_techniques', options: { track: trackId, ...target, techniques },
      }));
      onSaved();
    } catch (err) {
      setError(String((err as Error).message ?? err));
    } finally {
      setBusy(false);
      onBusy(false);
    }
  }

  return (
    <details className="technique-editor">
      <summary>吉他與樂器奏法</summary>
      <fieldset disabled={disabled || busy}>
        {note && <label>
          <input type="checkbox" checked={range} onChange={(event) => { setRange(event.target.checked); setEdits(undefined); }} />
          套用至小節範圍
        </label>}
        {range && <div className="technique-fields">
          <label>起始小節 <input type="number" min={1} max={barCount} value={first || ''}
            onChange={(event) => setFirst(Number(event.target.value))} /></label>
          <label>結束小節 <input type="number" min={1} max={barCount} value={last || ''}
            onChange={(event) => setLast(Number(event.target.value))} /></label>
        </div>}
        {trackKind === 'tab' && <div className="technique-fields">
          {groups.map((group) => <label key={group.name}>{group.name}
            <select value={marks.find((mark) => inGroup(group, mark.kind))?.kind ?? ''}
              onChange={(event) => {
                const kind = event.target.value as Kind | '';
                if (kind) include(isBend(kind) ? { kind, quarter_tones: bend?.quarter_tones ?? 4 } : { kind });
                else setEdits(marks.filter((mark) => !inGroup(group, mark.kind)));
              }}>
              <option value="">無</option>
              {group.options.map(([kind, text]) => <option key={kind} value={kind}>{text}</option>)}
            </select>
          </label>)}
          {bend && <label>推弦量（四分之一音）
            <input type="number" min={1} max={16} value={bend.quarter_tones || ''}
              onChange={(event) => include({ kind: bend.kind, quarter_tones: Number(event.target.value) })} />
          </label>}
        </div>}
        <div className="technique-fields">
          {supported.map(([kind, text]) => <label key={kind}>
            <input type="checkbox" checked={marks.some((mark) => mark.kind === kind)} onChange={(event) => {
              if (event.target.checked) include({ kind });
              else setEdits(marks.filter((mark) => mark.kind !== kind));
            }} />{text}
          </label>)}
        </div>
        {!range && !!note?.technique_candidates?.length && <ul aria-label="模型偵測候選">
          {note.technique_candidates.map(({ kind, quarter_tones, confidence, source }, index) => (
            <li key={`${kind}/${source}/${index}`}>
              <button type="button" className="btn" title={source} onClick={() => include({ kind, ...(quarter_tones ? { quarter_tones } : {}) })}>
                採用{label.get(kind)}{quarter_tones ? `（${quarter_tones / 2} 半音）` : ''} · {Math.round(confidence * 100)}%
              </button>
            </li>
          ))}
        </ul>}
        <div className="technique-fields">
          <button type="button" className="btn primary" disabled={!dirty || !validBend || !validRange}
            onClick={() => void apply(marks)}>{busy ? '儲存中…' : '儲存奏法'}</button>
          <button type="button" className="btn" disabled={!validRange || (!range && !saved.length)}
            onClick={() => void apply([])}>清除奏法</button>
        </div>
        {range && <p>會取代此範圍內各音符的奏法。</p>}
      </fieldset>
      {error && <p role="alert" className="msg bad">{error}</p>}
    </details>
  );
}
