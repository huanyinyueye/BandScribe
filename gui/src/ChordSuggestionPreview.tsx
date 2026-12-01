import { useState } from 'react';
import { findChordSuggestions } from './chordSuggestions';
import type { ChordNote, ChordSuggestion } from './chordSuggestions';

export function ChordSuggestionPreview({ notes, tab, maxGap, disabled, posLabel, noteName, onApply }: {
  notes: readonly ChordNote[];
  tab: boolean;
  maxGap: number;
  disabled: boolean;
  posLabel: (pos: number) => string;
  noteName: (pitch: number) => string;
  onApply: (suggestion: ChordSuggestion) => void;
}) {
  const [preview, setPreview] = useState<{ notes: readonly ChordNote[]; suggestions: ChordSuggestion[] } | null>(null);
  const suggestions = preview?.notes === notes ? preview.suggestions : null;

  return (
    <div className="ne-fields" onKeyDown={(event) => event.stopPropagation()}>
      <div className="ne-row">
        <button type="button" className="btn" disabled={disabled} aria-expanded={suggestions !== null}
          onClick={() => setPreview(suggestions ? null : { notes, suggestions: findChordSuggestions(notes, maxGap, tab) })}>
          {suggestions ? '收起和弦建議' : '預覽和弦修正'}
        </button>
        {suggestions?.length === 0 && <span className="ne-hint" role="status">本小節沒有把握足夠的建議</span>}
      </div>
      {!!suggestions?.length && (
        <div className="ne-fields" role="group" aria-label="和弦修正建議">
          <span className="ne-hint">前後{tab ? '指型' : '和弦音高'}相同。套用後可檢查譜面，再儲存小節。</span>
          {suggestions.map((suggestion) => (
            <div className="ne-row" key={suggestion.key}>
              <span className="ne-hint">{posLabel(suggestion.pos)}{suggestion.tab && `・第 ${suggestion.tab.string} 弦`}</span>
              <span className="mono">
                {suggestion.tab && `${suggestion.tab.fromFret} 格 `}{noteName(suggestion.fromPitch)} → {suggestion.tab && `${suggestion.tab.toFret} 格 `}{noteName(suggestion.toPitch)}
              </span>
              <button type="button" className="btn" disabled={disabled} onClick={() => {
                onApply(suggestion);
                setPreview(null);
              }}>套用到草稿</button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
