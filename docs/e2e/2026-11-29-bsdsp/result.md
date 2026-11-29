# Phase 2 bsdsp 整曲驗收

用 `.venv-notorch` 的 balanced 設定、吉他單軌與 Drop D 調弦，從兩首歌的原始音檔及各自固定的分軌快取跑到匯出。兩首皆由 MuScriptor 與 Basic Pitch 產出音符，並寫出 `.gp`、`.gp5`、`.mid`、`.musicxml`。以人工譜比對下列吉他 F1。

| 曲目 | 片段 | Python 基準 | bsdsp |
|---|---|---:|---:|
| Neo-Aspect | 全曲 | 0.675367882 | 0.675367882 |
| Neo-Aspect | 30–90 秒 | 0.783647799 | 0.783647799 |
| Ringing Bloom | 全曲 | 0.813655761 | 0.813655761 |
| Ringing Bloom | 30–90 秒 | 0.809734513 | 0.809734513 |

兩首的拍點、強拍、拍號及小節位置皆與 Python 基準完全一致。分軌沿用同一批資料以隔離 DSP 變更，這次未重新分軌。Neo-Aspect 既有整曲 audio.cpp 對 torch 的逐軌 SI-SDR 為 bass 58.9、drums 58.8、other 52.7、vocals 59.7、guitar 56.3、piano 53.6 dB。量測方式見 [audio.cpp CUDA 報告](../2026-11-22-audiocpp-gpu/result.md)。

兩首取開頭 60 秒執行 `scripts.parity_dsp`，皆為 0 項失敗。PocketFFT 在 MSVC 與 SciPy 的 π/4 旋轉因子曾相差 1 ULP，Ringing Bloom 的低能量前奏放大了誤差。對齊後，Ringing Bloom 全曲降一個及升一個半音的最大絕對樣本誤差各為 `2.3841858e-7` 和 `1.7881393e-7`，超過 `1e-5` 的樣本皆為 0。

採用 bsdsp 的移調、重取樣、mel、chroma 與 CQT。Rubber Band R3 的 Ringing Bloom 全曲 F1 為 0.805876393，低於基準，因此不納入。Basic Pitch 直接使用同一組 ONNX 模型和 CPU 推論，保留跨模型共識規則。

日誌位於 `.cache/e2e-bsdsp/`，包括 `gpu-{neo,ringing}-twiddle.log`、`accuracy-{neo,ringing}-twiddle.log`、`parity-{neo,ringing}-twiddle.log`、`ringing-full-pitch-twiddle.log`。
