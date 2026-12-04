import { useEffect, useMemo, useRef, useState } from 'react';
import { I } from '../shared/icons';
import { t } from '../shared/i18n';
import { Channel, InputDevice, LiveInput, LiveOnset, SongClock, listInputs } from './liveInput';
import { Heard, Judged, hearAt, matchOnsets, pitchClassesHeard } from './onsets';

/** A score event to play: song seconds, the pitch classes sounding, and where it is written. */
export type PlayNote = { t: number; pcs: number[]; bar: number };
export type PlayAlongSource = {
  tracks: { index: number; name: string }[];
  defaultTrack: number | null;
  /** Notes of a track on the recording's clock; null when the score is not tied to the recording. */
  notes: (track: number) => PlayNote[] | null;
  /** The song position now, read straight from the player. */
  clock: () => number;
  playing: boolean;
  speed: number;
  /** The A–B range in song seconds, if any. */
  range: { start: number; end: number } | null;
};

type Played = { song: number; sample: number; heard?: Heard | null };
type Result = { judged: Judged[]; pitchOk: (boolean | null)[]; notes: PlayNote[]; onsets: Played[]; extra: number };
type Stats = { ok: number; early: number; late: number; missed: number; extra: number; mean: number | null; sd: number | null; pitchMiss: number };

const TOL = 0.03;   // ±30 ms counts as on time (real time; scaled by playback speed)
const WIN = 0.15;   // farther than 150 ms is not the same note

function stats(r: Result, speed: number): Stats {
  const s: Stats = { ok: 0, early: 0, late: 0, missed: 0, extra: r.extra, mean: null, sd: null, pitchMiss: 0 };
  const dts: number[] = [];
  r.judged.forEach((j, i) => {
    s[j.verdict]++;
    if (j.dt != null) dts.push(j.dt / speed);
    if (r.pitchOk[i] === false) s.pitchMiss++;
  });
  if (dts.length) {
    const m = dts.reduce((a, b) => a + b, 0) / dts.length;
    s.mean = m;
    s.sd = Math.sqrt(dts.reduce((a, b) => a + (b - m) ** 2, 0) / dts.length);
  }
  return s;
}

const ms = (s: number) => `${s >= 0 ? '+' : '−'}${Math.round(Math.abs(s) * 1000)}`;
const COLORS: Record<Judged['verdict'], string> = { ok: 'var(--pa-ok)', early: 'var(--pa-early)', late: 'var(--pa-late)', missed: 'var(--pa-miss)' };

function Dot({ v, hollow }: { v: Judged['verdict']; hollow?: boolean }) {
  return <svg className="pa-dot" width="10" height="10" viewBox="0 0 10 10" aria-hidden>
    <circle cx="5" cy="5" r="4" fill={hollow ? 'none' : COLORS[v]} stroke={COLORS[v]} strokeWidth="1.6" /></svg>;
}

function openError(e: any): string {
  if (e?.name === 'NotAllowedError' || e?.name === 'SecurityError') return t('playalong.errDenied');
  if (e?.name === 'NotFoundError' || e?.name === 'OverconstrainedError') return t('playalong.errNotFound');
  if (e?.name === 'NotReadableError') return t('playalong.errBusy');
  return t('playalong.errOther', { message: e?.message ?? String(e) });
}

export default function PlayAlong({ src }: { src: PlayAlongSource }) {
  const [devices, setDevices] = useState<InputDevice[]>([]);
  const [deviceId, setDeviceId] = useState<string>('');
  const [channel, setChannel] = useState<Channel>('mix');
  const [input, setInput] = useState<LiveInput | null>(null);
  const [opening, setOpening] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [latency, setLatency] = useState<number | null>(null);
  const [calib, setCalib] = useState<'idle' | 'run' | 'verify'>('idle');
  const [calibMsg, setCalibMsg] = useState<{ text: string; bad?: boolean } | null>(null);
  const [track, setTrack] = useState<number | null>(src.defaultTrack);
  const [armed, setArmed] = useState(false);
  const [level, setLevel] = useState(0);
  const [result, setResult] = useState<Result | null>(null);
  const [last, setLast] = useState<{ j: Judged; pitch: boolean | null } | null>(null);
  const [passes, setPasses] = useState<Stats[]>([]);
  const [now, setNow] = useState(0);
  const inputRef = useRef<LiveInput | null>(null);
  const clock = useRef(new SongClock());
  const played = useRef<Played[]>([]);
  const passStart = useRef<number | null>(null);
  const lastSong = useRef(0);
  const srcRef = useRef(src);
  srcRef.current = src;
  const abort = useRef<AbortController | null>(null);

  const trackId = track ?? src.defaultTrack ?? src.tracks[0]?.index ?? null;
  const notes = useMemo(() => (trackId == null ? null : src.notes(trackId)), [trackId, src.notes]);  // eslint-disable-line react-hooks/exhaustive-deps

  const notesRef = useRef(notes);
  notesRef.current = notes;
  const armedRef = useRef(armed);
  armedRef.current = armed;

  useEffect(() => () => { abort.current?.abort(); inputRef.current?.close(); }, []);

  const open = async (id: string, ch: Channel) => {
    setError(null);
    setOpening(true);
    inputRef.current?.close();
    inputRef.current = null;
    setInput(null);
    try {
      const list = devices.length ? devices : await listInputs().catch(() => []);
      const dev = id ? list.find((d) => d.id === id) ?? null : null;
      const li = await LiveInput.open(dev, ch);
      inputRef.current = li;
      setInput(li);
      setLatency(li.latency || null);
      const fresh = await listInputs().catch(() => []);
      setDevices(fresh);
      if (!id) {
        const cur = fresh.find((d) => d.label === li.label);
        if (cur) setDeviceId(cur.id);
      }
    } catch (e) {
      setError(openError(e));
    } finally {
      setOpening(false);
    }
  };
  const close = () => {
    abort.current?.abort();
    inputRef.current?.close();
    inputRef.current = null;
    setInput(null);
    setArmed(false);
  };

  // Input level, and the song clock sampled every frame while the song plays.
  useEffect(() => {
    if (!input) return;
    let raf = 0, lastSet = 0;
    const step = (ts: number) => {
      const s = srcRef.current;
      if (s.playing) {
        const song = s.clock();
        // The song jumped back (a loop or a seek): the pass so far is over.
        if (song < lastSong.current - 0.25) finishPass();
        lastSong.current = song;
        if (passStart.current == null) passStart.current = song;
        clock.current.add(input.heardNow(), song, s.speed);
      }
      if (ts - lastSet > 80) { lastSet = ts; setLevel(input.level); if (s.playing) setNow(lastSong.current); }
      raf = requestAnimationFrame(step);
    };
    raf = requestAnimationFrame(step);
    return () => cancelAnimationFrame(raf);
  }, [input]);  // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!input) return;
    input.onOnset = (o: LiveOnset) => {
      if (!armed || !srcRef.current.playing) return;
      const song = clock.current.songAt(input.heardAt(o));
      if (song != null) played.current.push({ song, sample: o.sample });
    };
    return () => { input.onOnset = null; };
  }, [input, armed]);

  useEffect(() => {
    if (!src.playing) { clock.current.reset(); if (armed) finishPass(); }
  }, [src.playing]);  // eslint-disable-line react-hooks/exhaustive-deps

  const judge = (upTo: number): Result | null => {
    const li = inputRef.current, start = passStart.current, notes = notesRef.current;
    if (!li || !notes || start == null) return null;
    const s = srcRef.current, r = s.range;
    const from = Math.max(start - 0.05, r?.start ?? -Infinity), to = Math.min(upTo, r?.end ?? Infinity);
    const exp = notes.filter((n) => n.t >= from && n.t <= to);
    const onsets = played.current.filter((p) => p.song >= from - WIN && p.song <= to + WIN);
    const m = matchOnsets(exp, onsets.map((p) => p.song), { tolerance: TOL * s.speed, window: WIN * s.speed });
    const at = notes.indexOf(exp[0]);
    const pitchOk = m.notes.map((j, i) => {
      if (j.onset == null || !exp[i].pcs.length) return null;
      const p = onsets[j.onset], k = at + i;
      // Listen until the next written note (in real seconds), once that much has come in.
      const gap = ((notes[k + 1]?.t ?? exp[i].t + 0.5) - exp[i].t) / s.speed;
      if (p.heard === undefined && li.detector.position > p.sample + li.ctx.sampleRate * (Math.min(gap, 0.2) + 0.02)) {
        p.heard = hearAt(li.detector, p.sample, gap);
      }
      return p.heard ? pitchClassesHeard(exp[i].pcs, p.heard, notes[k - 1]?.pcs) : null;
    });
    const extra = m.extra.filter((k) => onsets[k].song >= from && onsets[k].song <= to).length;
    return { judged: m.notes, pitchOk, notes: exp, onsets, extra };
  };

  function finishPass() {
    const r = armedRef.current ? judge(lastSong.current + WIN) : null;
    if (r && r.notes.length) {
      setResult(r);
      setPasses((p) => [...p.slice(-9), stats(r, srcRef.current.speed)]);
    }
    played.current = [];
    passStart.current = null;
  }

  // Judge as the song plays: a note is final once its window has gone by.
  useEffect(() => {
    if (!armed || !src.playing) return;
    const id = window.setInterval(() => {
      const r = judge(lastSong.current - WIN * srcRef.current.speed - 0.05);
      if (!r) return;
      setResult(r);
      for (let i = r.judged.length - 1; i >= 0; i--) {
        if (r.judged[i].verdict !== 'missed' || r.notes[i].t < lastSong.current - 1) {
          setLast({ j: r.judged[i], pitch: r.pitchOk[i] });
          break;
        }
      }
    }, 120);
    return () => window.clearInterval(id);
  }, [armed, src.playing, notes]);  // eslint-disable-line react-hooks/exhaustive-deps

  const arm = (on: boolean) => {
    played.current = [];
    passStart.current = null;
    setResult(null);
    setLast(null);
    setPasses([]);
    setArmed(on);
  };

  const calibrate = async () => {
    const li = inputRef.current;
    if (!li) return;
    abort.current = new AbortController();
    setCalib('run');
    setCalibMsg(null);
    const r = await li.calibrate(abort.current.signal);
    if (!r) setCalibMsg({ text: t('playalong.calibNone'), bad: true });
    else if (r.spread > 0.003) setCalibMsg({ text: t('playalong.calibUnsteady', { spread: (r.spread * 1000).toFixed(1) }), bad: true });
    else {
      setLatency(li.latency);
      setCalib('verify');
      const errs = await li.verify(abort.current.signal);
      const got = errs.filter((e): e is number => e != null);
      const worst = got.length ? Math.max(...got.map(Math.abs)) : null;
      setCalibMsg(worst == null
        ? { text: t('playalong.calibNone'), bad: true }
        : { text: t('playalong.calibDone', { latency: (li.latency * 1000).toFixed(1), worst: (worst * 1000).toFixed(1), n: got.length, total: errs.length }), bad: worst > 0.005 });
      (window as unknown as { __bsCalib?: unknown }).__bsCalib = { latency: li.latency, spread: r.spread, used: r.used, verify: errs };
    }
    setCalib('idle');
  };

  const st = result ? stats(result, src.speed) : null;
  const badBars = useMemo(() => {
    if (!result || src.playing) return [];
    const by = new Map<number, { dts: number[]; missed: number; pitch: number }>();
    result.judged.forEach((j, i) => {
      const b = result.notes[i].bar, e = by.get(b) ?? { dts: [], missed: 0, pitch: 0 };
      if (j.verdict === 'missed') e.missed++;
      else if (j.verdict !== 'ok') e.dts.push(j.dt! / src.speed);
      if (result.pitchOk[i] === false) e.pitch++;
      by.set(b, e);
    });
    return [...by.entries()].map(([bar, e]) => ({ bar, ...e, score: e.missed * 2 + e.dts.length + e.pitch }))
      .filter((x) => x.score > 0).sort((a, b) => b.score - a.score).slice(0, 5).sort((a, b) => a.bar - b.bar);
  }, [result, src.playing, src.speed]);

  if (typeof window !== 'undefined') (window as unknown as { __bsPlayAlong?: unknown }).__bsPlayAlong = { result, stats: st, passes, latency };

  return (
    <section className="pr-sec" aria-label={t('playalong.title')}>
      <h3><I.guitar />{t('playalong.title')}</h3>
      <p className="pr-hint">{t('playalong.hint')}</p>
      {!input ? (
        <div className="pr-row">
          <button className="btn primary" disabled={opening} onClick={() => open(deviceId, channel)}><I.vocals />{t('playalong.open')}</button>
        </div>
      ) : (
        <>
          <div className="pa-grid">
            <label>{t('playalong.device')}
              <select className="tselect" value={deviceId} onChange={(e) => { setDeviceId(e.target.value); void open(e.target.value, channel); }}>
                {!deviceId && <option value="">{input.label}</option>}
                {devices.map((d) => <option key={d.id} value={d.id}>{d.label}</option>)}
              </select></label>
            <label>{t('playalong.channel')}
              <select className="tselect" value={String(channel)} onChange={(e) => {
                const v = e.target.value === 'mix' ? 'mix' : (Number(e.target.value) as 0 | 1);
                setChannel(v); void open(deviceId, v);
              }}>
                <option value="mix">{t('playalong.chMix')}</option>
                <option value="0">{t('playalong.ch', { n: 1 })}</option>
                <option value="1">{t('playalong.ch', { n: 2 })}</option>
              </select></label>
            <div className="pa-level" role="meter" aria-label={t('playalong.level')} aria-valuemin={0} aria-valuemax={1} aria-valuenow={Math.round(level * 100) / 100}>
              <span style={{ width: `${Math.min(100, Math.max(0, (20 * Math.log10(level + 1e-6) + 60) / 60 * 100))}%` }} className={level > 0.95 ? 'clip' : ''} />
            </div>
          </div>

          <div className="pr-row pa-calib">
            <button className="btn" disabled={calib !== 'idle'} onClick={calibrate}><I.metronome />
              {calib === 'run' ? t('playalong.calibRunning') : calib === 'verify' ? t('playalong.calibVerifying') : t('playalong.calibrate')}</button>
            <span className="pr-sub">{latency ? t('playalong.latency', { ms: (latency * 1000).toFixed(1) }) : t('playalong.uncalibrated')}</span>
            <button className="btn" onClick={close}><I.stop />{t('playalong.close')}</button>
          </div>
          <p className="pr-hint">{t('playalong.calibHint')}</p>
          {calibMsg && <div className={`msg ${calibMsg.bad ? 'bad' : ''}`} role="status">{calibMsg.bad ? <I.warn /> : <I.ok />}{calibMsg.text}</div>}

          <div className="pa-grid">
            <label>{t('playalong.track')}
              <select className="tselect" value={trackId ?? ''} onChange={(e) => setTrack(Number(e.target.value))}>
                {src.tracks.map((x) => <option key={x.index} value={x.index}>{x.name || `#${x.index + 1}`}</option>)}
              </select></label>
          </div>
          {!notes && <p className="pr-hint"><I.warn />{t('playalong.noMap')}</p>}
          <div className="pr-row">
            {armed
              ? <button className="btn" onClick={() => arm(false)}><I.stop />{t('playalong.stop')}</button>
              : <button className="btn primary" disabled={!notes || !notes.length} onClick={() => arm(true)}><I.play />{t('playalong.start')}</button>}
            {armed && !src.playing && <span className="pr-sub">{t('playalong.waiting')}</span>}
          </div>

          {armed && result && <Strip result={result} now={now} speed={src.speed} />}
          {armed && last && src.playing && (
            <div className="pa-last" aria-live="polite">
              <Dot v={last.j.verdict} hollow={last.j.verdict === 'missed'} />
              <strong>{t(`playalong.v_${last.j.verdict}`)}</strong>
              {last.j.dt != null && <span>{ms(last.j.dt / src.speed)} ms</span>}
              {last.pitch === false && <span className="pa-pitch"><I.note />{t('playalong.pitchOff')}</span>}
            </div>
          )}
          {st && (
            <div className="pa-sum" role="status">
              <span><Dot v="ok" />{t('playalong.v_ok')} {st.ok}</span>
              <span><Dot v="early" />{t('playalong.v_early')} {st.early}</span>
              <span><Dot v="late" />{t('playalong.v_late')} {st.late}</span>
              <span><Dot v="missed" hollow />{t('playalong.v_missed')} {st.missed}</span>
              <span>{t('playalong.extra')} {st.extra}</span>
              {st.mean != null && <span>{t('playalong.offset', { mean: ms(st.mean), sd: Math.round((st.sd ?? 0) * 1000) })}</span>}
              {st.pitchMiss > 0 && <span><I.note />{t('playalong.pitchMiss', { n: st.pitchMiss })}</span>}
            </div>
          )}
          {badBars.length > 0 && (
            <ul className="pa-bars">
              {badBars.map((b) => {
                const early = b.dts.filter((d) => d < 0), late = b.dts.filter((d) => d > 0);
                const avg = (xs: number[]) => Math.round(Math.abs(xs.reduce((a, c) => a + c, 0) / xs.length) * 1000);
                return <li key={b.bar}>{t('playalong.bar', { n: b.bar + 1 })}
                  {early.length > 0 && <span><Dot v="early" />{t('playalong.v_early')} {avg(early)} ms × {early.length}</span>}
                  {late.length > 0 && <span><Dot v="late" />{t('playalong.v_late')} {avg(late)} ms × {late.length}</span>}
                  {b.missed > 0 && <span><Dot v="missed" hollow />{t('playalong.v_missed')} {b.missed}</span>}
                  {b.pitch > 0 && <span><I.note />{t('playalong.pitchMiss', { n: b.pitch })}</span>}</li>;
              })}
            </ul>
          )}
          {passes.length > 1 && (
            <div className="pa-passes" aria-label={t('playalong.passes')}>
              {passes.map((p, i) => {
                const n = p.ok + p.early + p.late + p.missed;
                return <span key={i} title={p.mean != null ? t('playalong.offset', { mean: ms(p.mean), sd: Math.round((p.sd ?? 0) * 1000) }) : ''}>
                  {t('playalong.pass', { n: i + 1 })} {n ? Math.round((p.ok / n) * 100) : 0}%</span>;
              })}
            </div>
          )}
        </>
      )}
      {error && <div className="msg bad" role="alert"><I.error />{error}</div>}
    </section>
  );
}

// The last few seconds as a lane: a tick at each written note, its dot coloured by the verdict and
// raised when played early, lowered when late (1 px per 4 ms, so 20 ms shows).
function Strip({ result, now, speed }: { result: Result; now: number; speed: number }) {
  const span = 4 * speed, from = now - span * 0.8, W = 320, H = 34;
  const x = (s: number) => ((s - from) / span) * W;
  return (
    <svg className="pa-strip" viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label={t('playalong.strip')}>
      <line x1="0" x2={W} y1={H / 2} y2={H / 2} className="pa-lane" />
      <line x1={x(now)} x2={x(now)} y1="2" y2={H - 2} className="pa-now" />
      {result.notes.map((n, i) => {
        if (n.t < from || n.t > from + span) return null;
        const j = result.judged[i];
        const cx = x(n.t), off = j.dt != null ? Math.max(-10, Math.min(10, (j.dt / speed) * 1000 / 4)) : 0;
        return <g key={i}>
          <line x1={cx} x2={cx} y1={H / 2 - 6} y2={H / 2 + 6} className="pa-tick" />
          <circle cx={cx} cy={H / 2 + off} r="3.5" fill={j.verdict === 'missed' ? 'none' : COLORS[j.verdict]} stroke={COLORS[j.verdict]} strokeWidth="1.4" />
        </g>;
      })}
    </svg>
  );
}
