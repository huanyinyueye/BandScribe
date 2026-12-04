# 跟彈判定（DI play-along）— 2026-12-04

練習面板（進階模式才出現）新增「跟彈判定」：選輸入裝置與聲道 → 校正延遲 → 選對照軌道 → 開始判定 → 播放並跟著彈。每個音顯示準／早／晚／漏，附 ms 偏差；和弦只判起音加主要音級。

程式：`gui/src/review/onsets.ts`（起音偵測、比對、校正、音高；純邏輯）、`liveInput.ts`（getUserMedia + AudioWorklet、校正拍、歌曲時鐘）、`PlayAlong.tsx`（介面），`ScoreView.tsx` 提供每軌的音（對到錄音時間）。字串在 `internal/i18n/locales/*/playalong.json`。

## 數字

| 項目 | 目標 | 結果 | 怎麼量 |
| --- | --- | --- | --- |
| 校正後 click 收回誤差 | ≤ 5 ms | 延遲 12.1 / 43.7 / 87.3 ms → 量到 12.0 / 43.5 / 87.0 ms；6 下驗證 click 最大誤差 0.0 / 0.5 / 0.5 ms | headless Edge 跑真的頁面，`window.__bsPlayalongLoopbackMs` 讓 click 經 DelayNode 回到 worklet 輸入（不是實體線路） |
| 起音 F（吉他 DI） | ≥ 0.9 | 0.979（190/190 找到，多 8 個） | **即時路徑**：Edge `--use-file-for-fake-audio-capture` 把合成 DI take 餵進 getUserMedia → worklet → 偵測器 |
| 起音 F（離線，同一偵測器） | ≥ 0.9 | 吉他 0.982（p90 時間誤差 0.52 ms）；貝斯 0.972（p90 0.17 ms） | `node tools/benchmarks/di_onsets.ts`，結果 `offline-di-takes.jsonl` |
| 音級判定（DI take） | — | 吉他單音 129/134、和弦 52/56；貝斯 144/144；差半音誤判為對 0/190、2/144 | 同上，在真實起音點量 |
| 真實歌曲跟彈（12 Song I am. 吉他分軌當「演奏者」） | — | 對照轉出的 Guitar (combined)：平均 −13 ms、誤差 ±37 ms；準 53、早 41、晚 12、漏 39 | 錄音播放 + 分軌經 fake capture 輸入，截圖 `playalong-live.png`、`playalong-after-pass.png` |

即時路徑的時間誤差有 ±10 ms 的台階：是 fake capture 裝置掉／重複 10 ms 緩衝，離線同一段沒有。

真實歌曲那組的音級判定大多標「音不對」（失真、多把吉他混在一軌，且這首轉譜有 1093 個低信心音），不能當音高準確度的證據；乾淨 DI 的數字在上表。

## 原生殼（MyGo + WebView2）

`go build -tags e2e` 版 + `mygo-automation` 開歌、開審譜，WebView2 用 remote debugging 驅動（`native-webview2-input.png`）：
- 麥克風權限：殼對自己的 origin 自動允許（mygo `TrustedOrigins`），`permissions.query` = granted。
- 列出 3 個真實擷取端點（Steam Streaming Microphone），開啟 48 kHz，outputLatency 44.8 ms。
- 沒有回授線時按「校正延遲」→ 顯示「沒有收到校正拍…」，不會存錯的延遲。
- 抓到一個 bug：權限前 `enumerateDevices` 回傳空 deviceId，`{exact: ''}` 造成 NotFoundError。已修（c486486）。
- 測完把殼設定裡的進階模式關回原狀。

## 決定（照建議答案，沒停下來問）

1. 位置：練習面板最下方，只在進階模式顯示；簡單模式不變。
2. 對照的音：alphaTab 譜上一條軌，同一 tick 的所有聲部／譜表合成一個事件；跳過連結線的後半；鼓軌只判起音。沒有對到錄音的譜（參考譜檢視）顯示無法判定。
3. 判定窗：±30 ms 算準，±150 ms 內算早／晚（密集處縮到與鄰音距離的一半），以實際時間計（慢速練習時換算）。每個起音只配一個音，近的先配。
4. 校正：播 8 下 click 量來回延遲（中位數，離中位數 5 ms 內才算，散布 > 3 ms 不採用），再播 6 下驗證。click 的「實際播放時間」從 worklet 第二個輸入收回來，不用排程時間——headless Edge 實測排程會晚 400 ms 以上，排程時間不可信。延遲依裝置名存在 localStorage。
5. 歌曲時間：每個畫面幀取（聽到的 context 時間，播放位置），用中位數截距對齊；跳回（循環或拖動）＝結束這一遍。輸入時間 − 來回延遲 + 輸出延遲 = 演奏者聽到的時間。
6. 起音偵測：log 頻譜通量，前 10 ms 幀做 ±1 bin 最大濾波（SuperFlux 式，抖音不誤觸），自適應門檻，10 ms 前瞻；再在波形上往回找起音（0.5 ms 一格）。
7. 音級：單音用自相關（調音器的 `detectPitch` 搬進 `onsets.ts` 共用），和弦用諧波和的音級；聽的長度到下一個音為止；前一個音的音高還在響時不算數。
8. 測試只寫比對與校正兩個接縫（`gui/test/onsets.test.ts`，6 個，`node --test gui/test/*.test.ts`）。偵測器用 F 值量，不寫單元測試。

## 沒有驗證的

- **沒有真的吉他、音訊介面或實體回授線**：5 ms 校正目標只在瀏覽器內部回授量過；實體線路（含 Windows 共用模式混音器）的延遲穩定度沒量。
- `<audio>` 播放時鐘與 WebAudio 輸出時鐘之間的固定偏差沒用硬體量；判定結果的「平均」會直接顯示這個偏差。
- 被拒絕權限的訊息：headless 的 fake-UI 旗標會蓋掉拒絕設定，沒跑到；訊息對應和調音器相同。
- ASIO／獨佔模式、雙聲道介面只有第 2 聲道有訊號的情況沒試。
- 合成音（alphaTab）當伴奏的路徑沒跑，只跑了錄音。
- Neo-Aspect 吉他分軌對 `neo.json` 的起音 F 沒做（參考譜軌名對不上，且分軌不是 DI）。

## 驗證指令

- `go build ./...` 通過；`npm run build`（gui/）通過；`node --test gui/test/*.test.ts` 6/6。
