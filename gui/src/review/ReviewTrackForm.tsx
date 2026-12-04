import { useState } from 'react';
import type { NewReviewTrack, Review } from './reviewApi';
import { t } from '../shared/i18n';
import { instrumentName } from './InstrumentSwitch';

export function ReviewTrackForm({ review, disabled, submit }: {
  review: Review;
  disabled: boolean;
  submit: (track: NewReviewTrack) => Promise<void>;
}) {
  const [instrument, setInstrument] = useState('');
  const [name, setName] = useState('');
  const [tuning, setTuning] = useState('');
  const selected = review.instruments.find((entry) => entry.id === instrument);
  // Tunings of the same instrument as its default one (guitar tunings for a guitar, the ukulele's own).
  const tuningKind = review.tunings.find((entry) => entry.key === selected?.tuning)?.instrument ?? selected?.family;
  const tunings = selected?.kind === 'tab' ? review.tunings.filter((entry) => entry.instrument === tuningKind) : [];

  return (
    <form className="al" onSubmit={(event) => {
      event.preventDefault();
      if (!selected || disabled) return;
      void submit({ instrument, name: name.trim() || instrumentName(selected), tuning }).then(() => {
        setInstrument('');
        setName('');
        setTuning('');
      }).catch(() => undefined);
    }}>
      <label className="review-field">樂器
        <select value={instrument} disabled={disabled} onChange={(event) => { setInstrument(event.target.value); setTuning(''); }}>
          <option value="">選擇樂器</option>
          {review.instruments.map((entry) => <option key={entry.id} value={entry.id}>{instrumentName(entry)}</option>)}
        </select>
      </label>
      <label className="review-field">軌道名稱
        <input value={name} maxLength={60} placeholder={selected && instrumentName(selected)} disabled={disabled} onChange={(event) => setName(event.target.value)} />
      </label>
      {!!tunings.length && <label className="review-field">調弦
        <select value={tuning} disabled={disabled} onChange={(event) => setTuning(event.target.value)}>
          <option value="">使用預設調弦</option>
          {tunings.map((entry) => <option key={entry.key} value={entry.key}>{entry.name}</option>)}
        </select>
      </label>}
      <button className="btn" disabled={!selected || disabled}>新增樂器軌</button>
    </form>
  );
}
