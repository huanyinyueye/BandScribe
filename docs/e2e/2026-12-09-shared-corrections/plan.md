# 共享修正（別人改好的小節，同一首歌的人都能套用）— 計畫（L）

目標：使用者改好的小節，另一個人轉同一首歌時能在審譜看到「別人的改法」，自己決定要不要套用。
預設關閉、可撤回、不送錄音和歌名。與現有的「資料貢獻」（加密給 Kidney 訓練模型，見
[2026-12-04-contribution](../2026-12-04-contribution/result.md)）是兩條不同的路，互不影響。

## 現況（為什麼不能直接沿用貢獻包）

- `contribution_id = HMAC(install_secret, base_score_sha256)`：故意讓不同安裝無法串連。
- `base_score_sha256` 是模型輸出的 hash：同一首歌不同音檔（重新壓縮、開頭差幾毫秒）或不同模型版本就不同，而且沒放進包裡。
- 貢獻包用 Kidney 的公鑰加密，Worker 打不開，無法轉發給其他使用者。
- 打包的 FFmpeg 有 `chromaprint` muxer（已確認 `.cache/build-audit-2026-11-30/.../ffmpeg.exe -muxers`）。

## 設計

### 1. 認出同一首歌：混音的 Chromaprint 指紋

- 轉譜時對輸入混音跑 `ffmpeg -i <mix> -f chromaprint -fp_format raw -`，得到約每 0.124 秒一個 32-bit 值的序列，
  存在專案 `run/fingerprint.bin`。不需要模型、不新增相依。
- 查詢鍵（LSH）：把指紋值去掉低位雜訊，取 8 個 minhash 當 `song_keys`。伺服器用這些鍵找候選歌；
  客戶端下載候選的壓縮指紋，自己算位元錯誤率和時間差，錯誤率低於門檻才算同一首。
- 伺服器因此能知道「有人有這首歌」（拿指紋去 AcoustID 查得到歌名）。同意文字要明講。

### 2. 共享的內容（純 JSON，不加密，以指紋分類）

每個改過的（小節, 軌）一筆片段：

```
{ schema: 1, owner_hash, song_id (伺服器配的), created (UTC 日期), app_version, models: {id: version},
  offset_ref: 片段在「該歌指紋時間軸」上的起訖秒數,
  numerator, denominator, bpm, seconds, beat_times (相對起點),
  track: { family, kind, tuning[], capo },
  model: [note...], corrected: [note...] }   note 格式與貢獻包相同
```

不送：頻譜、錄音、分軌、歌名、檔名、路徑、`contribution_id`。

### 3. 對齊到自己的小節

- 指紋互相關得到兩份音檔的時間差（解析度約 0.12 秒），再用本機拍點微調到最近的拍。
- 片段只套到「起訖都落在本機某小節邊界 ±60 ms、拍號相同」的小節；對不上的不顯示。
- 軌：用 family + kind 對應；調弦或 capo 不同時保留音高、用本機的指法規則重新排弦和格。

### 4. 伺服器：同一個 Worker 加路由，索引放 D1

| 方法 | 路徑 | 行為 |
|---|---|---|
| POST | `/v1/shared/lookup` | body：`song_keys` + 壓縮指紋；回候選 `song_id` 與其參考指紋（找不到就建新歌） |
| PUT | `/v1/shared/songs/{song_id}/segments` | bearer；上傳這個 owner 對這首歌的全部片段（覆蓋舊的） |
| GET | `/v1/shared/songs/{song_id}/segments` | 回所有人的片段，同樣改法合併計數 |
| DELETE | `/v1/shared/songs/{song_id}/segments`、`/v1/shared` | 刪自己的（單首／全部） |
| POST | `/v1/shared/report` | 檢舉某片段；Kidney 可依 `owner_hash` 封鎖 |

R2 存片段 JSON，D1 存 `song_keys → song_id`、片段計數與封鎖名單。沿用 bearer = install secret、每 IP 限流。

### 5. 客戶端

- `internal/shared`（新套件）：算指紋、查詢、上傳、快取到專案 `community/segments.json`。
- 何時上傳：與貢獻相同的時機（改譜修訂版變新、10 分鐘沒動）。何時查詢：轉譜完成時、打開審譜時（每天最多一次，除非手動重新整理）。
- 匯入的樂譜（不是模型轉的）不參與。

### 6. 審譜 UI

- 有別人改法的小節，在小節上方顯示一個小圖示（SVG，不用標籤）。
- 編輯小節時多一個「其他人的改法」區塊：每種改法顯示人數、預覽音符、「套用」。套用後就是一般的本機修正（revision +1），可復原。
- 整首「套用所有多數人同意的改法」按鈕。

### 7. 同意

- 新的獨立開關「共享修正」，自己的版本號（`share_consent_version`），預設關閉，與「資料貢獻」分開。
- 一個開關同時涵蓋「送出我的改法」與「查別人的改法」：查詢本身也會送出指紋。
- 刪除：本機與伺服器都刪，刪掉的歌設為不共享。

## 已定案

- 版權：Kidney 判斷沒有疑慮，不另外處理。
- 同意：一個開關同時涵蓋送出和查詢（grilling Q1）。
- 用 Chromaprint 指紋配對，接受伺服器能從指紋查出歌名，同意文字寫明（Q2）。
- 1 人改過就顯示（附人數、可檢舉）；「套用所有多數人同意的改法」只套 ≥2 人一致的（Q3）。
- 共享單位是（小節, 軌）（Q4）。
- 調弦或 capo 不同時保留音高，本機重新排弦和格（Q5）。
- 本機模型輸出跟對方不同時照樣顯示，套用就整小節取代，並標註原始轉譜不同（Q6）。
- 下次啟動時問一次同意，預設不同意（Q7）。
- 跟資料貢獻一樣自動上傳：修訂版變新且 10 分鐘沒編輯（Q8）。
- 逐小節看過後按「套用」的算一票；整批一鍵套用的不算（Q9）。
- 3 個不同的人檢舉就自動隱藏，Kidney 也可依 `owner_hash` 手動封鎖（Q10）。
- 關掉共享時，先問要不要請伺服器一起刪除（Q11）。
- 放在同一個 `bandscribe-contrib` Worker，R2 前綴 `s/`，跟加密貢獻包的 `c/` 分開（Q12）。
- 第一版只共享音符，不共享小節線和速度圖；對不上的片段隱藏，伺服器記錄隱藏次數（Q13）。
- 只共享音符和技巧，和弦（`Chords`）和記號（`Marks`）之後再說（Q14）。
- 軌的對應：先用 family + kind 找候選；有多把吉他時，選原始模型音符重疊最多的那一軌，重疊太少就不顯示（Q15）。

grilling 完成（2026-12-09，15 題全部採建議答案）。

## 分階段（每階段結束都有實跑）

1. **指紋與對齊**：同一首 Neo-Aspect 做三種版本（原檔、MP3 128k、開頭多 0.5 秒），驗證能互相認出、時間差誤差 < 60 ms，
   換一首不同的歌不會誤認。
2. **伺服器**：Worker 路由 + D1，加上 `tools/contrib serve` 的本機替身；本機跑一次上傳、查詢、刪除。
3. **客戶端服務與同意**：`internal/shared`、設定頁開關、背景上傳和查詢。
4. **審譜 UI**：圖示、改法列表、套用。
5. **兩台安裝 E2E**：兩個獨立的 app data 目錄。A 用原檔改 3 小節，B 用 MP3 版轉譜後在審譜看到並套用；
   A 刪除後 B 再查就沒有了。結果記到 `result.md`，然後部署 Worker。
