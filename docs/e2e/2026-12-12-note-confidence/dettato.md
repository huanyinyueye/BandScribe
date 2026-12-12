# Track B：Dettato 作為第二意見與 Basic Pitch 消融評估

## 環境與執行命令

- 環境：`.cache/eval-dettato/venv`（`uv` 建立，`UV_CACHE_DIR` / `PIP_CACHE_DIR` / `HF_HOME` / `DETTATO_WEIGHTS` 皆位於 `.cache/eval-dettato/`）
- 套件：`dettato==2.0.1` 鎖定 commit `097b0bd3061ff367e36d4f9a1b9970aa0a62ae1a`（`kobimusic/dettato`）、`torch==2.14.1+cu126`、`mir-eval==0.8.2`
- 評分規則：`mir_eval.transcription.matched_pairs`（onset 容忍 `50 ms`、同 MIDI 音高、一對一配對），參考為 `out/reference/{neo,ringing,singalive,songiam}.json` 吉他軌（共 `15,260` 音符）。
- `consensus.go` 重建參數：onset 容忍 `50 ms`、同音高；`agreed = 0.6 + 0.4*(c_p+c_s)/2`、`primary_only = 0.7*c_p`、`secondary_only = 0.35*c_s`（註：實機吉他流程在 `internal/symbolic/symbolic.go:141` 會於 `Consensus` 後額外刪除 Basic Pitch 獨有音符）。

```powershell
# 安裝與固定 commit
uv pip install --python .cache/eval-dettato/venv/Scripts/python.exe `
  "git+https://github.com/kobimusic/dettato.git@097b0bd3061ff367e36d4f9a1b9970aa0a62ae1a"

# Q1：Basic Pitch 消融（使用既有 notes/raw_*.json）
.cache/eval-dettato/venv/Scripts/python.exe tools/benchmarks/consensus_ablation.py `
  --mode bp --out-json .cache/eval-dettato/outputs/q1_bp.json `
  > .cache/eval-dettato/outputs/q1_bp.log 2>&1

# Q2 & Q4 (GPU)：四首 guitar stem + full mix 推論與計分
.cache/eval-dettato/venv/Scripts/python.exe tools/benchmarks/dettato_eval.py `
  --run-gpu --include-mix --batch 2 --score `
  > .cache/eval-dettato/outputs/gpu_run.log 2>&1

# Q3：Dettato 取代 Basic Pitch（guitar_transcriber / guitar_evidence / mix_transcriber）
foreach ($v in @("guitar_transcriber", "guitar_evidence", "mix_transcriber")) {
  .cache/eval-dettato/venv/Scripts/python.exe tools/benchmarks/consensus_ablation.py `
    --mode dettato --variant $v `
    --out-json ".cache/eval-dettato/outputs/q3_$v.json" `
    > ".cache/eval-dettato/outputs/q3_$v.log" 2>&1
}

# Q4 (CPU)：單曲 songiam 全曲 CPU 實測（241.56 s）
.cache/eval-dettato/venv/Scripts/python.exe tools/benchmarks/dettato_eval.py `
  --run-cpu --cpu-song songiam `
  > .cache/eval-dettato/outputs/cpu_songiam_full.log 2>&1
```

## 基準對齊驗證

| 曲目 / 資料集 | Offset (s) | Ref 吉他音符 | 驗證目標 | 實測 F1 (P / R) |
| --- | ---: | ---: | --- | --- |
| `out/neo-split/notes/final_guitar.json` (30–90 s) | `0.172125` | 762 | ≈ 0.764 | **0.7647** (0.7456 / 0.7848) |
| `out/neo-split/notes/final_guitar.json` (全曲) | `0.172125` | 3,542 | ≈ 0.684 | **0.6807** (0.6199 / 0.7547) |
| `out/neo-guitar-pc` (`final_guitar.json`) | `0.172125` | 3,542 | — | 0.6706 (30–90 s: 0.7099) |
| `out/ringing-guitar-pc` (`final_guitar.json`) | `0.000000` | 5,164 | — | 0.8092 (0.8607 / 0.7636) |
| `out/singalive` (`final_guitar.json`) | `0.115000` | 4,686 | — | 0.5001 (0.5165 / 0.4846) |
| `out/songiam` (`final_guitar.json`) | `0.000000` | 1,868 | — | 0.4984 (0.3676 / 0.7741) |

## Q1：Basic Pitch 消融

### 各策略 Note F1

| 策略 | Neo | Neo 30–90 s | Ringing | Sing Alive | Song I am | Pooled F1 (P / R / n) |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| MuScriptor only | **0.6815** | **0.7111** | **0.8117** | **0.4991** | **0.4432** | **0.6230** (0.5712 / 0.6851 / 18,301) |
| MuScriptor ∪ BP (`Consensus` 原始) | 0.5563 | 0.5734 | 0.7122 | 0.4173 | 0.3773 | 0.5274 (0.4173 / 0.7162 / 26,187) |
| MuScriptor ∩ BP（僅留共識） | 0.3022 | 0.2719 | 0.3538 | 0.2072 | 0.3206 | 0.2924 (0.6185 / 0.1915 / 4,724) |
| Basic Pitch only | 0.2133 | 0.1827 | 0.3202 | 0.1427 | 0.2765 | 0.2346 (0.2592 / 0.2142 / 12,610) |

### 分組正確率（合併四首）

| 分組 | Union 配對正確率 (TP / n) | MuScriptor 獨立配對正確率 (TP / n) | 備註 |
| --- | --- | --- | --- |
| 兩模型一致 (Agreed) | 0.5997 (2,833 / 4,724) | 0.6181 (2,920 / 4,724) | Sing Alive 反而低於單獨（0.4516 vs 0.5351） |
| 僅 MuScriptor (Primary-only) | 0.5478 (7,437 / 13,577) | 0.5549 (7,534 / 13,577) | 差距僅 +6.3 pp，對齊訊號極弱 |
| 僅 Basic Pitch (BP-only) | **0.0836** (659 / 7,886) | — | 幾乎全為雜訊，納入聯集直接拉低 F1 `-0.0956` |

### ROC AUC 與信心分箱（Pooled）

- MuScriptor 音符上：`bp_conf_or_0` 與 `consensus_conf` **AUC = 0.5219**（Neo `0.5073`、Ringing `0.5695`、Sing Alive `0.4561`、Song I am `0.5781`）；加入 ±1 半音投票 `votes + BP` **AUC = 0.5895**。
- 原始 `union` 上：`consensus_conf` AUC = `0.7156`（完全來自 7,886 顆 BP-only 音符落在 `<0.3`，正確率僅 `8.36%`）。

| 分數來源 | `<0.3` | `0.3–0.5` | `0.5–0.75` | `0.75–0.9` | `≥0.9` |
| --- | --- | --- | --- | --- | --- |
| `union consensus_conf` | 0.0836 (7,886) | — (0) | 0.5478 (13,577) | 0.6299 (3,242) | 0.5337 (1,482) |
| `prim bp_conf_or_0` | 0.5559 (13,781) | 0.6442 (3,038) | 0.5688 (1,461) | 0.2381 (21) | — (0) |
| `prim votes+BP` | — (0) | 0.3933 (4,404) | 0.6318 (12,632) | 0.5868 (1,261) | 0.2500 (4) |

### Best-Drop F1 曲線（Pooled）

| 門檻 `t` | `0.00` | `0.25` | `0.30` | `0.35` | `0.50` | `0.60` | `0.75` | 最佳點 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `union consensus` | 0.5274 | 0.6225 | **0.6230** | 0.6230 | 0.6230 | 0.6230 | 0.2924 | `t=0.30`（等價丟光 BP-only） |
| `prim bp_conf_or_0` | **0.6230** | 0.2921 | 0.2826 | 0.2519 | 0.0999 | 0.0270 | 0.0007 | 無任何門檻可提升 F1 |
| `prim votes+BP` | **0.6230** | 0.6230 | 0.6230 | 0.6070 | 0.5984 | 0.2632 | 0.0897 | 無任何門檻可提升 F1 |

## Q2：Dettato 獨立表現

### Note F1 與自身 ROC AUC

| 變體 | Neo | Neo 30–90 s | Ringing | Sing Alive | Song I am | Pooled F1 (P / R / n) | Pooled AUC |
| --- | ---: | ---: | ---: | ---: | ---: | --- | ---: |
| MuScriptor raw（對照） | **0.6815** | **0.7111** | **0.8117** | **0.4991** | **0.4432** | **0.6230** (0.5712 / 0.6851 / 18,301) | 0.5000 |
| Dettato guitar (`transcriber`) | 0.5121 | 0.5685 | 0.6178 | 0.3581 | 0.4260 | 0.4863 (0.3743 / **0.6942** / 28,302) | 0.6263 |
| Dettato guitar (`+ evidence`) | 0.5135 | 0.5628 | 0.6166 | 0.3462 | 0.4352 | 0.4844 (0.3827 / 0.6600 / 26,319) | **0.6478** |
| Dettato full mix (`transcriber`) | 0.3517 | 0.3378 | 0.3562 | 0.2519 | 0.2882 | 0.3158 (0.2188 / 0.5670 / 39,540) | 0.4979 |
| Dettato full mix (`+ evidence`) | 0.3541 | 0.3249 | 0.3631 | 0.2479 | 0.2953 | 0.3186 (0.2254 / 0.5436 / 36,813) | 0.5035 |

- Dettato 單獨在吉他 stem 召回率略高於 MuScriptor（`0.6942` vs `0.6851`），但多吐出約 1 萬顆誤報導致精確率偏低（`0.3743`），因此整體 F1 低於 MuScriptor（`0.4863` vs `0.6230`）；仍大幅勝過 Basic Pitch（`0.2346`）。
- Full mix 未分軌下非吉他音符塞滿輸出，精確率掉到 `0.2188`，且 `conf` 對吉他參考完全失去區分力（AUC `0.4979`）。

### Dettato 自身 `conf` 分箱與 Best-Drop（Guitar Stem）

| 變體 | `<0.3` | `0.3–0.5` | `0.5–0.75` | `0.75–0.9` | `≥0.9` | Best-Drop 最佳 F1 |
| --- | --- | --- | --- | --- | --- | --- |
| `guitar_transcriber` | 0.2098 (1,325) | 0.2654 (7,646) | 0.3583 (9,518) | 0.4938 (9,342) | 0.5584 (471) | **0.5204** @ `t=0.55` (+0.0341; P 0.4849 / R 0.5615) |
| `guitar_evidence` | — (0) | 0.1911 (1,957) | 0.2753 (9,609) | 0.4230 (7,718) | 0.5383 (7,035) | **0.4961** @ `t=0.65` (+0.0117; P 0.4420 / R 0.5655) |

- `guitar_transcriber` F1 曲線：`t=0.00` `0.4863` → `0.30` `0.4891` → `0.40` `0.5091` → `0.50` `0.5198` → **`0.55` `0.5204`** → `0.60` `0.5152` → `0.70` `0.4814` → `0.80` `0.3509`。

## Q3：Dettato 取代 Basic Pitch 作為第二意見

### 各策略 Note F1（主方案：`guitar_transcriber`，附變體對照）

| 第二模型 | 策略 | Neo | Neo 30–90 s | Ringing | Sing Alive | Song I am | Pooled F1 (P / R / n) |
| --- | --- | ---: | ---: | ---: | ---: | ---: | --- |
| — | MuScriptor only | 0.6815 | 0.7111 | 0.8117 | 0.4991 | 0.4432 | 0.6230 (0.5712 / 0.6851 / 18,301) |
| `guitar_transcriber` | MuScriptor ∪ Dettato | 0.5319 | 0.5740 | 0.6499 | 0.3813 | 0.3780 | 0.4972 (0.3663 / 0.7739 / 32,240) |
| `guitar_transcriber` | **MuScriptor ∩ Dettato** | 0.6710 | **0.7136** | 0.7738 | 0.4751 | **0.5245** | 0.6208 (0.6402 / 0.6026 / 14,363) |
| `guitar_evidence` | MuScriptor ∩ Dettato | 0.6544 | 0.6860 | 0.7570 | 0.4668 | 0.5241 | 0.6096 (0.6441 / 0.5786 / 13,707) |
| `mix_transcriber` | MuScriptor ∩ Dettato | 0.5974 | 0.5737 | 0.6465 | 0.3996 | 0.5069 | 0.5389 (0.6325 / 0.4694 / 11,325) |
| `guitar_transcriber` | **Drop `votes+sec < 0.35`** | **0.6854** | **0.7210** | 0.8079 | 0.4934 | **0.5063** | **0.6360** (0.6185 / 0.6546 / 16,151) |

### MuScriptor 音符：確認 vs 未確認正確率（MuScriptor 獨立配對）

| 第二模型 | Neo（確認 / 未確認） | Ringing | Sing Alive | Song I am | Pooled 確認 vs 未確認（差值） | 僅第二模型正確率 (Union) |
| --- | --- | --- | --- | --- | --- | --- |
| Basic Pitch（Q1 對照） | 0.633 / 0.604 | 0.920 / 0.835 | 0.452 / 0.535 | 0.461 / 0.269 | 0.6181 (4,724) vs 0.5549 (13,577) (+6.3 pp) | 0.0836 (7,886) |
| **`guitar_transcriber`** | **0.656 / 0.391** | **0.924 / 0.588** | **0.526 / 0.410** | **0.421 / 0.097** | **0.6402 (14,363) vs 0.3197 (3,938) (+32.0 pp)** | 0.1312 (13,939) |
| `guitar_evidence` | 0.656 / 0.443 | 0.926 / 0.629 | 0.532 / 0.411 | 0.428 / 0.111 | 0.6440 (13,707) vs 0.3542 (4,594) (+29.0 pp) | 0.1316 (12,612) |
| `mix_transcriber` | 0.672 / 0.506 | 0.928 / 0.755 | 0.504 / 0.521 | 0.432 / 0.152 | 0.6323 (11,325) vs 0.4720 (6,976) (+16.0 pp) | 0.0758 (28,215) |

- `guitar_transcriber` 在**四首歌皆一致拉開顯著差距**（+11.6 至 +33.6 pp），且涵蓋 78.5% 的 MuScriptor 音符；未確認的 3,938 顆僅 31.97% 正確。
- Dettato-only 音符僅 13.12% 正確，與 Basic Pitch 相同：**不可把第二模型獨有音符加入聯集**。

### ROC AUC 與信心分箱（`guitar_transcriber` 於 MuScriptor 音符）

組合分數定義：`votes + dettato = (votes / 3) * (0.5 + 0.5 * dettato_conf)`（未匹配時 `dettato_conf = 0`）。

| 信心訊號 | Neo | Ringing | Sing Alive | Song I am | Pooled AUC |
| --- | ---: | ---: | ---: | ---: | ---: |
| `bp_conf_or_0`（Q1 對照） | 0.5073 | 0.5695 | 0.4561 | 0.5781 | 0.5219 |
| `votes + BP`（Q1 對照） | 0.5930 | 0.6932 | 0.4624 | 0.6719 | 0.5895 |
| `dettato_conf_or_0` (`guitar_transcriber`) | 0.6598 | 0.7415 | **0.5279** | 0.6703 | **0.6293** (+0.1074) |
| **`votes + dettato`** (`guitar_transcriber`) | **0.6866** | **0.7760** | 0.5098 | **0.6977** | **0.6429** (+0.0534) |
| `votes + dettato` (`guitar_evidence`) | 0.6841 | 0.7593 | 0.5036 | 0.6945 | 0.6428 |
| `votes + dettato` (`mix_transcriber`) | 0.6794 | 0.7449 | 0.4497 | 0.7028 | 0.6128 |

| `guitar_transcriber` 分箱（MuScriptor 音符） | `<0.3` | `0.3–0.5` | `0.5–0.75` | `0.75–0.9` | `≥0.9` |
| --- | --- | --- | --- | --- | --- |
| `dettato_conf_or_0` | 0.3383 (4,295) | 0.6148 (2,762) | 0.6286 (4,717) | 0.6657 (6,163) | 0.6456 (364) |
| **`votes + dettato`** | — (0) | **0.2929 (2,909)** | 0.5587 (5,860) | 0.6503 (5,525) | **0.6826 (4,007)** |

### Best-Drop F1 曲線（Pooled，`guitar_transcriber`）

| 門檻 `t` | `0.00` | `0.25` | `0.30` | `0.35` | `0.40` | `0.50` | `0.60` | `0.70` | `0.80` | 最佳點 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `prim dettato_conf_or_0` | **0.6230** | 0.6208 | 0.6151 | 0.6006 | 0.5849 | 0.5524 | 0.5117 | 0.4521 | 0.3102 | `t=0.00`（`t=0.25` 僅 -0.0022） |
| **`prim votes+dettato`** | 0.6230 | 0.6230 | 0.6230 | **0.6360** | **0.6360** | 0.6267 | 0.5895 | 0.5428 | 0.4740 | **`t=0.35` (+0.0130 F1)** |
| `prim votes+evidence` | 0.6230 | 0.6230 | 0.6230 | **0.6341** | 0.6341 | 0.6321 | 0.5915 | 0.5663 | 0.5362 | `t=0.35` (+0.0111 F1) |
| `prim votes+mix` | 0.6230 | 0.6230 | 0.6230 | **0.6270** | 0.6270 | 0.6145 | 0.5002 | 0.4133 | 0.2852 | `t=0.35` (+0.0040 F1) |

- `votes + dettato < 0.35` 等價於「±1 半音投票 `<3` **且** Dettato 未確認」，共丟棄 `2,150` 顆音符（正確率僅 `21.6%`），合併 F1 從 `0.6230` 升至 **`0.6360`（+0.0130）**：Neo `+0.0039`（30–90 s `+0.0100`）、Song I am `+0.0631`、Ringing `-0.0038`、Sing Alive `-0.0057`。

## Q4：推論成本與 ONNX Runtime 可行性

### 實測時間、VRAM 與權重大小

- GPU 硬體：RTX 4070 12 GB（`batch=2`, `buf_device="cpu"`, bfloat16 autocast）；CPU：Intel 20 邏輯執行緒（PyTorch 預設 `14` threads）。
- 權重（`kobimusic/dettato` safetensors）：`transcriber` **`58.4 MiB` (`61.2 MB`)**，`evidence` `18.8 MiB` (`19.7 MB`)，合計 `77.2 MiB` (`81.0 MB`)。

| 測試項目 | 音訊長度 (s) | Transcriber (s) | Evidence (s) | 合計推論 (s) | RTF | Peak VRAM Alloc / Res (MB) |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| GPU `neo` guitar | 310.44 | 26.02 | 3.27 | 29.28 | 0.094 | 1,328 / 1,596 |
| GPU `ringing` guitar | 334.89 | 28.05 | 4.01 | 32.06 | 0.096 | 1,331 / 1,610 |
| GPU `singalive` guitar | 314.93 | 25.98 | 3.73 | 29.71 | 0.094 | 1,329 / 1,610 |
| GPU `songiam` guitar | 241.56 | 20.16 | 2.09 | 22.24 | 0.092 | 1,321 / 1,590 |
| GPU 四首 mix（範圍） | 241.6–334.9 | 18.63–27.88 | 1.54–2.90 | 20.17–30.78 | 0.084–0.092 | 1,321–1,331 / 1,590–1,610 |
| **CPU `songiam` guitar（全曲）** | **241.56** | **407.56** | **2.05** | **409.61** | **1.696** | — |

- GPU 僅跑 `transcriber` 約 **20–28 秒/首**、VRAM 峰值僅 **~1.6 GB**（遠低於 5 GB 上限）；但純 CPU 預設 2 s hop 跑四分鐘曲需 **6.8 分鐘**（若採 `fpp-ableton/dettato-onnx` 建議的 4 s hop 可減半至約 3.4 分鐘，仍偏慢）。

### `fpp-ableton/dettato-onnx` 與 `AGENTS.md` 規則適配性（書面評估）

- **規則定位**：`AGENTS.md` 規定「`audio.cpp` first；若鎖定的 `audio.cpp` 無法重現該模型，改用 ONNX Runtime；權重不打包，首次啟動由 HF 下載」。目前 `native/audiocpp/build.ps1:18` 鎖定 `audio.cpp@04a37f2e`，僅內建 BS-RoFormer、HTDemucs、MuScriptor，不含 Dettato 的 `LaneNet`（`AxialAttn` + `LaneGRU` + `PitchMix` + 諧波對數頻率前端），因此直接適用 **ONNX Runtime fallback**（除非自行移植 LaneNet 至 ggml）。
- **介面契合度**：`fpp-ableton/dettato-onnx` 的 `transcriber.onnx`（`81.9 MB` fp32，前端已內嵌圖中）為**單輸入** `audio f32 [1, 128000]`（8 s @ 16 kHz）、**單輸出** `maps f32 [1, 6, 400, 88]`（與 PyTorch 最大誤差 `1.5e-6`），完全符合既有 `internal/infer/onnx_windows_amd64.go:95` 的 `Session.Run`（單輸入、多輸出、支援 CPU 與 DirectML），**免改 C wrapper**，僅需在 Go 實作 8 s 視窗 Hann 重疊平均與峰值解碼。
- **Evidence 模型建議跳過**：`evidence.onnx`（`20.0 MB`）需要額外的 `transcriber-taps.onnx`（3 輸出）與 8 輸入動態維度（須擴充 C wrapper），且 Q3 實測顯示加入 `evidence` 反而微降確認率差距與交集 F1，無導入價值。
- **安裝包限制**：權重首次啟動才下載，不影響 CPU `<100 MB` / GPU `<300 MB` 打包上限。

## 結論

1. **Basic Pitch 應退役**：其吉他單獨 F1 僅 `0.2346`、與 MuScriptor 共識 AUC 僅 `0.5219`（毫無區分力），BP-only 音符正確率僅 `8.36%`，無任何門檻能提升 F1。
2. **Dettato (`guitar_transcriber`) 是有效第二意見**：雖單獨 F1（`0.4863`）不如 MuScriptor（`0.6230`），但確認 vs 未確認正確率差距達 **+32.0 pp**（`64.0%` vs `32.0%`），將 MuScriptor 信心 AUC 從 `0.5219` 提升至 `0.6293`（搭 ±1 半音投票達 **`0.6429`**），且丟棄「`<3` 票且未確認」音符可把合併 F1 實質拉升 **`0.6230 → 0.6360` (+0.0130)**；不需跑 `evidence` 也不應對 full mix 跑。
3. **導入成本可控但須注意 CPU**：GPU 單曲約 `25 s` / `1.6 GB` VRAM，且 `transcriber.onnx` (`81.9 MB`) 可直接套用既有 ONNX Runtime 呼叫介面；唯 CPU 全曲需 `~6.8 min`（4 s hop 約 `3.4 min`），CPU 路徑需設為選用或調大 hop。

## 未驗證項目

- 未實測 `fpp-ableton/dettato-onnx` 的 `transcriber.onnx` 於本機 ONNX Runtime（CPU / DirectML）的速度與 4 s hop 對 Q3 AUC / F1 的精度影響。
- 未將 Dettato 接回完整 Go 後處理管線（`beat-snap`、去重與吉他指板分軌後的 `final_guitar.json`）重測端到端分數。
- 未測試吉他以外樂器（貝斯、鋼琴、人聲）或 Dettato `grouper` 多軌分群。
