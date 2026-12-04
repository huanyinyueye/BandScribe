// Onset judging seams: matching played onsets to score notes, and latency calibration.
// Run: node --test gui/test/*.test.ts
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { estimateLatency, matchOnsets } from '../src/review/onsets.ts';

const ev = (t: number) => ({ t, pcs: [] as number[] });

test('an onset 12 ms after a note is on time with +12 ms', () => {
  const r = matchOnsets([ev(1)], [1.012]);
  assert.equal(r.notes[0].verdict, 'ok');
  assert.equal(Math.round(r.notes[0].dt! * 1000), 12);
});

test('close notes each take their own onset; an onset nearer the next note is not stolen', () => {
  const r = matchOnsets([ev(1), ev(1.1)], [1.04, 1.105]);
  assert.deepEqual(r.notes.map((n) => n.verdict), ['late', 'ok']);
  assert.equal(r.extra.length, 0);
});

test('a window never reaches past half the gap to the neighbour note', () => {
  const r = matchOnsets([ev(1), ev(1.1)], [1.06, 1.105]);
  assert.deepEqual(r.notes.map((n) => n.verdict), ['missed', 'ok']);
  assert.deepEqual(r.extra, [0]);
});

test('an onset far from every note is extra, a note with nothing near is missed', () => {
  const r = matchOnsets([ev(1), ev(2)], [1.5, 2.2, 1.98]);
  assert.deepEqual(r.notes.map((n) => n.verdict), ['missed', 'ok']);
  assert.deepEqual(r.extra, [0, 1]);
});

test('latency is the median click delay, ignoring a missed click and a stray onset', () => {
  const clicks = [1, 1.5, 2, 2.5, 3, 3.5];
  // 2.5 never came back, 2.21 is noise, the rest arrive 41-43 ms late.
  const onsets = [1.041, 1.542, 2.043, 2.21, 3.042, 3.541];
  const r = estimateLatency(clicks, onsets)!;
  assert.equal(r.used, 5);
  assert.equal(Math.round(r.latency * 1000), 42);
  assert.ok(r.spread < 0.002);
});

test('too few clicks heard back gives no latency', () => {
  assert.equal(estimateLatency([1, 1.5, 2, 2.5, 3, 3.5], [1.04, 1.54]), null);
});
