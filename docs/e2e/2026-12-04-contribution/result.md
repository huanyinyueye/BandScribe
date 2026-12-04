# 資料貢獻（使用者改譜 → 模型訓練資料）— 設計與實跑結果

計畫與自我拷問紀錄（14 題，全部採建議答案）：[plan.md](plan.md)。下面是最後定案的設計，與 plan 不同的地方另外標出。

## 定案設計

### 送什麼（bundle schema 1，JSON → gzip → 封裝）

只送**使用者改過的小節**（任一軌的音和模型原本的不同）：

- 每小節：拍號、BPM、長度、拍點（相對小節起點）、每個改過的軌：模型原本的音（含 conf）、改好的音
  `[pos_q, dur_q, pitch, string, fret, voice, techniques(, conf)]`。
- 每個（小節, 軌）附**分軌的半音頻譜**：20 fps、MIDI 24–108 共 85 格、80 dB 範圍、**4-bit**（每格 5.3 dB）兩格一 byte。
  純 Go、單次 CPU 計算（4096 點 FFT），不用模型。沒有相位、50 ms 時間解析度，無法還原錄音。
- 歌曲：小節數、改過的小節數、改過的軌（id、family、kind、調弦、capo）。
- `app_version`、`consent_version`、各模型版本字串、`revision`、`created`（只有 UTC 日期）。
- `contribution_id = HMAC-SHA256(install_secret, base_score_sha256)[:16]`：同一台電腦同一首歌固定（伺服器只留最新版），
  不同安裝無法串連。`owner_hash = SHA-256(install_secret)`，刪除時驗證用。
- **不送**：錄音、分軌、歌名、檔名、路徑、`meta`、歌詞、帳號或電腦名稱。實測伺服器收到的 JSON 搜尋 `title`、歌名、
  `input.wav`、使用者名稱：0 筆。

### 大小

- 頻譜預算：每首 40 KB（打包後）；超過的小節只帶音符。單包硬上限 256 KB。
- 實測（同一首 4:01 的歌）：改 1 小節 → **2.9 KB**（加密後）；改 61 小節 → **46–47 KB**（其中 29 小節附頻譜）。
- 與 plan 的差異：plan 是 8-bit、最多 48 小節。實測 61 小節是 171 KB（頻譜佔 135 KB、壓不太動），所以改成 4-bit + 位元組預算。

### 加密與完整性

- HPKE（RFC 9180）base mode：DHKEM(X25519, HKDF-SHA256) + HKDF-SHA256 + AES-256-GCM，用 Go 1.27 標準庫 `crypto/hpke`，
  無新相依。`info = "bandscribe-contribution/1 " + key_id`。
- 封包：`"BSC1" | u8 len | key_id(16 hex) | enc(32) | ciphertext`。AEAD 保證完整性；key_id = SHA-256(公鑰) 前 8 bytes，可換鑰。
- 公鑰寫在 `internal/contrib/service.go` 的 `PublicKey`（key id `bba79170bfaf24ec`）。
  **私鑰在 `C:\Users\kidney\.bandscribe-contribution-key\production-private.key`**（不在 repo，ACL 只給 kidney）。
  請移到接收伺服器上保管；遺失就無法解開任何貢獻。
- TDD（`internal/contrib/envelope_test.go`）先列失敗情境再寫：正確金鑰可開、別把金鑰打不開、改任一 byte（標頭/中段/尾端）失敗、
  截斷（0/3/4/5/12/40 bytes）失敗、magic 錯誤失敗、壞公鑰拒絕、解壓超過 4 MB（gzip bomb）拒絕、非 gzip 拒絕。

### 同意

- 狀態 `unset | granted | declined` + `consent_version`，存在 `%APPDATA%\BandScribe\contribution\state.json`
  （`BANDSCRIBE_CONTRIBUTION_DIR` 可改）。預設不分享。
- 第一次啟動問一次：原生殼用自己的對話框（Escape／「不同意」= 拒絕；關掉不回答則下次再問），瀏覽器殼用 WebView 對話框（焦點在「不同意」）。
  同意文字改版（`ConsentVersion` +1）會再問。
- 繁中 + English 同意文字：`gui/src/export/ContributionConsent.tsx`（WebView）、`desktop/contrib_windows.go`（原生，較短）。

### 何時送、怎麼送

- 背景 worker 每 5 分鐘（及同意／佇列變動時）掃描：改譜修訂版比上次貢獻新、且 10 分鐘沒再編輯的歌 → 建包、封裝、進佇列
  `contribution/queue/<id>.bsc`。匯入的樂譜（不是模型轉出的）和正在重跑的歌不參與。
- 送出：`POST UploadURL`，`application/octet-stream`，只允許 HTTPS（`BANDSCRIBE_CONTRIBUTION_URL` 可覆寫，HTTP 只允許本機）。
  失敗退避 1 分鐘 → 6 小時；離線時留在佇列；每天最多 20 份；同一時間只有一個 flush（修掉實跑發現的重複上傳）。
- `UploadURL` = `https://bandscribe-contrib.kidneyweakx.workers.dev/v1/contributions`（見下方「接收端：Cloudflare Worker + R2」）。
  設成空字串則只在本機建加密包、可匯出 `.bsc`。
- 審譜「匯出 → 貢獻改過的小節…」：這首歌的分享開關、會送出的小節數與大小、**完整 JSON 內容**（實際會封裝的那份）、「立即加密並送出」。

### 查看與刪除

- 設定（WebView 的「關於」頁、原生「設定」）列出已分享的歌（歌名只存在本機）、小節數、大小、狀態；可匯出 `.bsc`、刪單首、全部刪除。
- 刪除：本機加密包刪掉；已送出的發 `DELETE /v1/contributions/{id}`（全部則 `DELETE /v1/contributions`），
  `Authorization: Bearer <install_secret>`；離線時標「等待刪除」並重試。**刪除的歌會設為不分享**（與 plan 不同：實跑發現刪除後
  worker 下一輪又把同一首送出去）。
- 關閉分享：未送出的佇列清空；若有已送出的，詢問是否一併請伺服器刪除（WebView 與原生都有）。

### 接收端：Cloudflare Worker + R2（2026-12-04 加上）

- `tools/contrib/worker/`：Hono（4.13.19）寫的 Worker，部署在 kidneyweakx 的 Cloudflare 帳號，名稱 `bandscribe-contrib`，
  R2 bucket `bandscribe-contributions`。部署：`cd tools/contrib/worker; npm install; npx wrangler deploy`。
- **Cloudflare 上沒有私鑰**：Worker 只檢查大小（≤256 KB）、`BSC1` 標頭、金鑰 id（`KEY_IDS` 變數），然後原封不動存進 R2。
- 上傳與刪除都帶 `Authorization: Bearer <install_secret>`；Worker 取 SHA-256 當擁有者，物件鍵 `c/<owner>/<contribution_id>.bsc`，
  同一首歌重送會覆蓋（只留最新版）。上傳另帶 `X-Contribution-Id`。每個 IP 每分鐘 20 次（Cloudflare 內建限流）。
- 解密在本機：把 R2 的 `c/` 下載到資料夾後 `go run ./tools/contrib open-dir <私鑰> <資料夾> <輸出>`；
  包內的 `owner_hash`／`contribution_id` 與存放路徑不符的會跳過（防止有人冒用路徑塞垃圾）。
- 換鑰：先把新 key id 加進 `wrangler.jsonc` 的 `KEY_IDS` 並部署，再改 App 的 `PublicKey`。

### 伺服器 API（Worker 實作；`tools/contrib serve` 是同規格的本機替身）

| 方法 | 路徑 | 行為 |
|---|---|---|
| POST | `/v1/contributions` | bearer + `X-Contribution-Id`（32 hex）；body = 封包（≤256 KB，標頭與 key id 正確）；存 `c/<owner>/<id>.bsc`；回 `201 {"receipt": sha256(封包)}`。壞包 400（客戶端標「伺服器拒收」不再重送），缺 bearer 401，太大 413，429/5xx 會重試。 |
| DELETE | `/v1/contributions/{id}` | bearer → `owner = sha256(base64url_decode(bearer))`，刪 `c/<owner>/<id>.bsc`；`204`。 |
| DELETE | `/v1/contributions` | 刪該 owner 的全部；`204`。 |

開發工具：`go run ./tools/contrib keygen <key>`、`open <key> <bundle.bsc>`（解密印 JSON）、`serve <key> <addr> <dir>`、`open-dir <key> <dir> <out>`。

## 實跑（2026-12-04）

環境：本 repo 的 guidev 組建（`.claude/launch.json` 的 `guidev-contrib`，port 8775）指向 scratchpad 的專案複本
`55fa409a291e5c89`（12 Song I am.，124 小節，6 軌）；全新空白的貢獻資料夾；測試金鑰；`tools/contrib serve` 在 127.0.0.1:8776；
內建瀏覽器 1440×900。原生殼用 `go build -tags e2e ./desktop` + `mygo-automation` 截圖。

| 步驟 | 結果 | 證據 |
|---|---|---|
| 全新設定檔開啟 | 首次同意對話框出現，`ask=true` | `01-consent-first-run.jpg` |
| 按「不同意」 | `consent=declined`；重新整理不再詢問；`POST …/contribution` 回「還沒有同意分享資料。」；伺服器 0 筆 | API 輸出 |
| 在審譜改音（第 5 小節刪 A2、C4 的格 1→2，自動儲存） | revision 2；仍 0 筆佇列 | `03-correction-bar5.jpg` |
| 貢獻面板（未同意） | 顯示未同意＋本機預覽：1 小節（guitar）、約 2.9 KB | `02-declined-song-panel.jpg` |
| 面板內同意 → 看完整內容 → 立即加密並送出 | 「第 2 版：已送出（2.9 KB）」；替身伺服器解密存檔；內容正確（刪掉 45、60→61），無歌名/檔名 | `04-accepted-sent.jpg`、stub log |
| 設定頁 | 列出 12 Song I am.、1 小節、2.9 KB、已送出 | `05-settings-shared.jpg` |
| 匯出 `.bsc` → `contrib open` | 2930 bytes，`BSC1` 標頭，測試私鑰解得出；正式私鑰：`envelope is for key "576da6cefe1e4030", not this one`；翻轉 1 byte：`cipher: message authentication failed` | 指令輸出 |
| 關閉分享 → 「刪除已送出的資料」 | 伺服器 `deleted 1 contribution(s)`；本機佇列與紀錄清空 | `06-…`、`07-revoked-deleted.jpg` |
| 伺服器離線時送出 | 佇列保留、`last_error` dial 失敗、下次重試時間 +1 分鐘 | API 輸出 |
| 伺服器回來 → 立即送出 | `sent`，伺服器收到 | stub log |
| 不分享這首 | 「這首歌已設為不分享。」 | API 輸出 |
| 自動：編輯已超過 10 分鐘，喚醒 worker | 沒按任何按鈕就加密送出 | stub log 17:13:59 |
| 刪除後再喚醒 worker | 不再送出（修正後） | stub log |
| 無上傳網址（正式預設） | `server_ready=false`、狀態 queued、用**正式金鑰**封裝；匯出後用正式私鑰解得開；伺服器 0 筆新增 | 指令輸出 |
| 重度修改（61 小節） | 建包 0.8 秒；加密後 47.5 KB（29 小節附頻譜） | 指令輸出 |
| 原生殼首次啟動 | 對話框（鎖頭圖示、繁中說明）；「不同意」→ declined；全新設定檔再開 →「同意」→ granted | `08-native-consent.jpg` |
| 原生「設定 → 資料貢獻」 | 開關、伺服器未啟用的說明；開關切換寫入 state.json | `09-…`、`10-native-settings-granted.jpg` |

實跑中發現並修掉：同時兩個 flush 造成同一包上傳兩次；刪除後 worker 重送；對話框在 `.app` 裡定位錯誤（改用 portal）；
原生鎖頭圖示缺漏；預覽 JSON 的 id 與實際送出的不同。程式審查（/code-review high）另修：撤回同意時進行中的 flush 仍可能上傳、
原生設定卡不會刷新、伺服器拒絕刪除被誤標為「拒收」、頻譜預算用完後仍在計算、UI 檔案改放 `gui/src/export/`、原生撤回也詢問刪除。

驗證指令：`go build ./...`、`go vet`（contrib / gui / desktop / tools）、`go test ./internal/contrib`、`npm run build`（gui/）皆通過。

### Worker + R2 實跑

| 步驟 | 結果 |
|---|---|
| 本機 `wrangler dev`（模擬 R2）+ App 上傳 | R2 出現 `c/<owner>/<id>.bsc`（45,983 B）；下載後 `open-dir` 解得開 |
| 同一首再送 | 仍只有 1 個物件（覆蓋） |
| 把檔案放到別的 owner 資料夾 | `open-dir` 跳過：bundle does not match its owner or id |
| 刪單首／全部 | 物件數 0 |
| 連打 25 次 | 第 17 次起 429 |
| 部署到 `bandscribe-contrib.kidneyweakx.workers.dev` | 無 bearer → 401；壞封包 → 400 |
| 全新設定檔、不加任何覆寫（正式網址＋正式金鑰）→ 同意 → 送出 | `sent`，45,986 B；`wrangler r2 object get --remote` 取回，用正式私鑰 `open-dir` 解出 rev 62、61 小節 |
| App 刪除全部 | R2：`The specified key does not exist.`（測試資料已清掉，bucket 為空） |

## 沒有驗證到的

- 從 R2 批次下載整個 `c/`：目前用 `wrangler r2 object get` 逐一取；量大時要建一個 R2 唯讀 API token（S3 相容，可用 rclone）。
- 每日 20 份上限只在程式碼裡，沒有實際打滿。
- 原生殼的「刪除所有貢獻」、撤回時的刪除詢問、5 秒刷新：有組建，沒有用 automation 點過（WebView 版的同樣流程有實跑）。
- 頻譜是否足以讓模型學到東西：還沒有訓練端可以驗證，伺服器上線、資料累積後才能評估。

## 檔案

- Go：`internal/contrib/`（envelope、bundle、service）、`internal/gui/contribution_windows.go`（取代舊的原始錄音 ZIP 路由）、
  `tools/contrib/`、`desktop/contrib_windows.go`；小改：`internal/gui/server_windows.go`（欄位＋一行路由）、
  `desktop/models_windows.go`（設定頁一行）、`desktop/app_windows.go`（啟動一行）、`desktop/dialog_windows.go`（可調高度）。
- WebView：`gui/src/export/ContributionConsent.tsx`、`ContributionSettings.tsx`、`SongContribution.tsx`、`contributionApi.ts`、
  `contribution.css`；刪除 `ContributionExport.tsx`；小改：`gui/src/app/App.tsx`（對話框＋關於頁一行）、
  `gui/src/review/ScoreView.tsx`（面板元件與選單文字）。

## 介面語言（2026-12-04，接上 i18n `10b2d42`）

- WebView 的同意對話框、設定卡、審譜貢獻面板改用 `t('export.contrib…')`；原生卡用 `tr(…)`（重用 `export.*`，原生專用的在 `desktop.contrib…`）；
  API 錯誤改成 `api.contrib…` 鍵。同意文字跟著介面語言切換，拿掉原本的「中文／English」切換鈕。
- 實跑（HEAD + 這次修改的乾淨 worktree）：`?lang=en` 首次對話框與設定卡為英文（`11-consent-en.jpg`、`12-settings-en.jpg`）；
  同一個 API 錯誤在 `bandscribe-lang=en` 回 `Sharing has not been agreed to.`，`zh-TW` 回 `還沒有同意分享資料。`；
  `node tools/i18n/check.mjs` 96/96 鍵、`go build ./...`、`tsc`、`vite build` 通過。原生殼的英文沒有截圖。
