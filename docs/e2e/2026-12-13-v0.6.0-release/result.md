# v0.6.0 release

Release: https://github.com/huanyinyueye/BandScribe/releases/tag/v0.6.0 (tag at b706d72).

## Contents
- Dettato replaces Basic Pitch as the second pitched model (docs/e2e/2026-12-12-replace-basic-pitch).
- Rescue of 1-vote MuScriptor notes Dettato confirms, conflict-free Dettato-only notes (docs/e2e/2026-12-12-dettato-features).
- Guitar–bass unisons kept, combined-guitar chord overflow on a "Guitar (unplaced)" staff, octave and tuning rules on the single-model (lightweight) path (docs/e2e/2026-12-13-band-logic).
- Update check at launch (9e79e4f, another session).

## Build
- GPU: Actions run 49010770750 from b706d72 (setup 185 MB, 7z 183 MB), provenance attested; `gh attestation verify` passes.
- CPU: `scripts/package_app.ps1 -Flavor cpu` on this machine from b706d72 (setup 31 MB, 7z 28 MB). Native code unchanged since v0.5.1, so the cached CPU audio.cpp runtime was reused.
- An earlier GPU build (run 49009181425, 6eff69e) was not published: its install check found QA warnings on the overflow staff (low_conf set above the threshold), fixed in b706d72.

## Install check (fresh extraction, PATH = Windows system folders only, 60 s clip of Neo-Aspect 30–90 s)
| Package | Profile | Model cache | Result |
| --- | --- | --- | --- |
| GPU | balanced | empty except MuScriptor copied in | 76 s; MuScriptor CUDA + Dettato DirectML; QA pass; GP, GP5, MIDI, MusicXML; guitar F1 on the clip 0.692, identical to the dev build of the same commit |
| CPU | lightweight | empty (downloads beat_this, htdemucs_6s, dettato), reused for the rerun | 67 s; HTDemucs CPU + Dettato; QA pass; 12 notes on the unplaced staff |

The first GPU run with a truly empty cache skipped MuScriptor: the Hugging Face token on this machine has expired (`OAuth token has expired`), so the gated download returned 401. This is the existing licence/token path, unchanged in this release.

## Checked from the published release
- Both setup files downloaded with `gh release download`; SHA-256 match `SHA256SUMS.txt`.

## Not verified
- MuScriptor download into an empty cache (expired local HF token).
- Installer wizard, silent install and uninstall of 0.6.0.
- The update check offering 0.6.0 to a 0.5.1 install.
