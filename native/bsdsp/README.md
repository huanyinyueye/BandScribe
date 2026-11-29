# bsdsp

C++ DSP behind a C ABI (`include/bsdsp.h`). It replaces the librosa 0.11 and python-soxr 1.1 calls
BandScribe used: `soxr.resample`, `librosa.effects.pitch_shift`, `librosa.feature.melspectrogram`,
`librosa.feature.chroma_stft` and `librosa.feature.chroma_cqt` (with `estimate_tuning`).

Build (MSVC 2022 + CMake): `powershell -File native/bsdsp/build.ps1`. Output: `bin/bsdsp.dll` and
`bin/soxr.dll`. Python loads it through `bandscribe/runtime/bsdsp.py`.

Install the `parity` dependency group and run `python -m scripts.parity_dsp path/to/stem.wav`.
Resampling is bit-identical to python-soxr in the parity cases. Pitch shift, mel and STFT chroma
have peak-relative error below `2e-6`. Normalised CQT chroma is checked with a tolerance of `1e-4`
to account for round-off in quiet frames.

## Third-party code and licences

| Component | Use | Licence |
|---|---|---|
| librosa 0.11 | `src/spectral.cpp`, `src/features.cpp`, `src/constantq.cpp` follow its STFT, ISTFT, phase vocoder, time stretch, pitch shift, mel / chroma filters, piptrack, tuning estimation and CQT | ISC, (c) 2013--2023 librosa development team, `third_party/librosa_LICENSE.md` |
| pocketfft (C++ header-only) | FFT, the same code numpy 2 uses (`third_party/pocketfft_hdronly.h`) | BSD-3-Clause, `third_party/pocketfft_LICENSE.md` |
| libsoxr | resampling, linked dynamically as `soxr.dll` | LGPL-2.1-or-later; source: https://github.com/dofuuz/soxr at `a66f3eeeeb62a32403ff143b756eed92b1ec6b62`; licence copied to `bin/soxr-LICENCE.txt` |
