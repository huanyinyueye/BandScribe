# 共享修正（同一首歌的人互相看到、套用改好的小節）— 實作與實跑結果

計畫與 15 條定案：[../2026-12-09-shared-corrections/plan.md](../2026-12-09-shared-corrections/plan.md)。下面是做出來的樣子、自己決定的技術細節，以及每個階段的實跑數字。

## 自己決定的技術細節

| 項目 | 選擇 | 原因 |
|---|---|---|
| 指紋 | 打包的 FFmpeg `-f chromaprint -fp_format raw -`；raw 是每格一個 little-endian uint32，一格 4096/3/11025 = 0.1238 s | 不需新相依；300 秒的歌 0.3–0.5 秒算完 |
| 指紋快取 | `<專案>/run/fingerprint.bin`（raw），第一次需要時才算 | 不改轉譜流程；重跑轉譜清掉 `run/` 也只是重算 |
| 查詢鍵（LSH） | 每格取最高 16 位元，對集合做 8 個 min-hash（FNV-64a，種子 0–7）；鍵格式 `<seed>-<12 hex>` | 實測最高 12 位元太粗（別首歌也撞 2–3/8），16 位元時同一首 3–8/8、別首 0–1/8（下表） |
| 比對 | 全部位移逐一算位元錯誤率（BER），取最低；重疊至少 20 秒、BER < 0.35 才算同一首；用最佳位移與前後一格的 BER 擬合拋物線，求小於一格的時間差 | 同一首 BER ≤ 0.07、別首 ≈ 0.46，門檻兩邊都很遠；拋物線讓誤差從最多 62 ms 降到 3 ms |
| 歌曲 id | 第一個上傳的人建立，伺服器配 32 hex；他的指紋成為這首歌的參考時間軸 | 每個片段的 `offset_ref` 都在同一條時間軸上，各自換算回自己的錄音 |
| 片段 id（檢舉用） | `sha256(owner|variant|起點毫秒)` 前 16 hex，Worker 與 Go 替身算法相同 | 不需要另存 id，重新上傳同一改法 id 不變 |
| 改法（variant） | `sha256(family/kind + 排序後的音符，不含弦與格)` 前 16 hex | 調弦不同的人改出同樣的音算同一種改法（Q5） |
| 音符格式 | `[pos_q, dur_q, pitch, string, fret, voice, techniques, marks]`；技巧帶 `:quarter_tones`（推弦量），marks 是 staccato/tenuto/accent/marcato | 貢獻包的格式會丟掉推弦量；審譜的編輯器也能改這些記號 |
| 投票（Q9） | 不另設投票 API：逐小節按「套用」後那一小節就是自己的修正，下次上傳時跟原作者的改法同一個 variant，計數自然 +1；整批套用的小節記在 `community/state.json` 的 `batch`，上傳時跳過，除非之後又改過 | 少一個端點，也不會有人只投票不改 |
| 自己的片段 | GET 時伺服器排除提問者自己的片段 | 「N 人」只算別人 |
| 套用 | 新的分數操作 `replace_bar_notes`（`internal/scoreops/shared.go`）：整小節取代，來源標 `human`+`shared`；調弦或 capo 不同時保留音高、用本機規則（`refinger`）重排弦格；一次套用是一個修訂版，審譜的復原可取消 | 與其他分數操作同一套修訂紀錄 |
| 對不上的片段（Q13） | 查詢後把對不上的數量 `POST /v1/shared/songs/{id}/unaligned`，D1 `songs.unaligned` 累加 | 伺服器記錄隱藏次數 |
| 安裝密鑰 | 共享修正有自己的 install secret（`%LOCALAPPDATA%\BandScribe\shared\state.json`），與資料貢獻的不同 | 兩條路的 owner 無法互相串連 |
| 查詢頻率 | 開審譜時最多一天一次；未認出的歌一天查一次；「重新查詢」立刻再認一次 | 計畫「每天最多一次，除非手動」 |
| 「轉譜完成時查詢」 | 背景 worker 每 5 分鐘掃一次，還沒有 `community/segments.json` 的專案就查一次 | 不必改轉譜工作流程；轉完最多 5 分鐘內就有結果，打開審譜則立即查 |
| 首次啟動 | 一個對話框、兩個預設打勾的項目（見下方「同意流程改版」）；共享修正另外保留一個只在審譜按「開啟共享修正」時出現的單項對話框 | 2026-12-10 使用者修改 Q7 |
| 環境變數 | `BANDSCRIBE_SHARED_DIR`（狀態資料夾）、`BANDSCRIBE_SHARED_URL`（只允許 https 或本機 http） | 與資料貢獻相同的做法，E2E 用兩組獨立資料夾 |

## 階段 1：指紋與對齊（Neo-Aspect 整首 307.9 s）

指令：`go run ./tools/shared fingerprint <ffmpeg> <參考> <其他…>`（`offset` 是「其他」比參考晚多少秒）。

參考 = 原檔（2486 格，打包後 13.3 KB）：

| 版本 | 共用鍵 | BER | 測得時間差 | 真值 | 誤差 | 同一首 |
|---|---|---|---|---|---|---|
| MP3 128k | 8/8 | 0.011 | 0.0001 s | 0 | 0.1 ms | ✓ |
| 開頭多 0.5 s | 8/8 | 0.006 | 0.4977 s | 0.5 | 2.3 ms | ✓ |
| 開頭多 0.06 s（半格，最難） | 3/8 | 0.069 | 0.0574 s | 0.06 | 2.6 ms | ✓ |
| 開頭多 1.3 s | 3/8 | 0.071 | 1.3004 s | 1.3 | 0.4 ms | ✓ |
| 另一首（Song I am.） | 1/8 | 0.461 | — | — | — | ✗ |
| 另一首（Trust in you） | 0/8 | 0.460 | — | — | — | ✗ |

參考 = MP3 128k：開頭多 0.5 s 的版本 8/8、BER 0.012、時間差 0.4976 s（誤差 2.4 ms）；Song I am. BER 0.462，不認。
每次比對 7–10 ms。全部誤差 < 3 ms，遠低於 60 ms 的要求。

回歸測試（`internal/shared/shared_test.go`，先列失敗情境）：位移方向或格數錯、不相干音訊被當成同一首、伺服器來的音符列格式錯誤卻被接受（音高、弦格成對、零長度、超出格點、負位置、聲部、未知技巧與記號、欄位數）、片段落在錯的小節／拍號／吉他、同一改法沒合併計數、「多數人同意」接受 1 票或平手。

## 階段 2：伺服器

- Worker：`tools/contrib/worker/src/shared.ts`（Hono 子路由 `/v1/shared`），D1 binding `DB`，schema `tools/contrib/worker/migrations/0001_shared.sql`
  （`songs`、`song_keys`、`uploads`、`reports`、`blocked`）。片段放 R2 `s/<song>/<owner>.json`，參考指紋 `s/<song>/fingerprint`，與加密貢獻包的 `c/` 分開。
- 本機替身：`go run ./tools/contrib serve <key> <addr> <dir>` 現在同時提供 `/v1/shared`（`tools/contrib/shared.go`，`<dir>/s/index.json` 代替 D1）。
- 共用的 bearer 驗證與每 IP 每分鐘 20 次限流沿用既有中介層。

| 方法 | 路徑 | 行為 |
|---|---|---|
| POST | `/v1/shared/lookup` | `{keys}` → 共用鍵最多的 5 首候選與其參考指紋；客戶端自己比對 |
| POST | `/v1/shared/songs` | `{keys, fingerprint}` → 建新歌，回 `song_id` |
| PUT | `/v1/shared/songs/{id}/segments` | `{keys, segments}`，覆蓋這個 owner 的全部片段；空陣列 = 刪除；≤ 512 KB、≤ 2000 段 |
| GET | `/v1/shared/songs/{id}/segments` | 別人的片段，同 family/kind/variant/起點 合併計數；排除自己、封鎖名單、被 3 人檢舉的 |
| DELETE | `/v1/shared/songs/{id}/segments`、`/v1/shared` | 刪自己的（單首／全部） |
| POST | `/v1/shared/report` | `{song_id, ids}`；記下片段的 owner 以便封鎖 |
| POST | `/v1/shared/songs/{id}/unaligned` | `{count}`，對不上的片段數 |

實跑：`go run ./tools/shared server-check <base> <ffmpeg> <原檔> <MP3>`，四個假安裝 A–D，替身與 `wrangler dev`（本機 D1 + R2 模擬，`SHARED_CHECK_PAUSE=3100ms` 避開限流）輸出逐行相同：

```
A lookup before any upload: 0 candidates
A created song …
A uploaded 3 segments
B lookup: candidate … shares 8 keys, BER 0.011, offset -0.0001 s, same true
B sees 3 groups: [10 s ×1] [12 s ×1] [14 s ×1]
after B saved the same bar, C sees: [10 s ×2] [12 s ×1] [14 s ×1]
B (own segments left out) sees: [10 s ×1] [12 s ×1] [14 s ×1]
after report 1 on A's bar at 14 s, D sees: [10 s ×2] [12 s ×1] [14 s ×1]
after report 2 on A's bar at 14 s, D sees: [10 s ×2] [12 s ×1] [14 s ×1]
after report 3 on A's bar at 14 s, D sees: [10 s ×2] [12 s ×1]
after A deleted its segments, C sees: [10 s ×1]
after B deleted everything, C sees: nothing
malformed report: server answered 400: {"detail":"bad report"}
bad bearer: server answered 401: {"detail":"missing or malformed bearer"}
```

`wrangler d1 execute --local` 確認 `songs.unaligned = 2`、刪除後 `uploads` 為 0 筆。

## 階段 3–4：客戶端與審譜 UI

- `internal/shared`：`fingerprint.go`（指紋、鍵、比對）、`segment.go`（片段與音符格式、驗證）、`build.go`（從改譜建片段）、`align.go`（片段 → 本機小節與軌、多數決）、`client.go`（API）、`service.go`（同意、辨識、查詢快取、上傳、刪除、背景 worker）。
- `internal/gui/shared_windows.go`：`/api/shared`（狀態、同意、排除、刪除）、`/api/projects/{p}/shared`（查詢；`?refresh=1` 強制）、`…/shared/upload`、`…/shared/apply`、`…/shared/report`。
- 專案內：`community/state.json`（song id、時間差、BER、整批套用的小節）、`community/segments.json`（伺服器上次的回答）、`run/fingerprint.bin`。
- WebView（`gui/src/review/`）：`SharedConsent.tsx`（首次對話框、設定卡）、`SharedFixes.tsx`（小節圖示、編輯區「其他人的改法」）、`sharedApi.ts`、`shared.css`；`Corrections.tsx` 加一個區塊、`ScoreView.tsx` 掛圖示與資料、`App.tsx` 掛對話框與設定卡。
- 原生殼：`desktop/shared_windows.go`（首次對話框、「設定 → 共享修正」卡）。
- i18n：新 namespace `community`（en、zh-TW），`api.shared*`、`desktop.shared*`。
- 小節圖示是單純的 SVG 人形圖示（無底色、無框），滑過顯示「第 N 小節有其他人的改法（M 人）」；點下去開編輯器到那一小節。

## 階段 5：兩個獨立安裝的端到端實跑（2026-12-10）

環境：本 repo 的 guidev 組建兩份，各自一組資料夾（專案、`BANDSCRIBE_CONTRIBUTION_DIR`、`BANDSCRIBE_SHARED_DIR`），
共用 `tools/contrib serve` 替身（127.0.0.1:8796）；打包的 FFmpeg；內建瀏覽器操作，截圖用無頭 Edge（CDP，1440×900）。
歌曲：Neo-Aspect 30–120 s 的 90 秒片段。A = 原始 WAV，B = 同一片段轉 MP3 128k。兩邊都在 App 裡完整轉譜（default 設定 + Drop D）：A 377 s、B 357 s。

| 步驟 | 結果 | 證據 |
|---|---|---|
| A 全新設定檔開啟（改版前的兩段式流程） | 先問資料貢獻；按「不同意」後才出現共享修正的問題 | `01-share-consent-after-contrib.jpg` |
| A 同意共享修正 | `consent=granted`、`share_consent_version=1`，與資料貢獻（declined）分開 | API |
| B 全新設定檔：資料貢獻「不同意」、共享修正按 Escape | 兩者都是 `declined`（預設不分享） | API |
| A 轉譜完成 | 背景 worker 在轉完後立刻查了一次（替身 `POST /v1/shared/lookup`），還沒有這首歌 | stub log 01:22:35 |
| A 改 3 小節（第 9 小節兩個音 9→10 格、第 13 小節刪掉兩個高音、第 17 小節 3→4 格） | revision 3。三次修改走審譜編輯器呼叫的同一個 `PUT …/corrections/guitar/{bar}`（不是點滑鼠） | API |
| 自動上傳（把改譜檔時間往前調 11 分鐘、喚醒 worker） | 查無此歌 → 建立歌曲 → `PUT` 3 段；設定頁「已分享 1 首」 | stub log 01:23:07 |
| 伺服器收到的內容 | 5,000 B；搜尋歌名、檔名、使用者名稱、路徑：0 筆 | 指令輸出 |
| B 打開審譜 → 改音面板 | 「其他人的改法」顯示「開啟共享修正」；按下 → 同一個同意對話框 → 同意 | 內建瀏覽器 |
| B 認出同一首歌 | MP3 版：BER 0.011、時間差 −0.1 ms；3 段全部落在 B 的小節（0 段對不上） | `community/state.json` |
| B 的譜面 | 第 9、13、17 小節右上角出現人形圖示（「第 N 小節有其他人的改法（1 人）」） | `02-b-review-icons.png`、`05-bar-icon-closeup.png` |
| 第 17 小節 | B 的 MP3 轉譜在這一小節本來就和 A 不同 → 顯示「對方的原始轉譜和你的不同」 | `03-…`、`04-b-option-closeup.png` |
| B 點第 9 小節的圖示 → 套用 | 編輯器跳到第 9 小節；套用成一個修訂版 `replace_bar_notes`，音符來源 `human`+`shared`；面板顯示「目前就是這個改法」，圖示消失 | API、無障礙樹 |
| 復原 / 重做（工具列） | 復原回到模型的音、圖示回來；重做再套用 | API |
| 逐小節套用算一票 | B 的修正自動上傳後，第三個安裝看到第 9 小節 ×2 | 指令輸出 |
| 「套用多數人同意的改法」 | 第三個安裝 C（用 curl 帶一組新的 secret 呼叫 API）上傳與 A 相同的第 13 小節 → B 重新查詢後按鈕顯示「（1 小節）」；只套第 13 小節（2 人），第 17 小節（1 人）不動 | 無障礙樹 |
| 整批套用不算票 | B 再次自動上傳：只上傳第 9 小節；第三方看第 13 小節仍是 ×1 | 指令輸出 |
| A 在「設定 → 共享修正」刪除全部 | 替身 `DELETE /v1/shared` 204；A 的片段檔刪除；這首歌設為不共享 | stub log 01:26:09 |
| A 刪除後 B 重新查詢 | A 的 3 段都不見了，只剩 C 的一段；C 也刪除後 B 看到 0 段 | API |
| 原生殼首次啟動（改版前，scratchpad 的 `LOCALAPPDATA`） | 資料貢獻按「不同意」後出現共享修正對話框（人形圖示、繁中說明） | `07-native-share-consent.png` |
| 原生「設定 → 共享修正」 | 開關、說明；打開後寫入 `granted` | `08-native-settings.png` |

截圖用的狀態：A 刪除後又取消排除、重新上傳一次，讓 B 的畫面上有圖示。

實跑中發現並修掉：
- 「重新查詢」沒有重新認歌：還沒認出的歌一天只查一次，連手動也被擋住。改成手動重新查詢時立即再認一次。
- 改法預覽的音符條被等比縮放置中，沒有填滿寬度（`preserveAspectRatio="none"`）。

## 同意流程改版（2026-12-10，取代原本的 Q7）

使用者決定：不要跳兩次同意。啟動時只出現一個對話框，兩個勾選項目「資料貢獻（給模型訓練）」和「共享修正」預設都打勾，一個「確認」送出；
兩項各自存自己的同意狀態與版本號，設定頁仍是兩個開關。已回答過資料貢獻的人，因為多了共享這一項，下次啟動會再出現一次，資料貢獻照原本的選擇帶入。
Escape 或關閉視窗什麼都不存，下次再問。

- WebView：`gui/src/export/ContributionConsent.tsx` 的 `ConsentDialog` 改成合併版（每項一行說明，「詳細說明」展開完整同意文字）；
  `ShareConsentDialog` 只在審譜按「開啟共享修正」時出現，Escape 改成關閉不作答。
- 原生殼：`desktop/dialog_windows.go` 的對話框可以帶勾選項；只有一個按鈕時 Escape 不再對應那個按鈕（只關閉）。`desktop/contrib_windows.go` 問合併版，拿掉原本依序問的共享問題。
- 文案：`community.start*`（en、zh-TW）。

實跑（全新 guidev 設定檔 + 無頭 Edge；原生殼用 scratchpad 的 `LOCALAPPDATA` + mygo-automation）：

| 情境 | 結果 | 證據 |
|---|---|---|
| WebView 全新設定檔 | 一個對話框，兩項都打勾，只有「確認」 | `09-combined-consent.png` |
| 按 Escape | 對話框關閉，兩項仍是 `unset`；重新整理又出現 | CDP 輸出 |
| 取消「資料貢獻」→ 確認 | `contribution=declined`、`shared=granted`；重新整理不再出現 | CDP 輸出 |
| 已回答資料貢獻（declined）、共享修正未回答，重新啟動 | 同一個對話框再出現一次：資料貢獻未勾（帶入原本的選擇）、共享修正打勾 | `10-combined-consent-reopen.png` |
| 原生殼全新設定檔 | 一個對話框兩個勾選項都打勾；取消「共享修正」→ 確認 → `contribution=granted`、`shared=declined` | `11-native-combined-consent.png` |

原生殼沒有測 Escape（自動化送 Escape 時視窗關閉、不作答，與之前相同）；原生對話框沒有「按 Esc 下次再問」那一行說明。

## 部署（2026-12-10 已執行）

- D1 `bandscribe-shared`（APAC，id `cbeae18c-7985-4ba4-b52a-b5f2f33eecee`）已建立，`0001_shared.sql` 已套用到遠端。
- Worker `bandscribe-contrib` 已部署，版本 `cfb9cb5c-65a9-4040-9b86-0f99b0a0413a`，綁定 DB、BUCKET、LIMITER、KEY_IDS。
- 在正式網址跑 `server-check`（原檔 + MP3 128k，`SHARED_CHECK_PAUSE=3100ms`）：輸出與本機替身、`wrangler dev` 逐行相同
  （BER 0.011、時間差 −0.0001 s、2 人計數、3 人檢舉後隱藏、刪除、400／401）。
- 清掉測試資料：D1 刪除測試歌曲的 `songs`、`song_keys`，以及 `reports`；R2 刪除 `s/<測試歌曲>/fingerprint`（兩個測試 owner 的片段由 server-check 自己透過 DELETE API 刪除）。清完後五張表都是 0 筆。

## 部署步驟（之後重新部署用）

```
cd tools/contrib/worker
npm install
npx wrangler d1 create bandscribe-shared                 # 把印出的 database_id 填進 wrangler.jsonc 的 d1_databases
npx wrangler d1 migrations apply bandscribe-shared --remote
npx wrangler deploy
```

部署後在正式網址跑一次 `go run ./tools/shared server-check https://bandscribe-contrib.kidneyweakx.workers.dev/v1/shared <ffmpeg> <原檔> <MP3>`
（設 `SHARED_CHECK_PAUSE=3100ms`），再用 `wrangler d1 execute bandscribe-shared --remote --command "DELETE FROM …"` 清掉測試資料、
`wrangler r2 object delete` 刪掉 `s/<song>/…`。封鎖某人：`INSERT INTO blocked (owner, reason, created) VALUES ('<owner>', '…', date('now'))`。



## 沒有驗證到的

- A 的 3 個修改是呼叫審譜編輯器用的同一個 API，不是在畫面上點出來的；B 端的圖示、套用、復原、重做、多數決是在畫面上點的。
- 內建瀏覽器的窗格在這次工作階段是隱藏的，截圖會被裁切，所以截圖改用無頭 Edge 重開同一個畫面拍；檢舉按鈕只在階段 2 用 API 驗證，沒有在畫面上點。
- 原生殼：首次對話框與設定開關有實跑；撤回時「也請伺服器刪除？」與「刪除所有已分享的修正」沒有在原生殼點過（WebView 有）。
  以自動化按 Escape 關掉原生共享對話框時，視窗關閉但沒有記錄答案（下次啟動再問，不會變成同意）；資料貢獻的原生對話框是同一套程式。
- 原生殼實跑時視窗出現在實際桌面上。前兩次啟動在沒有任何自動化指令時，兩個問題在 3 秒內都被答成「同意」；之後完全不操作、觀察 15 秒則一直維持未回答。判斷是桌面上的實際點擊，不是程式自己同意，但沒有辦法完全排除。
- 「轉譜完成時查詢」靠背景 worker（每 5 分鐘），不是轉譜流程本身觸發；這次轉完剛好被 worker 立刻掃到。
- Worker 已部署，正式網址只跑過 `server-check`，還沒有用真的 App 對正式網址跑一次兩台安裝的流程。D1 的 `reports` 查詢結果只看到「3 人後隱藏」生效，沒有逐列印出。
- 英文介面只通過 `node tools/i18n/check.mjs`（鍵與佔位符一致、英文無 CJK），沒有截圖。
- 只測了一首歌（Neo-Aspect）與兩種失真（MP3、開頭延遲）；更大的時間伸縮、不同母帶版本、現場版沒有測。

## 驗證指令

`go build ./...`、`go vet`（shared / scoreops / gui / pipeline / desktop / tools）、`go test ./internal/shared ./internal/contrib ./internal/scoreops`、
`node tools/i18n/check.mjs`（2152 鍵 zh-TW、2200 en，含 `_one`）、Worker `npx tsc --noEmit`、`gui/` 的 `npm run build`：全部通過。
