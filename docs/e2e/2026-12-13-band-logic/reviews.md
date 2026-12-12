# 機制審查原文（2026-12-13）

同一份題目分別交給 GPT-6.3 Astra（high）與 Gemini-4-Neon，唯讀審查。題目見本檔末。

## GPT-6.3 Astra

# BandScribe 轉譜機制審查

**我的結論是，目前最值得投資的是樂器知識、跨軌判斷和樂句分析。繼續增加模型的優先度很低。**

這次直接讀了 Go 實作，並用現有 CLI 快取重新計算四首歌。發現兩個值得立即處理的問題。

- **跨軌消漏音正在刪除大量正確的合奏音符。**
- **CPU 版還有很大的改善空間，部分改善完全不需要增加推論次數。**

## 一、哪些機制真的有效？

以下重新計算採 Neo、Ringing、Sing Alive 乾淨集，依 `reference_alignment.json` 校正，使用 mir_eval、50 ms、同音高配對。Song I am 只評估召回率。

### 吉他逐階段消融

| 階段 | 三曲合計 F1 | 增益 |
|---|---:|---:|
| MuScriptor 單次 | 0.7167 | 基準 |
| ±1 半音投票 | 0.7338 | +0.0171 |
| 強力和弦去八度 | 0.7897 | **+0.0559** |
| Dettato 共識、救回、補音 | 0.8032 | +0.0135 |
| 跨軌過濾、TAB 指派完成 | 0.7915 | **−0.0117** |
| 最終 score.json | 0.7936 | +0.0021 |

**去八度是目前這批資料上，貢獻最大的單項吉他規則。** 它甚至比增加第二模型與救回機制的合計增益更大。

另外從最終音符移除 `dettato-only`，F1 只降至 0.7903；移除救回音則降至 0.7796。第二模型最有價值的用途是確認候選音。

### 完整機制地圖

| 階段 | 模型 | BandScribe 自有邏輯與成效 |
|---|---|---|
| 分軌 | RoFormer、Demucs | 混合權重、活動偵測、分軌一致性。MUSDB 鼓 +0.12 dB，貝斯混合反而退步 |
| 雙吉他 | 無 | 頻譜聲像遮罩、起音相關性。GuitarSet 自混測試 F1 0.574→0.660 |
| 吉他 | MuScriptor、Dettato | 移調投票、和弦結構、候選救回，已有明確收益 |
| 貝斯 | 同上 | 50 ms 最低音規則，Ringing 0.6268→0.7988 |
| 鼓 | MuScriptor、ADTOF | 鼓件正規化、投票、肢體超載檢查；缺少鼓參考譜，未證明增益 |
| 節奏 | Beat This! | 全曲對齊、拍速修正、貝氏量化。Neo 節奏命中率 53.5%→100%，音符 F1 不變 |
| TAB | 無 | 指型搜尋、換把 DP。GuitarSet 真實音高條件下弦格正確率 60.1%→67.3% |
| 和聲 | 無 | 調性、和弦模板、貝斯根音、Viterbi。Neo 七和弦評分 0.020→0.449 |
| 技巧 | Basic Pitch | 有輪廓與技巧分析實作，但找不到正式 Go 流程呼叫 `techdetect` |
| QA／匯出 | 無 | 可演奏性、來源追蹤、譜面結構檢查，沒有獨立音高增益證據 |

主要依據為 `bandscribe/models/defaults.yaml:9`、`docs/e2e/2026-12-04-beat-snap/result.md:9`、`docs/e2e/2026-12-04-dual-guitar/result.md:45`、`docs/e2e/2026-12-12-dettato-features/result.md:55`。

### 已證明不值得繼續的方向

- MuScriptor token 機率過濾，最佳 F1 僅 +0.0006。
- Dettato 八特徵 logistic 信心模型，跨曲 AUC 低於現有規則。
- 全面刪除信心低於 0.5 的音，F1 0.7915→0.7580。
- 無條件加入第二模型獨有音，舊實驗正確率只有 13.1%。

## 二、CPU 到底犧牲了什麼？

`bandscribe/models/defaults.yaml:66` 的 lightweight 設定確實犧牲了相當多的辨識機制，但仍保留大部分樂譜處理能力。

| 機制 | CPU 現況 | 恢復成本 |
|---|---|---|
| 高品質分軌 | 改用 HTDemucs | 高 |
| 吉他移調投票 | 無 | Dettato 吉他推論約 3 倍 |
| 強力和弦去八度 | 無 | **極低** |
| 雙模型共識、救回 | 無 | 需替代確認證據 |
| 貝斯最低音 | **已有** | 零 |
| 鼓細分類、雙模型投票 | 僅 ADTOF 五類 | 高 |
| 混音投票 | 無，balanced 也無 | 高 |
| 拍點、量化、雙吉他、TAB、QA | 保留 | 零 |

貝斯規則在 `internal/symbolic/symbolic.go:141`，不依賴 MuScriptor。去八度卻綁在 `internal/pipeline/transcribe_windows.go:331`。

### 我實際重算了 Dettato 單模型

直接使用現有 Dettato 原始音符，模擬 CPU 可用的後處理。

| 吉他處理 | 三曲 F1 |
|---|---:|
| 原始 Dettato | 0.5917 |
| 去八度 | 0.6056 |
| 先限制 Drop D 可演奏音域 | 0.6341 |
| 音域限制後再去八度 | **0.6842** |

Ringing 貝斯單用 Dettato，最低音規則使 F1 **0.8116→0.8655**，甚至高於目前雙模型共識的 0.8031。只有一首貝斯參考，暫時不能全面換主模型。

這些都是同一份 RoFormer 分軌上的離線實驗，尚未驗證 HTDemucs 實際輸入。TAB 本來就會淘汰部分音域外音符，不能把 +0.0925 全算成最終產品收益。Song I am 召回率也由 0.8212 降至 0.8126，需要保護真正的八度和弦。

**CPU 成本也比原先估計低。** 正式 Go ONNX 使用 4 秒 hop，95 秒音訊實測 58.54 秒，RTF 約 0.62。五分鐘吉他估計單次 3.1 分鐘、三次 9.2 分鐘，未含分軌。

建議只對有疑義的片段追加移調推論。單模型救回則改用重複樂句、節奏和指板證據，避免同一模型自己確認自己。

## 三、最嚴重的現有問題

`internal/transcription/attribution.go:129` 的 `ResolveLeakage` 遇到兩軌同音高、同起音，就刪除局部能量較弱的一軌。

然而搖滾樂的吉他與貝斯經常刻意齊奏。

我重新比對 Ringing 的參考譜與刪除紀錄。

- 吉他與貝斯有 202 個完全同音同拍的參考音。
- 被判定串音而刪除的 148 個貝斯音中，**105 個符合參考齊奏**。
- 恢復其中有雙模型確認的音，貝斯 F1 **0.7682→0.8073**。
- 吉他三曲同樣處理，F1 **0.7915→0.7989**。

甚至只用前後一拍內有相近音高的樂句連續性判斷，貝斯也能達 0.8061。

這是離線恢復實驗，尚未重新執行 TAB 與 QA，但改善方向非常明確。

## 四、真正能建立差異化的機制

成本為工程人日粗估。

| 機制 | 現有基礎與下一步 | 收益／驗證 | 成本與風險 |
|---|---|---|---|
| **跨軌齊奏辨識** | `attribution.go:129`，加入聲部連續性、頻譜獨立性 | 高；量齊奏召回與各軌 F1 | 2–4 日，可能保留串音 |
| **指板反向選音** | `internal/tab/assign.go:112` 已會刪不可彈音，改讓 DP 從候選音選擇音高及指型 | 高；量 F1、弦格、不可彈率 | 5–10 日，雙吉他易誤判 |
| **調弦感知** | `internal/tab/tunings.go:71` 目前依低音推調弦，提前比較多種調弦的全曲可演奏性 | CPU 高；量自動調弦命中及低音誤報 | 2–4 日，七弦與降調風險 |
| **重複樂句一致性** | `internal/analysis/sections.go:47` 僅找段落邊界，新增跨段 riff 配對 | 中高；比較重複段 F1、漏音修復率 | 5–8 日，尾奏與變奏 |
| **修正同步到重複段** | `gui/src/review/Corrections.tsx:438` 目前逐小節儲存，加入相似段預覽與批次套用 | 高；量節省操作數、誤套率 | 4–6 日，須可撤銷 |
| 拍格參與收音 | `internal/notation/quantize.go:399` 已降權，提前介入候選選擇 | 中低；量切分、三連音召回 | 2–3 日，誤傷自由節奏 |
| 和聲參與選音 | `internal/scoreops/chords.go:141` 已辨識和弦，僅用來裁決競爭候選 | 未證實；量半音錯誤率 | 3–5 日，誤傷轉調、經過音 |
| 分段聲像判斷 | `internal/stereo/stereo.go:60` 已有全曲分類，延伸至局部雙吉他 | 中；量逐聲部 F1 | 4–7 日，聲部跳軌 |

### 重複樂句值得做，但不要直接自動複製

我用現有譜面做了兩小節相似度實驗，要求音高與拍位集合 Jaccard ≥0.6。

三曲找到 396 組相似樂句。模擬使用者刪除錯音，再把刪除操作同步到後續相似位置，1,198 個不同目標中只有 878 個應該刪除，正確率 **73.3%**。

適合提供批次修正預覽。直接自動同步仍然太危險。

## 五、建議執行順序 Top 5

| 排名 | 項目 | 理由 |
|---|---|---|
| **1** | 修正跨軌誤刪 | 已找到真實錯誤，CPU、GPU 同時受益 |
| **2** | 共用調弦音域、去八度、最低音處理 | CPU 最大的低成本機會 |
| **3** | 指板與音高聯合決策 | 最有機會建立吉他專業門檻 |
| **4** | 重複 riff 偵測與修正同步 | 直接減少使用者校譜時間 |
| **5** | 拍格、和聲、樂句共同裁決疑義音 | 有前三項基礎後再驗證，避免盲目加規則 |

每項都應分別跑 balanced、lightweight，固定分軌做消融，再跑完整歌曲確認實際收益。另需補充不同調弦、鼓譜與不同樂風的參考資料，目前三首乾淨吉他曲全部是 Drop D，泛化證據不足。

**我會把 BandScribe 的核心定位定成「理解樂團怎麼演奏的轉譜引擎」。** 模型負責提出可能的音，BandScribe 負責判斷這些音能否組成合理、可彈、前後一致的樂團譜。這才是其他工具即使使用相同模型，也難以直接複製的部分。

---

本次全程唯讀，已完成原始碼審查及既有四曲資料的 Python 重算。未修改檔案、未重新推論音訊、未執行完整 CPU CLI 或建置。
## Gemini-4-Neon

### 1. 機制地圖：模型 vs 自有邏輯（含實測）

| 階段 | 模型 | 自有邏輯與實測效益 |
|---|---|---|
| 分離 | `bs_roformer_sw`（`quality` 混 `subroformer`，`bandscribe/models/defaults.yaml:10`）；`lightweight` 用 `htdemucs_6s`（`:60`） | 混權重人聲 +0.50 dB、鼓 +0.12 dB |
| 音高轉譜 | `muscriptor_medium` + `dettato`（`internal/infer/dettato.go`） | **有效**：±1 半音投票（`internal/transcription/ensemble.go:30`，Neo 30 s +0.039）；`DropRootOctaves`（`:112`，全曲 Neo +0.056、Ringing +0.044）；`KeepLowestSimultaneous`（`:139`，Ringing 貝斯 +0.210）；共識與救援（`internal/transcription/consensus.go:143`，Neo 30–90 s 0.761→0.803、`?` 72.6%→19.2%）；`FilterStem` 靜音段過濾（Ringing 貝斯誤殺僅 1/17） |
| 鼓／技術 | `muscriptor_medium` + `adtof`；Basic Pitch 輪廓 | `VoteDrums`＋`FlagLimbOverload`（`internal/transcription/drums.go`）；推弦／抖音（`internal/techdetect/techniques.go`） |
| 拍點／拆軌／TAB | `beat_this` | **有效**：對齊＋貝氏量化（`internal/analysis/align.go`、`internal/notation/quantize.go:353`，Neo 節奏精準度 0.535→1.000、誤差 34.6→8.1 ms）；純 DSP 雙吉他拆軌（`internal/stereo/stereo.go`，GuitarSet F1 0.574→0.660，~1 s CPU）；TAB DP（`internal/tab/assign.go:155`，弦格 60.1%→67.3%） |

**現存「自有邏輯反而扣分」的漏洞**（實測 `.cache/eval-d/runs/p1` 四軌 `consensus → final` 全跌：Neo 吉他 -0.010、Ringing 吉他 -0.010 / 貝斯 -0.035、Sing Alive -0.020）：
- `ResolveLeakage`（`internal/transcription/attribution.go:129`）把搖滾常見的吉他／貝斯齊奏當串音刪掉，被刪音符 **80–92% 是真音**（Ringing 吉他 58/63、Sing Alive 109/122、Ringing 貝斯 119/148）。
- `assignTab`（`internal/symbolic/symbolic.go:303`）在**未拆軌的雙吉他合軌**硬刪單手按不到的音符，刪掉 **46–70% 真音**（Neo 151/330、Ringing 70/100）。

**已證實零效益（維持否決）**：Basic Pitch 次意見（AUC 0.522）、MuScriptor logprob（AUC 0.559）、8 特徵 Dettato 邏輯回歸（OOF AUC 0.58–0.65 < 啟發式 0.710）、GAPS 貝斯規則（-0.020）。

---

### 2. CPU / `lightweight` 損失與免模型補救

`profiles.lightweight`（`defaults.yaml:60`）僅跑 `htdemucs_6s` + `dettato` + `adtof`，失去 ±1 投票、共識救援、鼓投票，連原本免模型的 `DropRootOctaves` 也因寫死在 `internal/pipeline/transcribe_windows.go:331` 而跟著失效；只剩 `KeepLowestSimultaneous`（`symbolic.go:143`）與音域過寬的 `FilterStem`（`{26,88}`，`attribution.go:12`）。

- **可直接移植（~0 ms 額外成本）**：把 `DropRootOctaves` 抽回 `symbolic.go` 通用層 ＋ 依調弦下限收緊音域（如 Drop D `[38,88]`）＋ 單模型信心門檻 `conf ≥ 0.5`。實測：`.cache/eval-lw/neo` 吉他 F1 **0.386 → 0.494 (+0.108)**；三首 BS-RoFormer 單跑 Dettato **0.594 → 0.693 (+0.099)**。
- **不建議移植**：Dettato 3× 變調投票。Go ONNX CPU 實測 RTF ≈ 0.62（4 分鐘歌 ~2.5 分），3× 拉到 ~7.5 分，遠不如免費規則＋網格把關划算。

---

### 3. 差異化：擺脫「只混模型」的樂團專屬機制

先盤點已有但**尚未回饋到選音**的模組：`tab.Suggest`（`internal/tab/tunings.go:92`）、`tab.Assign`（`internal/tab/assign.go:155`）、`analysis.EstimateKey`（`internal/analysis/key.go:38`）、`analysis.FindSections`（`internal/analysis/sections.go:47`）、`harmony.Recognize`（`internal/harmony/recognize.go:64`）、`off-grid` 標記（`quantize.go:403`）、手動貼小節（`internal/scoreops/bars.go:105`、`paste.go:33`）。

- **節拍網格准入**：實測 `p1` 三首標為 `off-grid` 的 141 個音符僅 **11.3% 為真音**（`conf<0.5` 僅 10.3%）。改由量化階段拒絕中低信心離拍雜訊，預期 +0.005~0.015 F1（CPU 單模型更高）；成本極低；風險是自由拍／飾音，需排除高信心或獨奏段。
- **重複小節跨段一致投票＋編輯同步**：實測三首 **70.8% 小節重複**（Jaccard ≥ 0.65）；重複一致音符精準度 **81.5%**，孤立低信心僅 **27.8%**（Neo 7.4%）。刪孤立低信心三首全升（+0.001~0.004），搭配 1-vote／Dettato 弱候選救援可望 +0.008~0.015；且能在審稿 UI 達成「修一次副歌、同步所有重複段」，與 YouTabs 等純模型工具拉開差距。成本低（<50 ms）；風險是段尾變化，**不可盲抄**、救援須有次模型證據。
- **調弦感知音域＋拆軌後 TAB 先驗**：`tab.Suggest` 先行限制 `FilterStem` 下限，TAB 可彈成本只作「八度／候選音」軟先驗，且僅於 `stereo` 拆出單吉他後啟用。驗證用三首參考譜 F1 ＋ GuitarSet 弦格準確度；風險為誤判降弦切掉低音（留 1–2 半音緩衝）。
- **數據否決項**：**全局調性硬過濾**——實測 `out-of-key` 高達 **77.7% 是真音**（`conf<0.5` 仍有 42.7%），J-rock 經過音與轉調頻繁，硬濾必傷 F1。

---

### 4. Top-5 執行計畫（按投報排序）

1. **止血現有扣分邏輯（+0.010~0.035 F1）**：限縮 `ResolveLeakage`（禁止吉他／貝斯齊奏互殺）；`symbolic.go:303` 停止在合軌吉他硬刪 `Unplaced`，改標記或移至雙吉他拆軌後。
2. **免費規則下放 CPU／`lightweight`（+0.10 F1，0 ms）**：將 `DropRootOctaves` 移至 `symbolic.go` 通用路徑、串接 `tab.Suggest` 調弦音域、單模型啟用 `conf ≥ 0.5` 門檻。
3. **升級 `off-grid` 為網格把關（除掉 88.7% FP）**：在 `quantize.go:403` 後拒絕中低信心離拍音符，同時提升 GPU 與 CPU 精準度。
4. **重複小節跨段投票（符號層一致性）**：依量化小節指紋聚類（Jaccard ≥ 0.65），剔除孤立低信心雜訊並以音訊候選佐證救援漏音。
5. **審稿「改一處、套用重複段」**：複用步驟 4 聚類與 `scoreops/paste.go:33`，把模型輸出轉成真正省工的樂團扒譜工作流。
## 題目

You are reviewing the transcription mechanism of BandScribe (D:\Music\BandScribe, Go desktop app: song → separated stems →
guitar/bass/drum scores with TAB, GP/MusicXML export, review UI). Read AGENTS.md first. Read-only: do not edit files.
You may run read-only commands and Python analysis on existing data. Reply in 繁體中文 (Taiwan), under 900 words.

## The owner's concern
"We depend too much on models. Our tool's distinctiveness is low — it is just blending models. And on CPU, aren't we
sacrificing a lot of mechanisms? Study what actually brings benefit, and make the whole thing better."

## Current state (master, commits 73ae908..f6fdf9d)
- Separation: BS-RoFormer (balanced/quality, audio.cpp CUDA) or HTDemucs 6-stem (lightweight).
- Pitched: MuScriptor medium (primary, audio.cpp) run 3× on the stem shifted −1/0/+1 semitone, notes kept with ≥2 votes
  (internal/transcription/ensemble.go VotePitchRuns), power-chord root-octave drop for guitar (DropRootOctaves, only inside
  the MuScriptor path: internal/pipeline/transcribe_windows.go:~331), Dettato transcriber.onnx as second opinion
  (internal/infer/dettato.go), consensus + rescue of 1-vote notes Dettato confirms + conflict-free Dettato-only notes
  (internal/transcription/consensus.go, internal/symbolic/symbolic.go), bass keeps lowest simultaneous note.
- Drums: MuScriptor + ADTOF vote (internal/transcription/drums.go).
- After transcription: beat tracking (Beat This!), global offset alignment + Bayesian per-beat grid quantize
  (internal/analysis, internal/notation/quantize.go), stereo guitar split (internal/stereo, docs/e2e/2026-12-04-dual-guitar),
  TAB fingering DP (internal/tab), technique detection from Basic Pitch contour (internal/techdetect), harmony/chords
  (internal/harmony), QA checks (internal/qa), stem filtering by activity (FilterStem).
- lightweight profile (bandscribe/models/defaults.yaml `profiles.lightweight`, meant for CPU-only machines): htdemucs_6s,
  pitched [dettato] only, drums [adtof], no mix vote, no pitch ensemble. So it loses: ±1 vote, consensus, rescue/add rules,
  power-chord octave drop (it lives in the MuScriptor path). Dettato alone on the guitar stem scored F1 0.486 vs MuScriptor
  0.623 (raw, 4 songs, docs/e2e/2026-12-12-note-confidence/dettato.md); Dettato on CPU ≈ RTF 1.5–1.7.
- Measured (same stems, real CLI, mir_eval onset 50 ms): Neo guitar 30–90 s 0.754 (Basic Pitch era) → 0.760 (Dettato)
  → 0.803 (rescue rules); Ringing guitar 0.757 → 0.783; Ringing bass 0.626 → 0.771.
- Reports: docs/e2e/2026-12-12-*/, docs/e2e/2026-12-04-beat-snap/result.md, docs/research/2026-12-04-transcription-landscape.md,
  docs/research/2026-12-05-youtabs-comparison.md (a free competitor using the same MuScriptor + Basic Pitch).
- References with scores: out/reference/{neo,ringing,singalive,songiam}.json (Sing Alive reliable only 0–225 s with
  −0.18 s shift; Song I am has only 1 of its guitars → recall only), tools/benchmarks/reference_alignment.json.

## Answer
1. Mechanism map: for each stage, which part is a model and which is our own logic; where our own logic measurably adds
   value today (cite numbers from the docs/data), and where it adds nothing.
2. CPU / lightweight: what exactly is lost, and which of our model-free mechanisms could be made to work without
   MuScriptor (e.g. octave drop, vote across shifted Dettato runs, rescue rules, bass lowest-note) — estimate cost.
3. Distinctiveness: propose model-independent mechanisms specific to band/guitar transcription that would make BandScribe
   better than "MuScriptor + another model" — e.g. TAB/fretboard playability as a prior on pitch choices, key/scale and
   chord-context priors, repeated-section consistency (same riff transcribed the same way across choruses), tuning-aware
   range limits, stereo/doubling knowledge, beat-grid–aware note admission, user corrections propagating to repeats.
   For each: expected payoff, how to measure it on our references, cost, risk. Check the repo first — some may already
   exist; say so with file:line.
4. A ranked top-5 plan. Be concrete and skeptical; reject ideas the data does not support.
