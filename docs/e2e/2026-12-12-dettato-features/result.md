# Dettato 特徵重用：階段 0–3 實測結果

日期：2026-12-12。基準起點為 `master`（commit `93f0d46`，Dettato 已取代 Basic Pitch），依 `docs/e2e/2026-12-12-dettato-features/plan.md` 完成階段 0 → 1 → 2 → 3。

## 執行指令與同分軌驗證

基準版（`base`）於獨立 worktree 建置 `.cache/eval-d/bandscribe-cli-base.exe`（Neo / Ringing 沿用既有同組 master 快取 `.cache/eval-new/{neo,ringing}`，Sing Alive / Song I am 以 `bandscribe-cli-base.exe` 實跑），新版（`p1`）由主樹建置 `.cache/eval-d/bandscribe-cli.exe`，兩者皆帶 `BANDSCRIBE_AUDIOCPP=D:/Music/BandScribe/.cache/audiocpp-runtime` 執行相同 CLI 指令：

```powershell
bandscribe-cli.exe transcribe "<song>" --root . --out "<out>" --profile balanced `
  --instruments guitar,bass --guitar-tuning guitar_drop_d --guitar-parts combined --json `
  > "<out>.stdout.json" 2> "<out>.stderr.log"
```

評分與驗證指令：
- 階段 0 基準與分段檢核：`.cache/eval-d/venv/Scripts/python.exe .cache/eval-d/phase0_baseline.py`
- 階段 1 離線消融與留一首門檻選擇：`.cache/eval-d/venv/Scripts/python.exe tools/benchmarks/dettato_rules_eval.py`
- 階段 1+3 真實 CLI 同分軌評分：`.cache/eval-d/venv/Scripts/python.exe tools/benchmarks/dettato_phase1_compare.py`
- 階段 2 機率圖輸出與留一首訓練：`.cache/eval-d/dump_maps/dump_maps.exe` + `.cache/eval-d/venv/Scripts/python.exe tools/benchmarks/dettato_phase2_train.py`
- 建置驗證：`go build ./...`、`go test ./internal/transcription/... ./internal/symbolic/... ./internal/infer/...`、`npm --prefix gui run build`

### 同分軌原始音符數核對（`base` vs `p1`）

四首歌六份原始輸出（`muscriptor` 主推論／`+1`／`-1`、`dettato` 吉他、貝斯雙模型）音符數 100% 一致，確認分軌與模型解碼完全相同：

| 曲目 | `muscriptor_guitar` | `shift+1` | `shift-1` | `dettato_guitar` | `muscriptor_bass` | `dettato_bass` |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Neo-Aspect | 4515 | 5498 | 5643 | 7487 | 1676 | 1688 |
| Ringing Bloom | 4654 | 5777 | 5663 | 7842 | 2511 | 1691 |
| Sing Alive | 4550 | 6495 | 5512 | 7525 | 1435 | 1589 |
| Song I am. | 4487 | 5762 | 4486 | 5360 | 1084 | 1286 |

---

## 階段 0：資料清理與乾淨集設定

在 `tools/benchmarks/score_vs_gp.py` 加入 45 s 分段偏移與分段 F1 檢查，對齊參數收在 `tools/benchmarks/reference_alignment.json`（不改動 `out/reference/*.json`）：

| 曲目 | 偏移（s） | 評估區間 | 乾淨集 | 診斷說明 |
| --- | ---: | --- | --- | --- |
| Neo-Aspect | `+0.172125` | 全曲 | 是 | 既有標準對齊；30–90 s 基準 F1 `0.7614`、全曲 `0.6846` |
| Ringing Bloom | `0.000` | 全曲 | 是 | 全曲無分段警告；同時具吉他與貝斯參考譜 |
| Sing Alive | `-0.180` | `0–225 s` | 是 | `offset=0` 時 `0–225 s` 每段偏移 `+0.150`～`+0.205 s`（F1 `0.6566` → `-0.18 s` 後升至 `0.8518`）；245 s 後參考譜漏升半音（225–270 s F1 `0.177`、270–315 s `0.025`），截於 `0–225 s` |
| Song I am. | `0.000` | 全曲 | 否（只評召回） | 參考譜僅 1 軌吉他（1868 音 vs 辨識 ~3876 音），精確率不可信，不進訓練、驗收只看召回率 |

---

## 階段 1：兩條規則（真實 CLI 同分軌比較）

實作於 `internal/transcription/ensemble.go`、`internal/transcription/consensus.go`、`internal/symbolic/{symbolic,parts}.go`、`internal/pipeline/{config,transcribe_windows,region_windows}.go`：
1. **規則 1（救回 1 票音符）**：`VotePitchRunsWithRejected` 保留三組移調（`0, +1, -1`）中被投票淘汰的 1 票候選；若 50 ms 內無同音高主音符且命中未配對的 Dettato 音符（50 ms），救回共識並以 Dettato onset 信心計分、套用八度過濾 `DropRootOctaves(0.035)`（標記 `dettato-rescued`）。離線消融顯示僅救回 `shift=0` 時 Neo 救回精確率僅 `0.211`（乾淨集合計 ΔF1 `+0.0021`），改為三組移調皆納入救回後合計 ΔF1 提升至 `+0.0136`。
2. **規則 2（無衝突 Dettato 單獨音）**：未配對 Dettato 音符滿足時長 `>= 0.08 s`、在樂器音域內、信心 `>= 0.80`（乾淨集留一首最佳門檻：留 Neo `0.80`、留 Ringing `0.80`、留 Sing Alive `0.70`），且 50 ms 內無 `{0, ±1, ±12}` 衝突（貝斯為單音，任一音符皆算衝突），納入結果並落在 `min(0.49, conf * 0.48)` 的「?」信心帶（標記 `single-source`、`dettato-only`）。
3. 僅在 `muscriptor_medium + dettato` 同時存在時啟用；lightweight 與區段重轉錄（`region_windows.go`）照舊。

### 吉他主表（`final_guitar.json`，真實 CLI）

| 曲目 / 集合 | 版本 | P | R | F1 | ΔF1 | ROC AUC | 「?」佔比 (`<0.5`) | 「?」正確率 | 高信心正確率 (`>=0.5`) | 救回數（正確率） | 單獨音數（正確率） |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Neo-Aspect（全曲） | base | 0.6262 | 0.7549 | 0.6846 | — | 0.6593 | 17.3% | 0.4297 | 0.6674 | — | — |
| Neo-Aspect（全曲） | **p1** | 0.6194 | 0.7990 | **0.6978** | **+0.0132** | 0.6564 | 18.9% | 0.4444 | 0.6602 | 325 (0.4738) | 29 (0.6207) |
| Neo-Aspect（30–90 s） | base | 0.7465 | 0.7769 | 0.7614 | — | 0.6996 | 16.0% | 0.5118 | 0.7913 | — | — |
| Neo-Aspect（30–90 s） | **p1** | 0.7444 | 0.8714 | **0.8029** | **+0.0415** | 0.6726 | 19.7% | 0.5795 | 0.7849 | — | — |
| Ringing Bloom | base | 0.8600 | 0.7556 | 0.8045 | — | 0.7641 | 20.0% | 0.6453 | 0.9135 | — | — |
| Ringing Bloom | **p1** | 0.8402 | 0.8062 | **0.8228** | **+0.0183** | 0.7658 | 21.7% | 0.6434 | 0.8946 | 395 (0.6354) | 34 (0.5294) |
| Sing Alive（0–225 s） | base | 0.8858 | 0.8203 | 0.8518 | — | 0.7558 | 13.1% | 0.5636 | 0.9343 | — | — |
| Sing Alive（0–225 s） | **p1** | 0.8714 | 0.8475 | **0.8593** | **+0.0075** | 0.7723 | 14.4% | 0.5551 | 0.9246 | 120 (0.6083) | 40 (0.5250) |
| **乾淨集合計（3 首）** | base | 0.7826 | 0.7732 | 0.7779 | — | 0.7057 | 17.2% | 0.5513 | 0.8308 | — | — |
| **乾淨集合計（3 首）** | **p1** | 0.7689 | 0.8154 | **0.7915** | **+0.0136** | **0.7095** | 18.8% | 0.5548 | 0.8186 | 840 | 103 |
| Song I am.（只評召回） | base | 0.3883 | 0.8057 | 0.5240 | — | 0.6193 | 23.1% | 0.1795 | 0.4512 | — | — |
| Song I am.（只評召回） | **p1** | 0.3767 | **0.8308** | 0.5184 | R **+0.0251** | 0.6295 | 24.2% | 0.1856 | 0.4377 | 239 (0.1841) | 25 (0.2400) |

驗收門檻全數通過：乾淨集合計 F1 `+0.0136`（門檻 `>= +0.01`）、單曲無退步（全數正成長，門檻 `<= 0.003`）、Neo 30–90 s F1 `0.8029`（門檻 `>= 0.760` 且 `>= 0.655`）、Song I am. 召回率 `0.8057 → 0.8308`（未下降）。

### 信心分箱正確率與 best-drop F1 曲線（`p1`，`final_guitar.json`）

| 曲目 / 集合 | `<0.3`（數 / 正確率） | `0.3–0.5` | `0.5–0.75` | `0.75–0.9` | `>=0.9` | best-drop 門檻（ΔF1） |
| --- | --- | --- | --- | --- | --- | --- |
| Neo-Aspect | 349 / 0.3725 | 515 / 0.4932 | 193 / 0.4870 | 1501 / 0.5869 | 2011 / 0.7315 | 0.25 (`+0.0000`) |
| Ringing Bloom | 462 / 0.5195 | 612 / 0.7369 | 249 / 0.6667 | 1271 / 0.8442 | 2361 / 0.9458 | 0.25 (`+0.0000`) |
| Sing Alive（0–225 s） | 140 / 0.2643 | 323 / 0.6811 | 62 / 0.6290 | 817 / 0.9021 | 1878 / 0.9441 | 0.35 (`+0.0073`, F1 `0.8666`) |
| **乾淨集合計（3 首）** | 951 / 0.4280 | 1450 / 0.6379 | 504 / 0.5933 | 3589 / 0.7498 | 6250 / 0.8763 | **0.00 (`+0.0000`, F1 `0.7915`)** |
| Song I am.（只評召回） | 584 / 0.1182 | 413 / 0.2809 | 153 / 0.2157 | 1190 / 0.4294 | 1780 / 0.4624 | 0.70 (`+0.0322`, 單軌偏置) |

乾淨集合計刪音曲線（`p1`）：門檻 `0.00 → 0.7915`、`0.30 → 0.7898`（留 11793）、`0.40 → 0.7876`（留 11615）、`0.50 → 0.7580`（留 10343）、`0.60 → 0.7562`（留 10204）、`0.80 → 0.7270`（留 9093）。印證預設模式不應硬刪低信心音，只標記「?」。

---

## 階段 2：機率圖特徵（未換入產品，停在報告）

在 `internal/infer/dettato.go` 新增開發工具用函式 `DettatoWithMaps`（原 `Dettato` 不留存額外記憶體），由 `.cache/eval-d/dump_maps/dump_maps.exe` 輸出四首吉他 `6 × T × 88` 平均機率圖，與 CLI 原始 Dettato 音符數完全一致（`7487 / 7842 / 7525 / 5360`）。在乾淨集上抽取 8 項特徵（`onset_peak, frame_mean, octave_contrast, semitone_contrast, muscriptor_votes, matched_dettato, polyphony, duration`）並以強 L2 logistic 做留一首交叉驗證（LOSO CV）：

| 模型 / 信心來源 | 合計 OOF AUC | 三首平均 AUC | Neo AUC | Ringing AUC | Sing Alive AUC | 合計 best-drop ΔF1 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| **階段 1 現有信心（無訓練）** | **0.7095** | **0.7315** | **0.6564** | 0.7658 | **0.7723** | `+0.0000` |
| 8 特徵 L2 logistic（`unbalanced, C=0.005`） | 0.5839 | 0.7213 | 0.6420 | 0.7781 | 0.7438 | `+0.0031` (@0.40) |
| 8 特徵 L2 logistic（`unbalanced, C=0.05`） | 0.5854 | 0.7182 | 0.6395 | 0.7768 | 0.7383 | `+0.0033` (@0.35) |
| 8 特徵 L2 logistic（`balanced, C=0.005`） | 0.6513 | 0.7218 | 0.6416 | 0.7753 | 0.7485 | — |
| 3 特徵（`votes+det+onset`, `balanced, C=0.01`） | 0.6531 | 0.7371 | 0.6554 | 0.7771 | 0.7788 | — |

單特徵各曲 AUC：`onset_peak` (`0.639 / 0.698 / 0.721`)、`muscriptor_votes` (`0.587 / 0.704 / 0.661`)、`matched_dettato` (`0.558 / 0.640 / 0.686`)、`frame_mean` (`0.509 / 0.713 / 0.629`)、`duration` (`0.505 / 0.487 / 0.520`)、`polyphony` (`0.386 / 0.427 / 0.470`)、`octave_contrast` (`0.379 / 0.374 / 0.397`)、`semitone_contrast` (`0.368 / 0.298 / 0.268`)。

**決策**：階段 1 現有啟發式信心在乾淨集已達合計 AUC `0.7095`（三首平均 `0.7315`），8 特徵機率圖模型在留一首驗證上反而不如現有信心（Neo `-0.0144`、Sing Alive `-0.0285`，且受各曲基礎正確率差異影響使合計 OOF AUC 掉至 `0.5839–0.6513`；`frame_mean` 在 Neo 失效、`duration` 近似隨機）。依計畫門檻「數字變差就停在報告，不改產品行為」，**不將階段 2 權重換入產品信心分數**，審查時把 `DettatoWithMaps` 從產品程式移除（產品內沒有呼叫者）；要重做階段 2 時再從本報告記錄的做法加回。

---

## 階段 3：貝斯（Ringing Bloom）

規則 2 以單音衝突條件（50 ms 內無任何主貝斯音符、`>= 0.80`）套用於貝斯（不對貝斯做 3 票移調救回）：

| 階段 | 版本 | 音符數 | P | R | F1 | ΔF1 | ROC AUC | 單獨音數（正確率） |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `consensus_bass.json` | base | 1621 | 0.7909 | 0.8068 | 0.7988 | — | 0.8511 | 0 |
| `consensus_bass.json` | **p1** | 1636 | 0.7916 | 0.8150 | **0.8031** | **+0.0043** | 0.8446 | 15 (0.8667, 13/15 TP) |
| `final_bass.json` | base | 1473 | 0.7997 | 0.7413 | 0.7694 | — | 0.8595 | 0 |
| `final_bass.json` | **p1** | 1470 | 0.7993 | 0.7395 | **0.7682** | **-0.0012** | 0.8531 | 14 (0.8571, 12/14 TP) |

`consensus_bass` 淨增 `+0.0043`（新增 15 音中 13 音正確，86.7%）；進到 `final_bass` 時，因跨軌漏音消除（`ResolveLeakage`）對照新增救回的吉他音符多刪除了 18 個貝斯音（刪除數 `148 → 166`），最終 `final_bass` 僅微幅變動 `-0.0012`（遠小於 `0.003` 退步容忍值；若貝斯不套用規則 2 則會掉約 `-0.007`），因此保留貝斯套用規則 2。

---

## 驗證結果

- `go build ./...`：通過（exit 0）。
- `go test ./internal/transcription/... ./internal/symbolic/... ./internal/infer/...`：通過（exit 0，無既有測試檔）。
- `npm --prefix gui run build`：通過（`tsc --noEmit && vite build`，1.27 s）。
- 暫存基準 worktree 目錄 `.cache/base-wt` 已移除。

## 結論

1. 階段 1 兩條規則在四首實測同分軌 CLI 全面達標：乾淨集吉他 F1 `0.7779 → 0.7915`（`+0.0136`）、Neo 30–90 s `0.7614 → 0.8029`（`+0.0415`）、單曲零退步且 Song I am. 召回率 `+0.0251`。
2. 階段 2 的 8 特徵機率圖 logistic 模型留一首驗證 AUC（三首平均 `0.7213–0.7218`、合計 `0.5839–0.6513`）未超越階段 1 現有信心（三首平均 `0.7315`、合計 `0.7095`），依計畫停在報告、不取代產品信心計算。
3. 階段 3 貝斯規則 2 在 Ringing Bloom `consensus_bass` 提升 `+0.0043`（13/15 正確），抵銷吉他救回引發的跨軌漏音刪除，使 `final_bass` 維持在 `0.7682`（`-0.0012`，在容忍範圍內）。

## 未驗證項目

- GuitarSet 等不同音色／錄音域的跨網域泛化測試（計畫排除於訓練外，本次未另行下載與跑分）。
- Ringing Bloom 以外曲目的貝斯 F1（其餘三首參考譜未含完整貝斯對照）。
- 桌面 GUI 介面人工檢視「?」標記顯示與 strict 模式端對端操作，以及 `scripts/package_app.ps1` 乾淨解壓打包測試。
