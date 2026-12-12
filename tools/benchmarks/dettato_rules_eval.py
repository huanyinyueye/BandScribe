"""Offline evaluation of Phase 1 (Rescue + Conflict-free Dettato-only) and Phase 3 (Bass).

Replicates Go's VotePitchRuns, DropRootOctaves, KeepLowestSimultaneous, and Consensus
exactly on cached runs so we can:
  1. Verify exact parity between re-voted [shift0, shift+1, shift-1] and
     raw_muscriptor_medium_guitar.json on disk.
  2. Measure precision and delta-F1 of Rule 1 (1-vote shift=0 rescued by Dettato)
     and Rule 2 (conflict-free Dettato-only notes) independently and combined.
  3. Select Rule 2 confidence threshold via leave-one-song-out CV on the clean set
     (Neo, Ringing, Sing Alive 0-225 s), plus check Song I am recall and Neo 30-90 s.
  4. Check Rule 2 on Ringing bass (Phase 3).
"""

from __future__ import annotations

import json
import sys
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parent))
from score_family import load_ref_family, match_and_score, pool_summaries  # noqa: E402

FAMILY_RANGES = {
    "guitar": (26, 88),
    "bass": (19, 72),
    "piano": (21, 108),
    "vocals": (36, 96),
    "other": (12, 120),
}

# Drop D playable range for guitar (matches internal/tab/tunings.go: 38..64+24=88)
DROP_D_RANGE = (38, 88)

SONGS = {
    "neo": {
        "run_dir": ".cache/eval-new/neo",
        "shift0": ".cache/eval-d/shift0/neo_shift0_guitar.json",
    },
    "ringing": {
        "run_dir": ".cache/eval-new/ringing",
        "shift0": ".cache/eval-d/shift0/ringing_shift0_guitar.json",
    },
    "singalive": {
        "run_dir": ".cache/eval-gaps/e2e/singalive",
        "shift0": ".cache/eval-d/shift0/singalive_shift0_guitar.json",
    },
    "songiam": {
        "run_dir": ".cache/eval-gaps/e2e/songiam",
        "shift0": ".cache/eval-d/shift0/songiam_shift0_guitar.json",
    },
}


def load_json(path: str | Path) -> list[dict]:
    notes = json.loads(Path(path).read_text(encoding="utf-8"))
    for n in notes:
        if "confidence" not in n:
            n["confidence"] = float(n.get("conf", 1.0))
    return notes


def sort_notes(notes: list[dict]) -> list[dict]:
    return sorted(notes, key=lambda n: (n["onset"], n["pitch"], n["offset"]))


def vote_pitch_runs_with_rejected(
    runs: list[tuple[int, list[dict]]],
    min_votes: int = 2,
    tolerance: float = 0.04,
) -> tuple[list[dict], list[dict]]:
    """Exact port of Go's VotePitchRuns, also returning 1-vote shift=0 rejected notes."""
    pool = []
    for shift, notes in runs:
        for n in notes:
            pool.append((dict(n), shift))
    pool.sort(key=lambda item: (item[0]["onset"], item[0]["pitch"]))
    used = [False] * len(pool)
    out: list[dict] = []
    rejected_shift0: list[dict] = []
    n_runs = len(runs)
    for idx, (anchor, anchor_shift) in enumerate(pool):
        if used[idx]:
            continue
        members = [(anchor, anchor_shift)]
        shifts = {anchor_shift: True}
        used[idx] = True
        for other_idx in range(idx + 1, len(pool)):
            other, other_shift = pool[other_idx]
            if other["onset"] - anchor["onset"] > tolerance:
                break
            if not used[other_idx] and other["pitch"] == anchor["pitch"] and other_shift not in shifts:
                members.append((other, other_shift))
                used[other_idx] = True
                shifts[other_shift] = True
        if len(members) < min_votes:
            if len(members) == 1 and anchor_shift == 0:
                base = dict(anchor)
                base["flags"] = list(base.get("flags", [])) + ["pitch-votes:1"]
                base["confidence"] = float(base.get("confidence", 1.0)) * (1.0 / n_runs)
                rejected_shift0.append(base)
            continue
        base = dict(anchor)
        if 0 in shifts:
            for m_note, m_shift in members:
                if m_shift == 0:
                    base = dict(m_note)
                    break
        else:
            onsets = sorted(m[0]["onset"] for m in members)
            offsets = sorted(m[0]["offset"] for m in members)
            mid = len(onsets) // 2
            med_on = onsets[mid] if len(onsets) % 2 == 1 else (onsets[mid - 1] + onsets[mid]) / 2.0
            med_off = offsets[mid] if len(offsets) % 2 == 1 else (offsets[mid - 1] + offsets[mid]) / 2.0
            base["onset"] = med_on
            base["offset"] = max(med_on, med_off)
        base["flags"] = list(base.get("flags", [])) + [f"pitch-votes:{len(members)}"]
        base["confidence"] = float(base.get("confidence", 1.0)) * (len(members) / n_runs)
        out.append(base)
    return sort_notes(out), sort_notes(rejected_shift0)


def drop_root_octaves(notes: list[dict], tolerance: float = 0.035) -> tuple[list[dict], list[dict]]:
    ordered = sorted((dict(n) for n in notes), key=lambda n: n["onset"])
    kept: list[dict] = []
    dropped: list[dict] = []
    i = 0
    while i < len(ordered):
        j = i + 1
        while j < len(ordered) and ordered[j]["onset"] - ordered[i]["onset"] <= tolerance:
            j += 1
        chord = ordered[i:j]
        root = min(n["pitch"] for n in chord)
        has_fifth = any(n["pitch"] == root + 7 for n in chord)
        for n in chord:
            if has_fifth and n["pitch"] == root + 12:
                dropped.append(n)
            else:
                kept.append(n)
        i = j
    return sort_notes(kept), sort_notes(dropped)


def keep_lowest_simultaneous(notes: list[dict], tolerance: float = 0.05) -> tuple[list[dict], list[dict]]:
    ordered = sorted((dict(n) for n in notes), key=lambda n: n["onset"])
    kept: list[dict] = []
    dropped: list[dict] = []
    i = 0
    while i < len(ordered):
        j = i + 1
        while j < len(ordered) and ordered[j]["onset"] - ordered[i]["onset"] <= tolerance:
            j += 1
        cluster = ordered[i:j]
        best = 0
        for idx in range(1, len(cluster)):
            if cluster[idx]["pitch"] < cluster[best]["pitch"] or (
                cluster[idx]["pitch"] == cluster[best]["pitch"]
                and cluster[idx]["confidence"] > cluster[best]["confidence"]
            ):
                best = idx
        for idx, n in enumerate(cluster):
            if idx == best:
                kept.append(n)
            else:
                dropped.append(n)
        i = j
    return sort_notes(kept), sort_notes(dropped)


def match_notes_go(
    primary: list[dict],
    secondary: list[dict],
    tolerance: float = 0.05,
    same_pitch: bool = True,
) -> list[tuple[int, int]]:
    """Exact port of Go's MatchNotes (greedy closest onset distance)."""
    sec_order = sorted(range(len(secondary)), key=lambda i: secondary[i]["onset"])
    pri_order = sorted(range(len(primary)), key=lambda i: primary[i]["onset"])
    start = 0
    candidates: list[tuple[float, int, int]] = []
    for p_idx in pri_order:
        p = primary[p_idx]
        while start < len(sec_order) and secondary[sec_order[start]]["onset"] < p["onset"] - tolerance:
            start += 1
        for s_idx in sec_order[start:]:
            s = secondary[s_idx]
            if s["onset"] > p["onset"] + tolerance:
                break
            if (not same_pitch) or p["pitch"] == s["pitch"]:
                candidates.append((abs(p["onset"] - s["onset"]), p_idx, s_idx))
    candidates.sort()
    used_p = [False] * len(primary)
    used_s = [False] * len(secondary)
    pairs: list[tuple[int, int]] = []
    for _, p_idx, s_idx in candidates:
        if not used_p[p_idx] and not used_s[s_idx]:
            pairs.append((p_idx, s_idx))
            used_p[p_idx] = True
            used_s[s_idx] = True
    pairs.sort()
    return pairs


def has_conflict(note: dict, reference_notes: list[dict], tolerance: float, monophonic: bool = False) -> bool:
    onset = note["onset"]
    pitch = note["pitch"]
    for ref in reference_notes:
        if ref["onset"] < onset - tolerance:
            continue
        if ref["onset"] > onset + tolerance:
            break
        if monophonic:
            return True
        diff = abs(pitch - ref["pitch"])
        if diff in (0, 1, 12):
            return True
    return False


def is_power_chord_octave(note: dict, reference_notes: list[dict], tolerance: float = 0.035) -> bool:
    onset = note["onset"]
    pitch = note["pitch"]
    chord = [n for n in reference_notes if abs(n["onset"] - onset) <= tolerance]
    if not chord:
        return False
    chord_pitches = [n["pitch"] for n in chord] + [pitch]
    root = min(chord_pitches)
    has_fifth = (root + 7) in chord_pitches
    return has_fifth and pitch == root + 12


def run_consensus_sim(
    primary: list[dict],
    secondary: list[dict],
    rejected_shift0: list[dict],
    family: str,
    tolerance: float = 0.05,
    enable_rescue: bool = False,
    rescue_octave_filter: bool = False,
    rescue_conf_mode: str = "dettato",
    enable_sec_only: bool = False,
    sec_only_thresh: float = 0.55,
    sec_only_min_dur: float = 0.08,
    sec_only_conf_scale: float = 0.48,
    sec_only_monophonic_conflict: bool = False,
    filter_drop_d: bool = True,
) -> tuple[list[dict], dict]:
    low_p, high_p = FAMILY_RANGES[family]
    pairs = match_notes_go(primary, secondary, tolerance, same_pitch=True)
    used_p = [False] * len(primary)
    used_s = [False] * len(secondary)
    out: list[dict] = []
    for p_idx, s_idx in pairs:
        p = dict(primary[p_idx])
        s = secondary[s_idx]
        p["confidence"] = 0.55 + 0.45 * float(p["confidence"]) * (0.5 + 0.5 * float(s["confidence"]))
        p["origin"] = "matched"
        out.append(p)
        used_p[p_idx] = True
        used_s[s_idx] = True
    for p_idx, p in enumerate(primary):
        if not used_p[p_idx]:
            q = dict(p)
            q["confidence"] = float(q["confidence"]) * 0.42
            q["origin"] = "primary_only"
            out.append(q)

    rem_sec_indices = [i for i in range(len(secondary)) if not used_s[i]]
    rem_sec = [secondary[i] for i in rem_sec_indices]

    rescued_notes: list[dict] = []
    if enable_rescue and rejected_shift0 and rem_sec:
        pri_sorted = sort_notes(primary)
        r_pairs = match_notes_go(rejected_shift0, rem_sec, tolerance, same_pitch=True)
        for r_idx, rs_idx in r_pairs:
            rn = dict(rejected_shift0[r_idx])
            sn = rem_sec[rs_idx]
            if rescue_octave_filter and is_power_chord_octave(rn, pri_sorted, 0.035):
                continue
            s_conf = float(sn["confidence"])
            if rescue_conf_mode == "dettato":
                rn["confidence"] = s_conf
            elif rescue_conf_mode == "formula":
                rn["confidence"] = 0.55 + 0.45 * (1.0 / 3.0) * (0.5 + 0.5 * s_conf)
            elif rescue_conf_mode == "scaled":
                rn["confidence"] = 0.35 + 0.50 * s_conf
            rn["origin"] = "rescued"
            rescued_notes.append(rn)
            used_s[rem_sec_indices[rs_idx]] = True
        out.extend(rescued_notes)

    musc_ref = sort_notes(primary + rescued_notes)

    added_sec_only: list[dict] = []
    if enable_sec_only:
        for s_idx, sn in enumerate(secondary):
            if used_s[s_idx]:
                continue
            dur = sn["offset"] - sn["onset"]
            if dur < sec_only_min_dur:
                continue
            if sn["pitch"] < low_p or sn["pitch"] > high_p:
                continue
            if float(sn["confidence"]) < sec_only_thresh:
                continue
            if has_conflict(sn, musc_ref, tolerance, monophonic=sec_only_monophonic_conflict):
                continue
            an = dict(sn)
            an["confidence"] = min(0.49, float(sn["confidence"]) * sec_only_conf_scale)
            an["origin"] = "dettato_only"
            added_sec_only.append(an)
        out.extend(added_sec_only)

    out = sort_notes(out)
    if filter_drop_d and family == "guitar":
        lo, hi = DROP_D_RANGE
        out = [n for n in out if lo <= n["pitch"] <= hi]
    meta = {
        "n_matched": len(pairs),
        "n_primary_only": sum(1 for u in used_p if not u),
        "n_rescued": len(rescued_notes),
        "n_dettato_only": len(added_sec_only),
    }
    return out, meta


def notes_to_arrays(
    notes: list[dict],
    min_time: float | None = None,
    max_time: float | None = None,
) -> tuple[np.ndarray, np.ndarray, list[dict]]:
    filt = notes
    if min_time is not None:
        filt = [n for n in filt if n["onset"] >= min_time]
    if max_time is not None:
        filt = [n for n in filt if n["onset"] < max_time]
    arr = np.array(
        [(n["onset"], max(n["offset"], n["onset"] + 0.05), n["pitch"]) for n in filt],
        dtype=float,
    ).reshape(-1, 3)
    conf = np.array([float(n["confidence"]) for n in filt], dtype=float)
    return arr, conf, filt


def main() -> None:
    align = json.loads(Path("tools/benchmarks/reference_alignment.json").read_text(encoding="utf-8"))["songs"]

    song_data: dict[str, dict] = {}
    print("=== 1. Parity Check: Re-voted [shift0, shift+1, shift-1] vs raw_muscriptor_medium_guitar.json ===")
    for name, info in SONGS.items():
        run_dir = Path(info["run_dir"])
        shift0 = load_json(info["shift0"])
        shift_p1 = load_json(run_dir / "notes" / "raw_muscriptor_medium_guitar_shift+1.json")
        shift_m1 = load_json(run_dir / "notes" / "raw_muscriptor_medium_guitar_shift-1.json")
        disk_raw = load_json(run_dir / "notes" / "raw_muscriptor_medium_guitar.json")
        dettato = load_json(run_dir / "notes" / "raw_dettato_guitar.json")

        voted, rejected0 = vote_pitch_runs_with_rejected([(0, shift0), (1, shift_p1), (-1, shift_m1)], 2, 0.04)
        kept, oct_dropped = drop_root_octaves(voted, 0.035)
        print(
            f"  {name:10s}: disk_raw={len(disk_raw):4d}, sim_kept={len(kept):4d}, diff={len(kept)-len(disk_raw):+d}, "
            f"shift0={len(shift0):4d}, rejected_shift0={len(rejected0):4d}, oct_dropped={len(oct_dropped):3d}, dettato={len(dettato):4d}"
        )
        ref = load_ref_family(
            align[name]["reference"],
            "guitar",
            offset=align[name]["audio_offset_seconds"],
            max_time=align[name]["max_time"],
        )
        song_data[name] = {
            "primary": kept,
            "rejected0": rejected0,
            "dettato": dettato,
            "ref": ref,
            "align": align[name],
        }

    clean_names = ["neo", "ringing", "singalive"]

    def eval_config(label: str, **kwargs) -> dict:
        per_song = {}
        clean_items = []
        for name in ["neo", "ringing", "singalive", "songiam"]:
            sd = song_data[name]
            notes, meta = run_consensus_sim(sd["primary"], sd["dettato"], sd["rejected0"], "guitar", **kwargs)
            arr, conf, filt = notes_to_arrays(notes, max_time=sd["align"]["max_time"])
            summ, ok = match_and_score(sd["ref"], arr, conf, include_drop_curve=False)
            origins = {}
            for orig in ("matched", "primary_only", "rescued", "dettato_only"):
                idx = [i for i, n in enumerate(filt) if n.get("origin") == orig]
                if idx:
                    origins[orig] = {"count": len(idx), "acc": round(float(ok[idx].mean()), 4)}
            summ["origins"] = origins
            summ["meta"] = meta
            if name == "neo":
                ref30 = load_ref_family(
                    align["neo"]["reference"],
                    "guitar",
                    offset=align["neo"]["audio_offset_seconds"],
                    min_time=30.0,
                    max_time=90.0,
                )
                arr30, conf30, _ = notes_to_arrays(notes, min_time=30.0, max_time=90.0)
                s30, _ = match_and_score(ref30, arr30, conf30, include_drop_curve=False)
                summ["neo_30_90_f"] = s30["f"]
            per_song[name] = summ
            if name in clean_names:
                clean_items.append((sd["ref"], arr, conf, ok))
        pooled = pool_summaries(clean_items, include_drop_curve=False)
        return {"label": label, "per_song": per_song, "pooled": pooled}

    print("\n=== 2. Ablation on Clean Set (Neo, Ringing, Sing Alive 0-225 s) + Song I am ===")
    base = eval_config("baseline")
    r1_no_oct = eval_config("rule1_only_no_oct", enable_rescue=True, rescue_octave_filter=False, rescue_conf_mode="dettato")
    r1_oct = eval_config("rule1_only_with_oct", enable_rescue=True, rescue_octave_filter=True, rescue_conf_mode="dettato")
    r1_formula = eval_config("rule1_formula_conf", enable_rescue=True, rescue_octave_filter=True, rescue_conf_mode="formula")
    r1_scaled = eval_config("rule1_scaled_conf", enable_rescue=True, rescue_octave_filter=True, rescue_conf_mode="scaled")

    for res in (base, r1_no_oct, r1_oct, r1_formula, r1_scaled):
        p = res["pooled"]
        ps = res["per_song"]
        resc_acc = [
            f"{n}:{ps[n]['origins'].get('rescued', {}).get('count', 0)}({ps[n]['origins'].get('rescued', {}).get('acc', '-')})"
            for n in clean_names
        ]
        print(
            f"  {res['label']:22s} | pooled F1={p['f']:.4f} (dF={p['f']-base['pooled']['f']:+.4f}) AUC={p['auc']:.4f} | "
            f"neo={ps['neo']['f']:.4f}(30-90:{ps['neo']['neo_30_90_f']:.4f}) ring={ps['ringing']['f']:.4f} "
            f"sing={ps['singalive']['f']:.4f} iamR={ps['songiam']['r']:.4f} | rescued: {' '.join(resc_acc)}"
        )

    print("\n=== 3. Rule 2 Threshold Sweep (with Rule 1 + oct filter) ===")
    thresholds = [0.25, 0.30, 0.35, 0.40, 0.45, 0.50, 0.55, 0.60, 0.65, 0.70, 0.75, 0.80, 0.85, 0.90]
    sweep_results = {}
    for thr in thresholds:
        res = eval_config(
            f"r1+r2@{thr:.2f}",
            enable_rescue=True,
            rescue_octave_filter=True,
            rescue_conf_mode="dettato",
            enable_sec_only=True,
            sec_only_thresh=thr,
        )
        sweep_results[thr] = res
        p = res["pooled"]
        ps = res["per_song"]
        add_info = [
            f"{n}:{ps[n]['origins'].get('dettato_only', {}).get('count', 0)}({ps[n]['origins'].get('dettato_only', {}).get('acc', '-')})"
            for n in clean_names
        ]
        print(
            f"  thr={thr:.2f} | pooled F1={p['f']:.4f} (dF={p['f']-base['pooled']['f']:+.4f}) AUC={p['auc']:.4f} | "
            f"neo={ps['neo']['f']:.4f}({ps['neo']['f']-base['per_song']['neo']['f']:+.4f}) "
            f"ring={ps['ringing']['f']:.4f}({ps['ringing']['f']-base['per_song']['ringing']['f']:+.4f}) "
            f"sing={ps['singalive']['f']:.4f}({ps['singalive']['f']-base['per_song']['singalive']['f']:+.4f}) "
            f"iamR={ps['songiam']['r']:.4f} | added: {' '.join(add_info)}"
        )

    print("\n=== 4. Leave-One-Song-Out CV for Rule 2 Threshold (Clean Set) ===")
    loso_records = []
    for held_out in clean_names:
        train_songs = [n for n in clean_names if n != held_out]
        best_thr = None
        best_train_f = -1.0
        for thr in thresholds:
            ps = sweep_results[thr]["per_song"]
            tp_sum = sum(ps[n]["tp"] for n in train_songs)
            est_sum = sum(ps[n]["n_est"] for n in train_songs)
            ref_sum = sum(ps[n]["n_ref"] for n in train_songs)
            p_tr = tp_sum / est_sum if est_sum else 0.0
            r_tr = tp_sum / ref_sum if ref_sum else 0.0
            f_tr = (2 * p_tr * r_tr / (p_tr + r_tr)) if (p_tr + r_tr) > 0 else 0.0
            if f_tr > best_train_f:
                best_train_f = f_tr
                best_thr = thr
        held_res = sweep_results[best_thr]["per_song"][held_out]
        held_base = base["per_song"][held_out]
        rec = {
            "held_out": held_out,
            "train_songs": train_songs,
            "best_thr": best_thr,
            "train_pooled_f": round(best_train_f, 4),
            "held_base_f": held_base["f"],
            "held_new_f": held_res["f"],
            "held_delta_f": round(held_res["f"] - held_base["f"], 4),
            "held_auc": held_res["auc"],
        }
        loso_records.append(rec)
        print(
            f"  hold out {held_out:10s} -> best_thr={best_thr:.2f} (train pooled F1={best_train_f:.4f}) | "
            f"held-out F1: {held_base['f']:.4f} -> {held_res['f']:.4f} ({held_res['f']-held_base['f']:+.4f}), AUC={held_res['auc']:.4f}"
        )

    print("\n=== 5. Rule 2 Only Sweep (no Rule 1) ===")
    for thr in [0.35, 0.45, 0.55, 0.65, 0.75]:
        res = eval_config(f"r2_only@{thr:.2f}", enable_rescue=False, enable_sec_only=True, sec_only_thresh=thr)
        p = res["pooled"]
        ps = res["per_song"]
        print(
            f"  r2_only thr={thr:.2f} | pooled F1={p['f']:.4f} (dF={p['f']-base['pooled']['f']:+.4f}) | "
            f"neo={ps['neo']['f']:.4f} ring={ps['ringing']['f']:.4f} sing={ps['singalive']['f']:.4f}"
        )

    print("\n=== 6. Phase 3: Ringing Bass Check ===")
    ring_dir = Path(".cache/eval-new/ringing")
    bass_pri_raw = load_json(ring_dir / "notes" / "raw_muscriptor_medium_bass.json")
    bass_sec_raw = load_json(ring_dir / "notes" / "raw_dettato_bass.json")
    bass_pri, _ = keep_lowest_simultaneous(bass_pri_raw, 0.05)
    bass_sec, _ = keep_lowest_simultaneous(bass_sec_raw, 0.05)
    bass_ref = load_ref_family(align["ringing"]["reference"], "bass", offset=align["ringing"]["audio_offset_seconds"])

    bass_base_notes, _ = run_consensus_sim(bass_pri, bass_sec, [], "bass", filter_drop_d=False)
    b_arr, b_conf, _ = notes_to_arrays(bass_base_notes)
    b_base, _ = match_and_score(bass_ref, b_arr, b_conf, include_drop_curve=False)
    print(f"  bass baseline: P={b_base['p']:.4f} R={b_base['r']:.4f} F1={b_base['f']:.4f} AUC={b_base['auc']:.4f} n_est={b_base['n_est']}")

    bass_records = []
    for mono_conflict in (False, True):
        for thr in [0.35, 0.45, 0.50, 0.55, 0.60, 0.65, 0.70, 0.75, 0.80]:
            bn, _ = run_consensus_sim(
                bass_pri,
                bass_sec,
                [],
                "bass",
                enable_sec_only=True,
                sec_only_thresh=thr,
                sec_only_monophonic_conflict=mono_conflict,
                filter_drop_d=False,
            )
            arr, conf, filt = notes_to_arrays(bn)
            s, ok = match_and_score(bass_ref, arr, conf, include_drop_curve=False)
            added_idx = [i for i, n in enumerate(filt) if n.get("origin") == "dettato_only"]
            add_acc = round(float(ok[added_idx].mean()), 4) if added_idx else None
            bass_records.append(
                {
                    "mono_conflict": mono_conflict,
                    "thr": thr,
                    "p": s["p"],
                    "r": s["r"],
                    "f": s["f"],
                    "delta_f": round(s["f"] - b_base["f"], 4),
                    "auc": s["auc"],
                    "n_added": len(added_idx),
                    "add_acc": add_acc,
                }
            )
            print(
                f"  bass mono_conflict={str(mono_conflict):5s} thr={thr:.2f} | "
                f"P={s['p']:.4f} R={s['r']:.4f} F1={s['f']:.4f} (dF={s['f']-b_base['f']:+.4f}) AUC={s['auc']:.4f} "
                f"added={len(added_idx):3d} (acc={add_acc})"
            )

    out_path = Path(".cache/eval-d/phase1_offline.json")
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(
        json.dumps(
            {
                "baseline": base,
                "rule1_no_oct": r1_no_oct,
                "rule1_oct": r1_oct,
                "rule1_formula": r1_formula,
                "rule1_scaled": r1_scaled,
                "sweep": {str(k): v for k, v in sweep_results.items()},
                "loso": loso_records,
                "bass_base": b_base,
                "bass_sweep": bass_records,
            },
            indent=2,
        ),
        encoding="utf-8",
    )
    print(f"\nSaved full results to {out_path}")


if __name__ == "__main__":
    main()
