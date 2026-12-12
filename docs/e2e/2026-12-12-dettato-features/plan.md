# Dettato 特徵融合：定案計畫

2026-12-12。草案由 Claude 寫，codex（gemini-4-neon）審查後收斂。起點是 commit 93f0d46（Dettato 取代 Basic Pitch）。

## 審查後改了什麼

| 草案 | 定案 | 理由 |
| --- | --- | --- |
| 四首歌直接做留一首交叉驗證 | 先清理參考資料 | Sing Alive 240 s 後參考譜錯位（240–320 s F1 0.02，參考只有一個 tempo、一個 sync point）；Song I am 參考只有 1 軌吉他、轉譜音數約兩倍，精確率不可信 |
| 一開始就從機率圖抽特徵訓練模型 | 先做兩條不用機率圖的規則，再看機率圖的增量 | 審查用現有資料試算：救回「1 票＋Dettato 命中」在 Neo+Ringing 精確率 0.738、ΔF1 +0.011；無衝突的 Dettato 單獨音 0.487、ΔF1 +0.011（都高於 F1/2 ≈ 0.32 的打平線） |
| 低信心音在預設模式刪掉 | 預設模式不刪，只標「?」；刪音只在 strict | 硬刪在 Ringing 會掉 0.014；預設模式的 F1 提升只來自補音 |
| logistic 或小型 GBDT | 強 L2 logistic，≤ 8 個特徵，不加交互項 | 有效資料不到 3 首，樹模型會記住曲目 |
| 混入 GuitarSet 訓練 | 不混，只當跨領域檢查 | 乾淨木吉他與雙軌破音電吉他差太多 |
| ±1 半音也跑 Dettato | 不做 | 時間與記憶體三倍，Dettato 是確定性的，收益低 |
| Python 重算機率圖 | Go 直接輸出機率圖給離線訓練 | 避免兩份實作的視窗平均不一致 |

## 階段

0. **資料清理**（只動 tools/）
   - `tools/benchmarks/score_vs_gp.py` 加分段偏移檢查：每 45 s 視窗算同音高 onset 差的中位數與分段 F1，偏移 > 50 ms 或分段 F1 驟降就警告。
   - Sing Alive：能以分段偏移補出 sync point 就修（寫成 tools 裡的對齊修正檔，不改 out/reference 原檔）；修不好就只評 0–225 s。
   - Song I am：不進訓練；驗收只看召回率。
   - 「乾淨集」= Neo、Ringing、Sing Alive（修好或 0–225 s）。重算目前 master 在乾淨集上的基準。
1. **兩條規則**（Go，`internal/transcription` / `internal/symbolic`）
   - 救回：`VotePitchRuns` 只拿到 1 票、但原調那次的音被 Dettato 同音高命中（50 ms）的音，回到共識，信心依 Dettato onset 機率。
   - 無衝突 Dettato 單獨音：不與 MuScriptor 音構成八度或半音衝突、時長 ≥ 80 ms、在該樂器音域內、Dettato 信心 ≥ 門檻，才加入，並標「?」以下的信心帶。
   - 門檻在乾淨集上留一首選，記下三首各自結果。只在 MuScriptor 與 Dettato 都有結果時套用；lightweight（只有 Dettato）與區段重轉譜（region_windows.go）照現狀。
2. **機率圖特徵**（只在階段 1 落地後做）
   - `internal/infer/dettato.go` 可選擇輸出平均後的機率圖（f32 檔，只給開發工具；抽完特徵就釋放記憶體）。
   - 特徵（≤ 8）：Dettato onset 峰值、持續段 frame 平均、八度對比（p±12 減 p）、半音對比（p±1 減 p）、MuScriptor 票數、是否命中 Dettato 音、同時發聲數、時長。
   - 強 L2 logistic，乾淨集留一首；係數寫成 Go 常數並註明訓練紀錄。用途：「?」與 strict。只有在 AUC 明顯高於目前（約 0.62）時才換。
3. **貝斯**：只有 Ringing 有參考譜，不訓練。階段 1 的規則若在 Ringing 貝斯不退步才套用到貝斯。

## 驗收

- 乾淨集合計 F1 ≥ 目前 +0.01；每首退步不超過 0.003；Song I am 召回率不降。
- 真實 CLI，與目前 master 用同一份分軌快取比較（`.cache/eval-new` 的做法）：Neo 吉他 30–90 s ≥ 0.760（也必須 ≥ 0.655）。
- `go build ./...`、`npm run build`（gui/）。
- 結果寫在本資料夾 `result.md`。數字變差就停在報告，不改產品行為。
