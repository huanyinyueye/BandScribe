# 樂團邏輯：結果

2026-12-13。計畫見 `plan.md`，兩份機制審查見 `reviews.md`，每一項的消融與審查往返見 `checkpoints/`。
實作：GPT-6.2 Sol（第 1–3 項）、GPT-6.2 Sol #2（第 4 項，平行）；監督：Gemini-4-Neon 逐項審查；Claude 收尾修正與複查。
基準 084f7b3。全部數字為同一份分軌、原始音符數一致的前後比較，mir_eval 50 ms 同音高一對一配對。
乾淨集 = Neo、Ringing、Sing Alive 0–225 s（−0.18 s）；Song I am. 參考譜只有一軌吉他，只看召回。

## 結論

| | 基準 | 現在 |
| --- | --- | --- |
| balanced 乾淨集吉他 F1 | 0.7683 | **0.7817** |
| balanced Neo 吉他 30–90 s | 0.8034 | **0.8070** |
| balanced Sing Alive 0–225 s | 0.8489 | **0.8687** |
| balanced Song I am. 吉他召回 | 0.830 | **0.847** |
| balanced Ringing 貝斯 | 0.7713 | **0.8100** |
| lightweight 乾淨集吉他 F1（指定 Drop D） | 0.5834 | **0.6061** |
| lightweight 乾淨集吉他 F1（自動調弦，Neon 離線重算） | 0.5834 | 0.5961 |
| lightweight Neo 30–90 s | 0.4879 | **0.5217** |
| lightweight Ringing 貝斯 | 0.6909 | **0.8363** |

沒有任何一首在乾淨集退步超過 0.003。計畫訂的「lightweight 吉他 +0.05」沒有達到（指定調弦 +0.023、自動調弦 +0.013）。

## 各項

1. **齊奏不是串音**（採用）。`internal/transcription/attribution.go`：吉他與貝斯之間不再做串音刪除。Ringing 原本刪掉的 148 顆貝斯音中 119 顆是參考譜真音。
2. **合軌吉他排不進 TAB 的音**（窄化後採用）。`internal/tab/assign.go` 把 TAB 刪音分成同音重複、超出調弦音域、和弦／跨度溢出三種；只有合軌單聲部吉他、信心 ≥ 低信心門檻的「溢出」保留，放在新的「Guitar (unplaced)」實音高五線譜（G2 譜號），每顆標「?」並計入低信心。整包保留曾讓 lightweight 從 0.607 掉到 0.490（重複與超音域音幾乎全是錯音），已捨棄。GP／MusicXML 由 alphaTab 讀回，音高、起音與「?」全數吻合。
3. **免模型規則下放到單模型路徑**（採用）。`internal/symbolic/parts.go` `FilterSingleBackendOctaves`：主模型不是 MuScriptor 時（lightweight），吉他依指定調弦加 capo 刪掉低於最低空弦的音，並刪除低信心的強力和弦根音八度。MuScriptor 路徑維持投票後去八度。直接刪全部八度或刪全部低信心音都會傷召回，已捨棄。
4. **拍格把關**（不採用）。任何門檻四曲只刪約 40 顆，F1 +0.0004，需 72 行程式碼；拍格吸附改版後離格音已很少。

## Claude 收尾修正（Neon 總審的阻斷項）

- 區段重新轉譜只用單一非 MuScriptor 引擎時，也套用第 3 項規則（`internal/pipeline/region_windows.go`），與全曲一致。
- 溢出五線譜的音符標為低信心，審譜頁軌道清單、manifest 的低信心計數與「?」一致。
- 補跑 balanced Song I am. 正式 CLI（`.cache/eval-final/songiam`，原始音符 4,487 顆與基準相同）。
- gofmt；Sol 的實驗改動以 Python 寫入時造成的 CRLF 已改回 LF。

## 審譜頁實測

本機 dev 伺服器（scratchpad `guidev`，專案為第 3 項的 Neo balanced 輸出）：審譜頁正常開啟，軌道清單出現「Guitar (unplaced)・189 音」，單獨顯示時是只有五線譜、每拍標「?」的實音高譜，主控台沒有錯誤。

## 未驗證

- 自動調弦（產品預設）時第 3 項沒有下限，只靠低信心八度規則；只有 Neon 的離線重算，沒有正式 CLI。
- 區段重新轉譜的單模型規則只經過編譯，沒有實際在審譜頁跑區段。
- 溢出五線譜上的編輯（刪音、改音）沒有在審譜頁實測成功：點選後選到的是整拍範圍。
- 其他調弦、capo、左右拆軌、鼓、GP5 逐音時值、推論速度。
- 貝斯只有 Ringing 一首參考譜。
