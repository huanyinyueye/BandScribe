import { useState } from 'react';
import { findChordSuggestions } from './chordSuggestions';
import type { ChordNote, ChordSuggestion } from './chordSuggestions';
import { t } from '../shared/i18n';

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
          {suggestions ? t('review.chordHide') : t('review.chordPreview')}
        </button>
        {suggestions?.length === 0 && <span className="ne-hint" role="status">{t('review.chordNone')}</span>}
      </div>
      {!!suggestions?.length && (
        <div className="ne-fields" role="group" aria-label={t('review.chordGroup')}>
          <span className="ne-hint">{tab ? t('review.chordSameShape') : t('review.chordSamePitches')}</span>
          {suggestions.map((suggestion) => (
            <div className="ne-row" key={suggestion.key}>
              <span className="ne-hint">{posLabel(suggestion.pos)}{suggestion.tab && t('review.chordOnString', { n: suggestion.tab.string })}</span>
              <span className="mono">
                {suggestion.tab && t('review.fretN', { n: suggestion.tab.fromFret })}{noteName(suggestion.fromPitch)} → {suggestion.tab && t('review.fretN', { n: suggestion.tab.toFret })}{noteName(suggestion.toPitch)}
              </span>
              <button type="button" className="btn" disabled={disabled} onClick={() => {
                onApply(suggestion);
                setPreview(null);
              }}>{t('review.applyToDraft')}</button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
