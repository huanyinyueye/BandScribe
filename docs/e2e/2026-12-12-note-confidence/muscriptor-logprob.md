# Track A：MuScriptor 自身 token 機率作為逐音符信心度評估

## 結論（3 行）
1. MuScriptor medium（greedy）輸出極度過度自信：95.0% 音符的 `p_pitch >= 0.9`（中位數 `0.99997`），四首合併 ROC AUC 僅 `0.559`（`logit_margin_pitch` `0.561`），雖高於現行 `final_guitar` 信心度（`0.509`），但仍屬弱訊號且在 `neo 30–90 s` 反轉為 `0.403`。
2. 單靠 token 機率做門檻裁切對 F1 幾乎沒有幫助：四首合併單次推論 best-drop 僅 `0.5638 -> 0.5644`（`+0.0006`）；掛回 `final_guitar` 亦僅 `+0.0001`，反觀現行移調投票 `pitch-votes:3` 在 `neo`/`ringing`/`songiam` 的 AUC 達 `0.608 / 0.669 / 0.613`。
3. 不建議單獨為 greedy token 機率修補 `audio.cpp` 以取代或過濾音符；若仍要補齊 `Confidence` 欄位，建議同時保留未飽和的 `logit_margin` 供後續多特徵校準，而非直接拿 `p_pitch` 當信心分數。

## 執行環境與指令
- Python 環境：`D:\Music\BandScribe\.cache\eval-muscriptor\venv`（`uv` 建立，`UV_CACHE_DIR`、`PIP_CACHE_DIR` 皆在 `.cache\eval-muscriptor\`，安裝 `muscriptor==0.4.0` 與 CUDA `cu128` PyTorch）。
- 推論設定：`MuScriptor/muscriptor-medium`（HF 本機快取）、`temperature=0`、`beam_size=1`（greedy）、`instrument_groups=["guitar"]`（MIDI programs 24/26/29）、onset/offset 統一減 `0.03 s`（對齊 `internal/audiocpp/muscriptor_windows.go:135-136`）。
- GPU 資源：RTX 4070 12 GB，峰值 VRAM `1.71 GB`（`1703–1709 MB`），單曲耗時 `114–207 s`。
- 實際執行指令（長輸出皆重導至 `.cache/eval-muscriptor/`）：
  - `D:\Music\BandScribe\.cache\eval-muscriptor\venv\Scripts\python.exe tools/benchmarks/muscriptor_logprob.py > .cache/eval-muscriptor/run.log 2>&1`
  - `D:\Music\BandScribe\.cache\eval-muscriptor\venv\Scripts\python.exe tools/benchmarks/muscriptor_logprob.py --score-only > .cache/eval-muscriptor/score.log 2>&1`

## 1. 原始實作與 `audio.cpp` 稽核

### 原始 `muscriptor==0.4.0`（`.cache/eval-muscriptor/venv/Lib/site-packages/muscriptor/`）
- **Tokenizer（1,393 有效 token，`card=1395`，`>=1393` 遮罩為 `-inf`）**：`tokenizer/notes.py:115-139`、`tokenizer/mt3.py:50-52`、`tokenizer/mt3.py:123-125`。範圍為 `PAD(0)/EOS(1)/UNK(2)`、`shift 0..1000`（`3..1003`，每格 10 ms）、`pitch 0..127`（`1004..1131`）、`velocity 0..1`（`1132..1133`，`1`=onset、`0`=offset）、`tie(1134)`、`program 0..129`（`1135..1264`）、`drum 0..127`（`1265..1392`）。
- **音符解碼**：`events.py:20-25`（`NoteStartEvent`）、`events.py:96-232`（`OpenNoteTracker`）、`events.py:234-294`（`decode_model_tokens`）。每 5 秒切塊；塊首強制輸入 tie prologue `(program, pitch)* tie`；解碼過程以 sticky `shift`/`program`/`velocity` 狀態累積，遇到 `pitch` 且 `velocity > 0` 開啟音符（同時發聲的和弦音共用前一個 `shift`）。`NoteStartEvent` 沒有任何分數欄位。
- **生成迴圈與外部介面**：`models/lm.py:195-230`（`_compute_logits`）、`models/lm.py:232-254`（`_sample_next_token`，greedy 於 `L253` 直接 `torch.argmax` 並丟棄 logits）、`models/lm.py:261-532`（`generate`，僅 `beam_size > 1` 在 `L446` 內部算 `log_softmax`）。`transcription_model.py`、`main.py`、`server.py` 皆未暴露 scores 或 logprobs。

### 本專案 `audio.cpp` 與 Go 端對照
- `.cache/audiocpp-src/include/engine/models/muscriptor/types.h:21`（`MuScriptorGeneratedChunk`）、`types.h:36`（`MuScriptorNoteStart`）：僅存 `tokens` 與音符欄位，無分數。
- `.cache/audiocpp-src/src/models/muscriptor/decoder.cpp:98`（`fill_masked_logits`）、`decoder.cpp:135`（`log_softmax_in_place`）、`decoder.cpp:1496-1501`（`choose_token` greedy argmax）、`decoder.cpp:1671-1711`（greedy 迴圈於 `L1693` 遮罩 `row_scores`、`L1695` 選 token、`L1701` `tokens.push_back`）。
- `.cache/audiocpp-src/src/models/muscriptor/tokenizer.cpp:307-439`（`decode_chunks`）、`tokenizer.cpp:441-454`（`muscriptor_event_to_json`）；`session.cpp:225`、`session.cpp:334-343` 由串流與批次共用。
- `internal/audiocpp/muscriptor_windows.go:37-62`（`muscriptorGroups`）、`L135-136`（`-0.03 s`）、`L139`（硬寫 `Confidence: 1`）；`internal/pipeline/transcribe_windows.go:257-317`（±1 半音 3 票投票 `VotePitchRuns(min_votes=2, tol=0.04)` + `DropRootOctaves(tol=0.035)`）。

## 2. 基線對齊與 Sanity Check

### 已知基準重現（`out/neo-split/notes/final_guitar.json` vs `out/reference/neo.json`，offset `0.172125 s`）
- **30–90 s Note F1**：`0.7647`（`P=0.7456, R=0.7848, n=802`，已知基準 `≈ 0.764`）。
- **全曲 Note F1**：`0.6807`（`P=0.6199, R=0.7547, n=4312`，已知基準 `≈ 0.684`）。
- 另於 `neo` 驗證 pitch 分組匹配與未分組 `mir_eval.transcription.match_notes` 完全一致（兩者皆 `TP=2,685`）。

### PyTorch 單次推論 vs 磁碟上 `raw_muscriptor_medium_guitar.json`（20 ms 同音高）
磁碟上 `raw_muscriptor_medium_guitar.json` 已經過 3 次移調投票（`min_votes=2`）與 `DropRootOctaves`，因此音符數較少；本腳本單次 0-shift 推論與其 3 票子集幾乎 100% 重合且時間中位差為 `0.0 ms`：

| 歌曲 | Offset (s) | Ref 音符 | PyTorch 單次 | `raw` 音符 | `raw` 命中率 (20 ms) | `votes=3` 命中率 | 單次落入投票前/去八度前 | 中位時間差 |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| `neo` | `0.172125` | 3,542 | 5,380 | 4,464 | 90.2% | 100.0% (3,305) | 87.7% | 0.0 ms |
| `ringing` | `0.000` | 5,164 | 5,892 | 4,640 | 93.5% | 100.0% (3,531) | 89.8% | 0.0 ms |
| `singalive` | `0.115` | 4,686 | 5,447 | 4,503 | 96.7% | 100.0% (3,802/3,803) | 96.4% | 0.0 ms |
| `songiam` | `0.000` | 1,868 | 5,527 | 4,694 | 93.7% | 100.0% (3,041) | 89.1% | 0.0 ms |

註：`songiam` 的 Guitar Pro 參考檔僅含單軌 `Gt-1`（雙吉他只標了一把），故單次推論 Precision 偏低（`0.264`）屬參考標註差異。

## 3. Note F1 與各信心特徵 ROC AUC

### 全曲與 `neo 30–90 s` Note F1
| 歌曲 | 單次推論 P / R / F1 | `final_guitar` P / R / F1 |
|---|---:|---:|
| `neo`（全曲） | `0.499 / 0.758 / 0.602` | `0.611 / 0.743 / 0.671` |
| `neo`（30–90 s） | `0.572 / 0.719 / 0.637` | `0.682 / 0.740 / 0.710` |
| `ringing` | `0.702 / 0.801 / 0.748` | `0.861 / 0.764 / 0.809` |
| `singalive` | `0.421 / 0.489 / 0.452` | `0.517 / 0.485 / 0.500` |
| `songiam` | `0.264 / 0.782 / 0.395` | `0.368 / 0.774 / 0.498` |
| **四首合併（Micro）** | **`0.475 / 0.693 / 0.564`** | **`0.598 / 0.675 / 0.634`** |

### ROC AUC 對比（逐曲與四首合併）
| 特徵 / 基線 | `neo` | `neo 30–90 s` | `ringing` | `singalive` | `songiam` | **合併 (Pooled)** |
|---|---:|---:|---:|---:|---:|---:|
| `p_pitch` | 0.519 | **0.403** | 0.572 | 0.586 | 0.593 | **0.559** |
| `logit_margin_pitch` | 0.522 | — | 0.571 | 0.589 | 0.594 | **0.561** |
| `margin_pitch` (`p1-p2`) | 0.520 | — | 0.571 | 0.587 | 0.594 | 0.560 |
| `neg_entropy_pitch` | 0.518 | — | 0.573 | 0.585 | 0.592 | 0.559 |
| `p_geomean` | 0.522 | 0.540 | 0.539 | 0.525 | 0.484 | 0.497 |
| `p_min` | 0.515 | 0.535 | 0.533 | 0.523 | 0.507 | 0.506 |
| `p_shift` | 0.511 | — | 0.525 | 0.523 | 0.506 | 0.501 |
| `p_program` | 0.479 | — | 0.509 | 0.488 | 0.645 | 0.569* |
| `p_velocity` | 0.573 | — | 0.546 | 0.586 | 0.567 | 0.537 |
| `BP agrees`（單次推論上） | 0.528 | — | 0.569 | 0.487 | 0.587 | 0.540 |
| `final_guitar` 現行 `conf` | 0.507 | 0.496 | 0.568 | 0.450 | 0.557 | 0.509 |
| `final_guitar` `BP agrees` | 0.512 | — | 0.566 | 0.459 | 0.553 | 0.512 |
| `final_guitar` `pitch-votes:3` | **0.608** | — | **0.669** | 0.501 | **0.613** | 0.567† |
| `final_guitar` 掛上 `p_pitch`† | 0.524 | — | 0.642 | 0.620 | 0.573 | 0.565† |

註：`*` `p_program` 合併值完全被單軌標註的 `songiam`（`0.645`）拉高，其餘三首皆在 `0.479–0.509`。`†` 為 `final_guitar` 中成功配對回單次推論的子集（`N=16,114 / 17,223`）。

### 為何 `neo 30–90 s` 的 `p_pitch` AUC 反轉成 `0.403`？
在 `neo 30–90 s`（`n=958, TP=548, acc=57.2%`），假陽性的 `logit_margin_pitch` 四分位 `[9.61, 12.12, 13.73]` 反而高於真陽性 `[8.68, 11.14, 12.88]`：
- **八度幻覺（`in_dropped_octave`，`n=135`）**：正確率僅 `3.0%`，但 `p_pitch` 中位數高達 `0.999994`（`logit_margin=12.78`）。
- **1 票雜訊（`not_in_raw_nor_dropped`，`n=133`）**：正確率 `27.1%`，`logit_margin` 中位數 `12.12`。
- **3 票穩定音符（`in_raw_votes3`，`n=565`）**：正確率 `80.7%`，`logit_margin` 中位數反而較低（`11.27`）。
- 即使排除所有被 `DropRootOctaves` 濾掉的八度音，`neo 30–90 s` 的 `p_pitch` AUC 仍僅 `0.431`（僅看 `raw` 子集為 `0.466`）。根因是自回歸語言模型先驗會在強力五和弦／連奏時對慣性延伸音（特別是根音八度與和弦內音）給出極高 logit。

## 4. 信心分箱正確率與 Best-Drop F1 曲線

### 合併分箱正確率（Count / Correctness Rate）
`p_pitch` 分位數 `[1%, 5%, 10%, 25%, 50%, 75%]` 為 `[0.558, 0.902, 0.985, 0.9995, 0.99997, 0.999995]`；`logit_margin_pitch` 對應分位數為 `[0.46, 2.48, 4.48, 7.99, 11.01, 13.07]`。

| 分箱區間 | 單次 `p_pitch` (`N=22,246`) | 單次 `p_geomean` (`N=22,246`) | 單次 `p_min` (`N=22,246`) | `final_guitar` 現行 `conf` (`N=17,223`) |
|---|---:|---:|---:|---:|
| `< 0.3` | 11 (`0.091`) | 16 (`0.125`) | 1,004 (`0.446`) | 0 (`—`) |
| `0.3–0.5` | 100 (`0.240`) | 173 (`0.393`) | 1,533 (`0.423`) | 12,510 (`0.590`) |
| `0.5–0.75` | 483 (`0.313`) | 1,692 (`0.433`) | 9,552 (`0.489`) | 0 (`—`) |
| `0.75–0.9` | 510 (`0.298`) | 9,169 (`0.494`) | 6,705 (`0.461`) | 3,228 (`0.643`) |
| `>= 0.9` | **21,142 (`0.485`)** | 11,196 (`0.468`) | 3,452 (`0.495`) | 1,485 (`0.566`) |

### Best-Drop 檢查與合併 F1 曲線

| 評測對象 / 特徵 | Baseline F1 | 最佳門檻 | Best F1 | ΔF1 | 備註 |
|---|---:|---:|---:|---:|---|
| 單次 `p_pitch`（合併） | 0.5638 | `>= 0.54` | 0.5644 | **+0.0006** | 僅刪 186 / 22,246 音 |
| 單次 `p_geomean` / `p_min` | 0.5638 | `0.22` / `0.02` | 0.5640 | **+0.0002** | 僅刪 10–11 音 |
| 單次 `logit_margin_pitch`（合併） | 0.5638 | `>= 0.0` | 0.5638 | **+0.0000** | `neo`/`ringing` 皆 `+0.0000`，`singalive` `+0.0025`，`songiam` `+0.0310`（因單軌標註） |
| `final_guitar` 現行 `conf` | 0.6337 | `>= 0.0` | 0.6337 | **+0.0000** | `>= 0.5` 時 F1 崩落至 `0.292` |
| `final_guitar` 掛上 `p_pitch` / `logit_margin` | 0.6337 | `>= 0.30` / `0.0` | 0.6338 / 0.6337 | **+0.0001 / +0.0000** | 無法拉高現有流程 F1 |

**合併 F1 曲線（單次推論 `p_pitch` 與 `logit_margin_pitch`）**：

| `p_pitch >=` | 保留音符 | P | R | F1 | │ | `logit_margin >=` | 保留音符 | P | R | F1 |
|---:|---:|---:|---:|---:|---|---:|---:|---:|---:|---:|
| `0.00` | 22,246 | 0.475 | 0.693 | 0.5638 | │ | `0.0` | 22,246 | 0.475 | 0.693 | 0.5638 |
| `0.30` | 22,235 | 0.476 | 0.693 | 0.5639 | │ | `2.0` | 21,351 | 0.483 | 0.676 | 0.5634 |
| `0.50` | 22,135 | 0.477 | 0.691 | 0.5642 | │ | `4.0` | 20,317 | 0.490 | 0.652 | 0.5595 |
| `0.75` | 21,652 | 0.480 | 0.682 | 0.5636 | │ | `6.0` | 18,874 | 0.500 | 0.618 | 0.5529 |
| `0.90` | 21,142 | 0.485 | 0.672 | 0.5635 | │ | `8.0` | 16,670 | 0.513 | 0.560 | 0.5351 |
| `0.95` | 20,761 | 0.488 | 0.664 | 0.5622 | │ | `10.0` | 13,381 | 0.522 | 0.458 | 0.4881 |

## 5. `audio.cpp` 改動規劃（僅設計方案，未實作）
若未來需要將 per-token 機率或 logit margin 併入多特徵信心校準，最小 patch 範圍如下（不影響推論數值與速度）：
1. **資料結構（`include/engine/models/muscriptor/types.h`）**：
   - 在 `MuScriptorGeneratedChunk`（`L21`）新增與 `tokens` 等長的 `std::vector<float> token_probs` 與 `std::vector<float> token_logit_margins`（對齊 forced prefix 時填 `1.0f` / `+inf`）。
   - 在 `MuScriptorNoteStart`（`L36`）新增 `float pitch_prob = 1.0f;`、`float pitch_logit_margin = 0.0f;`（可選 `float note_geomean = 1.0f;`）。
2. **解碼器（`src/models/muscriptor/decoder.cpp`）**：
   - 在 greedy 迴圈（`L1693–1701`）取得 `fill_masked_logits(row_scores, ...)` 後，對已遮罩的 1,393 維 `row_scores` 掃一遍取得 `max1`、`max2` 與 `logsumexp`，計算 `prob = exp(max1 - logsumexp)` 與 `logit_margin = max1 - max2`，同步 `push_back` 進 `out[row]`（`O(1393)` 幾乎零成本；beam 路徑於 `L1555–1567` 已有 `log_softmax` 結果可比照保存）。
3. **Tokenizer 與 JSON 輸出（`src/models/muscriptor/tokenizer.cpp`）**：
   - `MuScriptorTokenizer::decode_chunks`（`L307–439`）於發射 `MuScriptorNoteStart` 時帶入對應 pitch token 的 `pitch_prob`、`pitch_logit_margin`（以及若需 `geomean` 則記錄 sticky `shift`/`program`/`velocity` 機率）。
   - `muscriptor_event_to_json`（`L441–454`）在 `note_start` JSON 補上 `"confidence"` / `"logit_margin"` 欄位（`session.cpp:225,334-343` 自動受惠，不需另改）。
4. **Go 端接線（`internal/audiocpp/muscriptor_windows.go`）**：
   - 讀取 `note_start` 的新欄位取代 `L139` 硬寫的 `Confidence: 1`，並在移調投票聚合時一併彙總。

## 未驗證項目
- 未測試 `beam_size > 1` 或 temperature scaling（`T > 1`）是否能改善 `p_pitch` 排序（註：單調縮放不改變單一 token 的排序 AUC，僅 beam search 路徑分數可能不同）。
- 未測試移調 `±1` 半音的 PyTorch token 機率與 0-shift 機率取平均／最小值的組合效果。
- 未將 Track A 計畫套用到 `audio.cpp` 或重建 `audiocpp_cli`（依規範未動產品碼）。
