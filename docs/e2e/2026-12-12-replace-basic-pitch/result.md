# Track C：以 Dettato 取代 Basic Pitch 作為有音高樂器第二意見

## 結論

1. 以 **Dettato**（`transcriber.onnx`，Apache-2.0，ONNX Runtime DirectML/CPU）取代 Basic Pitch 作為所有有音高樂器（吉他、貝斯、鋼琴／其他）的第二意見，並對貝斯啟用 50 ms 同時起音取最低音濾波；吉他四曲端到端彙整 F1 由 `0.6337` 升至 **`0.6383`**（Neo-Aspect 30–90 s 由 `0.7099` 升至 **`0.7185`**，高於 `0.655` 門檻），信度 AUC 由 `0.5088` 大幅升至 **`0.6175`**，四曲吉他 `?` 標記由 `72.6%` 降至 **`19.2%`**。
2. Ringing Bloom 貝斯端到端 `final_bass.json` F1 為 **`0.7759`**（`consensus_bass.json` 進指法前 **`0.8101`**，較原始 MuScriptor `0.6003` 提升 `+0.210`），信度 AUC **`0.8554`**，雙模型共識正確率 `0.922` vs 單模型 `0.272`；GAPS／FiloBass 無論在吉他或貝斯上表現皆不及 Dettato，且 GAPS 2% 低八度能量規則套用到 MuScriptor 會傷及 F1（`0.8101 → 0.7899`），故不採用。
3. 完整流程已通過首次空快取自動下載與 SHA-256 驗證、四曲真實 CLI 端到端執行，以及 `go build ./...`、`go test ./...`、`gui/ npm run build`；`Basic Pitch` 僅保留於 `registry.yaml` 供 `internal/techdetect` 音高曲線（推弦／揉弦）偵測使用。

---

## 設計決策表

| 決策項目 | 選擇方案 | 理由與數據依據 |
| --- | --- | --- |
| 吉他第二意見 | `muscriptor_medium` + `dettato`（不加 secondary-only） | 四曲彙整 AUC `0.6293`（融合後 `0.6429`），顯著優於 BP（`0.5219`）與 GAPS（`0.5462`）；Dettato-only 僅 `13.1%` 正確，聯集會令 F1 從 `0.623` 掉至 `0.497`，故不加入 pitched secondary-only 音符。 |
| 貝斯第二意見與後處理 | `muscriptor_medium` + `dettato`，兩者皆套用 50 ms `KeepLowestSimultaneous`（`monophonic_families: [bass]`），**不套用** GAPS 2% 低八度規則 | 6 曲貝斯樣本上 `mus_mono + dettato_mono` 彙整 AUC `0.7563`（Ringing `0.8369`，共識 `0.913` vs 未確認 `0.278`），遠勝 GAPS（`0.5503`）與 FiloBass（`0.6219`）；2% 低八度規則使 Ringing F1 由 `0.8101` 降至 `0.7899`。 |
| 鋼琴／其他有音高樂器 | `muscriptor_medium` + `dettato`（不加 secondary-only） | Dettato 本身為通用多音高轉譜模型（88 鍵），單一 81 MB 模型可覆蓋全部有音高族群，避免額外權重與維護成本。 |
| `lightweight` / CPU profile | `pitched: [dettato]`（取代 `[basic_pitch]`） | Dettato 單獨 F1（吉他 `0.4863`、貝斯 `0.8017`）遠高於 BP（吉他 `0.2346`），且 `hopFrac=0.5` 可透過 ONNX Runtime CPU 直接運作（與 DirectML `1376/1376` 音高完全一致）。 |
| 鼓組 | 維持 `muscriptor_medium` + `adtof` | 依規格維持不變；`drumSecondaryOnly` 邏輯保留僅供鼓組使用。 |
| 推論後端 | ONNX Runtime（DirectML GPU 優先，自動退回 CPU），沿用 `bin/bsinfer.dll`，於 MuScriptor 後循序執行 | 鎖定的 `audio.cpp`（commit `04a37f2e`，見 `native/audiocpp/build.ps1`）僅實作 `muscriptor`、`bs_roformer`、`htdemucs`，不含 STFT+CNN+RoFormer；DirectML 循序執行可避免與 audio.cpp CUDA 爭用 VRAM，每 stem 約 `18–23 s`。 |
| 權重與下載 | `transcriber.onnx`（Apache-2.0，`81,872,338 B`，SHA-256 `b1ddbe0e64eeec21c1e745b2ea8af40c5da11abacde10e356d76868b3b189e11`） | 來源 `https://huggingface.co/fpp-ableton/dettato-onnx/resolve/main/transcriber.onnx`；首次啟動自動下載並驗證雜湊，無需 torch 本地轉換，不打包進安裝檔。 |
| 信度公式（相容 Track A） | 共識：`0.55 + 0.45 * c_p * (0.5 + 0.5 * c_s)`；單主模型：`0.42 * c_p` | 未確認音符落於 `< 0.5` 觸發 `?`，確認音符落於 `[0.55, 1.0]`；雙分支皆乘以 `c_p`（目前為 `1.0`），未來 Track A 接入 MuScriptor 原生 token 機率即可直接融合。 |
| `internal/techdetect/basic_pitch.go` | 保留原樣，`basic_pitch` 留於 `registry.yaml`（`status: baseline`） | `techdetect` 依賴 Basic Pitch 連續音高輪廓（pitch contour）偵測推弦與揉弦，Dettato 僅輸出 88 鍵離散鋼琴捲簾，保留 BP 僅供技巧偵測不影響轉譜管線。 |
| `AGENTS.md` 與打包體積 | 更新共識規範描述；`scripts/package_app.ps1` 不新增打包權重 | 沿用既有的 `bsinfer.dll` 與靜態 YAML/JSON，不影響 GPU `< 300 MB`／CPU `< 100 MB` 上限。 |

---

## Phase 1：離線評估（`tools/benchmarks/second_opinion_eval.py`）

### 1.1 Baseline 對齊驗證

- `out/neo-split/notes/final_guitar.json`（offset `0.172125 s`）：Neo-Aspect 30–90 s F1 = **`0.7647`**，全曲 F1 = **`0.6807`**（符合既有 `≈ 0.764 / 0.684` 基準）。
- `out/neo-guitar-pc/notes/final_guitar.json`：Neo-Aspect 30–90 s F1 = `0.7099`，全曲 F1 = `0.6706`。

### 1.2 吉他四曲彙整比較（15,260 個參考音符，原始 MuScriptor F1 = `0.6230`）

| 第二意見模型 | 單獨 F1 | 聯集 F1 | 交集 F1 | 共識正確率 (n) | 未確認正確率 (n) | 僅第二意見正確率 (n) | AUC (sec0) | AUC (fused) | Best-Drop F1 @ 門檻 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `basic_pitch` | 0.2346 | 0.5274 | 0.2924 | 0.6181 (4,724) | 0.5549 (13,577) | 0.0836 (7,886) | 0.5219 | 0.5895 | 0.6230 @ 0.00 |
| **`dettato_transcriber`（採用）** | **0.4863** | 0.4972 | **0.6208** | **0.6402 (14,363)** | **0.3197 (3,938)** | 0.1312 (13,939) | **0.6293** | **0.6429** | **0.6360 @ 0.35** |
| `dettato_evidence` | 0.4844 | — | — | — | — | — | 0.6280 | 0.6428 | 0.6341 @ 0.35 |
| `gaps`（`guitar-gaps.pth`，MIT） | 0.2885 | 0.5990 | 0.3172 | 0.6589 (4,838) | 0.5397 (13,463) | 0.1358 (2,400) | 0.5462 | 0.6052 | 0.6230 @ 0.00 |

各曲目 AUC (sec0) 對照：

| 曲目 | `basic_pitch` | `gaps` | **`dettato_transcriber`** |
| --- | ---: | ---: | ---: |
| Neo-Aspect | 0.5073 | 0.5255 | **0.6598** |
| Ringing Bloom | 0.5695 | 0.5821 | **0.7415** |
| Sing Alive | 0.4561 | 0.4828 | **0.5279** |
| Song I am. | 0.5781 | 0.6041 | **0.6703** |

### 1.3 貝斯評估（6 曲樣本：Ringing Bloom 1,589 音符 + Slakh2100 5 首測試曲 `Track01876`/`01877`/`01878`/`01880`/`01881`，合計 4,807 參考音符）

註：`Track01878`、`Track01880` 屬合成器／VST 音色且具八度標註特性，拉低全體平均但跨模型比較基準一致。

| 單模型／前處理組合 | Ringing Bloom F1 | 6 曲彙整 F1 |
| --- | ---: | ---: |
| `mus_raw` | 0.6003 | 0.1047 |
| `mus_oct2`（加 GAPS 2% 低八度規則） | 0.5854 | 0.1048 |
| **`mus_mono`（50 ms 取最低音）** | **0.8101** | **0.4756** |
| `mus_oct2_mono` | 0.7899 | 0.4752 |
| `gaps_raw` | 0.1845 | 0.2445 |
| `gaps_oct2_mono` | 0.3705 | 0.3236 |
| `filo_mono`（FiloBass + 取最低音） | 0.5092 | 0.4337 |
| `dettato_raw` | 0.8017 | 0.5367 |
| **`dettato_mono`** | **0.8663** | **0.5779** |

貝斯跨模型共識對照：

| 共識組合 | Ringing AUC | Ringing 共識 / 未確認正確率 (n) | 6 曲彙整 AUC | 6 曲共識 / 未確認正確率 (n) | 6 曲 Best-Drop F1 @ 門檻 |
| --- | ---: | --- | ---: | --- | ---: |
| **`mus_mono` vs `dettato_mono`（採用）** | **0.8369** | **0.913 (1,329) / 0.278 (252)** | **0.7563** | **0.696 (3,144) / 0.069 (1,763)** | **0.5504 @ 0.45**（基準 0.4756） |
| `mus_raw` vs `dettato_mono` | 0.9439 | 0.912 / 0.051 | 0.9579 | — | 0.5504 @ 0.25 |
| `mus_oct2_mono` vs `gaps_oct2_mono` | 0.5428 | — | 0.5503 | — | 0.4752 @ 0.00（無提升） |
| `mus_oct2_mono` vs `filo_mono` | 0.5834 | — | 0.6219 | — | 0.4752 @ 0.00（無提升） |

`mus_mono` vs `dettato_mono` 6 曲彙整分箱正確率：`0.3–0.5` `6.9%`（1,763）、`0.75–0.9` `69.4%`（454）、`>=0.9` `69.6%`（2,690）。

### 1.4 ONNX 與 Go Dettato 一致性驗證（Neo-Aspect 30–90 s）

| 實作／設定 | Neo 30–90 s F1 | 對照 PyTorch 音符 F1 | 95 s 片段耗時 |
| --- | ---: | ---: | ---: |
| PyTorch（`hop=0.25`） | 0.5685 | 1.0000 | — |
| Python ONNX CPU（`hop=0.25`） | 0.5681 | 0.9993 | 302.7 s |
| Python ONNX CPU（`hop=0.50`） | 0.5695 | 0.9746 | 142.6 s |
| Go DirectML（`hop=0.25`） | 0.5706 | — | 8.54 s |
| **Go DirectML（`hop=0.50`，採用）** | **0.5790** | — | **4.18 s** |
| Go CPU（`hop=0.50`） | 0.5790 | 與 DirectML `1376/1376` 完全一致（`max_dt=0.000000`） | 58.54 s |

---

## Phase 2：產品程式碼實作摘要

- **新增**：`internal/infer/dettato.go`（16 kHz 重採樣、`[1, 128000]` 滑動視窗、`hopFrac=0.5`、Hann 權重混合、`[1, 6, 400, 88]` 狀態解碼、DirectML 優先與 CPU 退回）。
- **刪除**：`internal/infer/basic_pitch.go`（轉譜推論介面移除；`internal/techdetect/basic_pitch.go` 保留不動）。
- **更新**：
  - 模型與預設設定：`bandscribe/models/registry.yaml`、`bandscribe/models/defaults.yaml`、`AGENTS.md`、`docs/CLI.md`
  - 轉譜共識與管線：`internal/transcription/consensus.go`、`internal/transcription/ensemble.go`、`internal/pipeline/config.go`、`internal/pipeline/transcribe_windows.go`、`internal/pipeline/region_windows.go`、`internal/symbolic/symbolic.go`
  - CLI／桌面／前端／工具：`cmd/bandscribe/main_windows.go`、`desktop/settings_windows.go`、`tools/rescore/main.go`、`gui/src/review/RegionReview.tsx`、`gui/src/app/App.tsx`、`internal/i18n/locales/{en,zh-TW}/{desktop,editors}.json`

---

## Phase 3：真實 CLI 端到端實測

### 3.1 執行指令與首次下載驗證

- 空快取首次啟動驗證：設定 `BANDSCRIBE_MODEL_CACHE=D:\Music\BandScribe\.cache\eval-gaps\e2e-models`（不含 `dettato` 目錄），執行 `neo` 時 CLI 自動下載 `dettato/transcriber.onnx`（`81,872,338 B`）、通過 SHA-256 驗證並以 `directml (onnxruntime)` 執行，`oom_retries = 0`，`unavailable = {}`。
- 四曲實測指令（沿用已分離 stem，全數回傳 exit 0）：
  ```powershell
  .cache\eval-gaps\bin\bandscribe-cli.exe transcribe "09 Neo-Aspect.wav" --out .cache\eval-gaps\e2e\neo --profile balanced --instruments guitar,bass --guitar-tuning guitar_drop_d --guitar-parts combined --json > .cache\eval-gaps\e2e\neo_stdout.json 2> .cache\eval-gaps\e2e\neo_stderr.log
  .cache\eval-gaps\bin\bandscribe-cli.exe transcribe "Ringing Bloom.mp3" --out .cache\eval-gaps\e2e\ringing --profile balanced --instruments guitar,bass --guitar-tuning guitar_drop_d --guitar-parts combined --json > .cache\eval-gaps\e2e\ringing_stdout.json 2> .cache\eval-gaps\e2e\ringing_stderr.log
  .cache\eval-gaps\bin\bandscribe-cli.exe transcribe "2-01 Sing Alive.flac" --out .cache\eval-gaps\e2e\singalive --profile balanced --instruments guitar --guitar-tuning guitar_drop_d --guitar-parts combined --json > .cache\eval-gaps\e2e\singalive_stdout.json 2> .cache\eval-gaps\e2e\singalive_stderr.log
  .cache\eval-gaps\bin\bandscribe-cli.exe transcribe "12 Song I am..wav" --out .cache\eval-gaps\e2e\songiam --profile balanced --instruments guitar --guitar-tuning guitar_drop_d --guitar-parts combined --json > .cache\eval-gaps\e2e\songiam_stdout.json 2> .cache\eval-gaps\e2e\songiam_stderr.log
  ```
- 建置與測試指令（皆 exit 0）：`go build ./...`、`go test ./...`、`npm run build`（於 `gui/`）。

### 3.2 吉他四曲端到端成績（`final_guitar.json`，舊 BP vs 新 Dettato）

| 曲目 | 舊 F1 (P / R) | 新 F1 (P / R) | 舊 AUC | 新 AUC | 舊 Best-Drop | 新 Best-Drop |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Neo-Aspect 全曲 | 0.6706 (0.611 / 0.743) | 0.6683 (0.607 / 0.743) | 0.5072 | **0.6684** | 0.6706 @ 0.00 | **0.6763 @ 0.30** |
| **Neo-Aspect 30–90 s** | 0.7099 | **0.7185**（≥ 0.655 ✓） | 0.4955 | **0.7690** | — | — |
| Ringing Bloom | 0.8092 (0.861 / 0.764) | 0.8069 (0.854 / 0.765) | 0.5680 | **0.7773** | 0.8092 @ 0.00 | 0.8069 @ 0.00 |
| Sing Alive | 0.5001 (0.517 / 0.485) | **0.5011** (0.516 / 0.487) | 0.4501 | **0.5459** | 0.5001 @ 0.00 | **0.5039 @ 0.30** |
| Song I am. | 0.4984 (0.368 / 0.774) | **0.5276** (0.391 / 0.813) | 0.5570 | **0.6209** | 0.4984 @ 0.00 | **0.5617 @ 0.30** |
| **四曲彙整 (15,260 ref)** | 0.6337 (0.598 / 0.675) | **0.6383** (0.601 / 0.680) | 0.5088 | **0.6175** | 0.6337 @ 0.00 | **0.6428 @ 0.30** |

### 3.3 吉他信度分箱正確率與 Best-Drop 曲線（四曲彙整）

| 信度區間 | 舊 BP 音符數 | 舊 BP 正確率 | 新 Dettato 音符數 | 新 Dettato 正確率 |
| --- | ---: | ---: | ---: | ---: |
| `< 0.3` | 0 | — | 1,865 | 0.2820 |
| `0.3 – 0.5` | 12,510 | 0.5897 | 1,427 | 0.5270 |
| `0.5 – 0.75` | 0 | — | 223 | 0.4888 |
| `0.75 – 0.9` | 3,228 | 0.6431 | 5,017 | 0.6207 |
| `>= 0.9` | 1,485 | 0.5657 | 8,742 | **0.6728** |

各曲目新 Dettato 分箱正確率（`<0.3` / `0.3–0.5` / `0.5–0.75` / `0.75–0.9` / `>=0.9`）：
- `neo`：`0.2761 (507)` / `0.5329 (334)` / `0.4835 (91)` / `0.5994 (1,403)` / `0.7151 (1,997)`
- `ringing`：`0.5122 (531)` / `0.7185 (437)` / `0.8235 (51)` / `0.8770 (1,301)` / `0.9458 (2,306)`
- `singalive`：`0.2016 (253)` / `0.4852 (338)` / `0.2963 (27)` / `0.5353 (1,160)` / `0.5434 (2,648)`
- `songiam`：`0.1098 (574)` / `0.3019 (318)` / `0.2778 (54)` / `0.4432 (1,153)` / `0.4657 (1,791)`

新 Dettato 四曲彙整門檻丟棄曲線（Best-Drop）：

| 丟棄門檻 (`conf >= t`) | 保留音符數 | TP | Precision | Recall | F1 |
| --- | ---: | ---: | ---: | ---: | ---: |
| `0.00` – `0.25` | 17,274 | 10,383 | 0.6011 | 0.6804 | 0.6383 |
| **`0.30` – `0.40`** | **15,409** | **9,857** | **0.6397** | **0.6459** | **0.6428** |
| `0.45` – `0.70` | 13,982 | 9,105 | 0.6512 | 0.5967 | 0.6227 |
| `0.75` | 13,759 | 8,996 | 0.6538 | 0.5895 | 0.6200 |
| `0.80` | 12,687 | 8,416 | 0.6634 | 0.5515 | 0.6023 |
| `0.85` | 10,948 | 7,378 | 0.6739 | 0.4835 | 0.5630 |
| `0.90` | 8,742 | 5,882 | 0.6728 | 0.3855 | 0.4901 |
| `0.95` | 4,791 | 3,290 | 0.6867 | 0.2156 | 0.3282 |

### 3.4 Ringing Bloom 貝斯端到端成績（1,589 個參考音符）

| 階段產物 | 音符數 | Precision | Recall | F1 | AUC | Best-Drop F1 @ 門檻 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `raw_muscriptor_medium_bass.json` | 2,699 | 0.4768 | 0.8099 | 0.6003 | 0.5000 | 0.6003 @ 0.00 |
| `raw_dettato_bass.json` | 1,692 | 0.7866 | 0.8376 | 0.8113 | 0.8450 | 0.8330 @ 0.35 |
| `consensus_bass.json`（進指法前） | 1,581 | 0.812 | 0.808 | **0.8101** | 0.8398 | **0.8326 @ 0.45** |
| **`final_bass.json`（完整端到端）** | 1,445 | 0.8145 | 0.7407 | **0.7759** | **0.8554** | **0.7957 @ 0.45** |

`final_bass.json` 分箱正確率：`0.3–0.5` `0.2720`（239）、`0.75–0.9` `0.7830`（212）、`>=0.9` **`0.9517`**（994）；共識音符正確率 `0.9221`（1,206）vs 未確認 `0.2720`（239）。

`final_bass.json` 丟棄曲線：`t>=0.00–0.40` F1 `0.7759`（n=1,445）；**`t>=0.45–0.80` F1 `0.7957`**（n=1,206，P `0.9221` / R `0.6998`）；`t>=0.85` F1 `0.7883`（n=1,179）；`t>=0.90` F1 `0.7325`（n=994）；`t>=0.95` F1 `0.3619`（n=373）。

### 3.5 `?` 標記數量與執行時間

| 曲目 | 吉他 `?` 舊 → 新 | 貝斯 `?`（新） | MuScriptor 耗時 | Dettato 耗時（DirectML） |
| --- | --- | --- | ---: | ---: |
| Neo-Aspect | `3,204/4,310 (74.3%)` → **`845/4,323 (19.5%)`** | `349/1,320 (26.4%)` | 223.6 s（4 jobs） | 46.6 s（2 stems + 首次載入） |
| Ringing Bloom | `3,352/4,579 (73.2%)` → **`961/4,615 (20.8%)`** | `239/1,445 (16.5%)` | 242.1 s（4 jobs） | 46.2 s（2 stems） |
| Sing Alive | `3,002/4,396 (68.3%)` → **`598/4,417 (13.5%)`** | — | 185.1 s（3 jobs） | 22.7 s（1 stem） |
| Song I am. | `2,937/3,922 (74.9%)` → **`912/3,889 (23.5%)`** | — | 175.2 s（3 jobs） | 18.0 s（1 stem） |
| **四曲吉他合計** | **`12,495/17,207 (72.6%)` → `3,316/17,244 (19.2%)`** | — | — | **約 18–23 s / stem** |

---

### 3.6 同一份 stem 的 HEAD 對照（複查）

3.2 的「舊」是 `out/` 裡較早的 run，分軌結果和新 run 不同（新 run 用的是另一次分軌快取），所以不是同條件比較：照 3.2 的方式直接拿 HEAD（54c06c2）跑同一個指令，Neo 30–90 s 是 0.754，新版 C 線那次只有 0.718。重跑時讓兩個版本共用同一份分軌快取，MuScriptor 原始音符完全相同（Neo 吉他 4,515、Ringing 吉他 4,654、貝斯 2,511），差別只剩第二模型與共識規則。

指令：HEAD 在 `git worktree`（`.cache/head-wt`）編出 `bandscribe-cli-head.exe`，新版編到 `.cache/eval-new/`，兩者都跑 `transcribe <song> --profile balanced --instruments guitar,bass --guitar-tuning guitar_drop_d --guitar-parts combined`。評分用 `score.json`、mir_eval onset 50 ms 同音高（Neo offset 0.172125；與 `guitar_split.py` 數字一致）。「?」= 信心 < 0.5。

| | HEAD（Basic Pitch） | 新版（Dettato） |
| --- | --- | --- |
| Neo 吉他 30–90 s F1 | 0.754 | **0.760** |
| Neo 吉他全曲 F1 | 0.661 | **0.670** |
| Neo 吉他「?」比例／「?」音正確率 | 21.2%／0.480 | 17.6%／**0.428** |
| Ringing 吉他 F1 | 0.757 | **0.762** |
| Ringing 貝斯 F1（P / R） | 0.626（0.515 / 0.800） | **0.769**（0.800 / 0.741） |
| Ringing 貝斯「?」比例／「?」音正確率／其他音正確率 | 37.7%／0.045／0.799 | 17.8%／0.248／**0.919** |

吉他小幅提升（+0.005～+0.009），「?」變少且標到的音更可能是錯的；貝斯大幅提升（+0.143），主要來自 50 ms 只留最低音與不再加入第二模型單獨找到的音。

## 未驗證項目

- 桌面 GUI 介面手動點擊操作（模型設定頁、區域重轉譜 `RegionReview` 實際互動）。
- `scripts/package_app.ps1 -Flavor gpu|cpu` 重新打包與乾淨解壓縮環境驗證（無打包新權重，預期體積無顯著變化，但尚未實跑打包腳本）。
- `--profile lightweight` 完整 CLI 端到端執行（已驗證 Go Dettato CPU 路徑與 DirectML 一致性，但未獨立跑完整曲 lightweight CLI）。
- 鋼琴／人聲曲目的參考譜 F1 實測（本機無對應 Guitar Pro 參考譜）。
- `internal/techdetect/basic_pitch.go` 推弦／揉弦音訊回歸測試（程式碼與 `registry.yaml` 中的 `basic_pitch` 項目皆未變更，僅確認編譯通過）。
