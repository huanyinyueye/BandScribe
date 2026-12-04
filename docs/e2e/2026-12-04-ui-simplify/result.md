# 精簡介面：以圖示為主的外框、顯示開關、首次繪製（2026-12-04）

Kidney 要求：畫面回到「匯入音檔 → 轉譜」一件事，文字換成 SVG 圖示和提示，新功能預設開啟但可以隱藏，啟動和首次畫面要快，不刪任何功能。審譜的改音、儲存、匯出流程後來交給 `review-ux` session（見 `../2026-12-04-review-save-export/`），這份只涵蓋外框、首頁、原生頁面和顯示開關。

## 決定（依 Kidney 的規則自己用 grilling 決定，沒有停下來等選擇）

| 問題 | 決定 | 理由 |
| --- | --- | --- |
| 三個 mockup（`mockups.html`）選哪個 | A「文件工具列」 | 和現有版面最接近、風險最小；B 的點音浮動工具列要重做 alphaTab 點選，C 多了一層模式切換 |
| 顯示開關放哪 | 審譜工具列原本的 👁 顯示選單底下；分軌頁標題旁一個波形開關 | 不新增按鈕，Kidney 已經知道 👁 是顯示 |
| 開關有哪些 | 鋼琴捲簾、捲簾下的錄音波形、時間軸波形、分軌波形、練習工具 | 程式裡沒有獨立的「旋律／奏法列」；捲簾下的錄音波形就是那一列 |
| 記在哪 | `localStorage` 的 `bs.show`（`gui/src/shared/show.ts`），預設全開 | 桌面版 WebView2 每個 Windows 使用者一份，不需要改 API |
| 原生頁面的長清單 | 設定頁的「環境檢測」「模型與授權」預設收起 | 平常用不到，打開一次就看得到 |

## 改了什麼

- **WebView 外框（瀏覽器版）**：頂部 10 個文字分頁改成圖示，名稱放在 tooltip；版本號移到「關於」的 tooltip。
- **首頁**：「第一次轉譜」三步驟、副標題、「匯入 PDF 或現成樂譜」按鈕收成標題旁的 ⓘ 與三個圖示（批次、開啟樂譜、音訊模型）。拖放區是唯一的大元件。匯入後只有一個「開始轉譜」主按鈕，設定收在 slider 圖示；參考譜收成一行圖示。最近專案的狀態改成圖示。
- **轉譜設定**：低信心門檻移進「進階」摺疊區。
- **顯示開關**：`shared/ShowSwitches.tsx`。鋼琴捲簾從「預設關」改成「預設開」。
- **分軌頁**：信心色帶的三段文字說明改成色塊 tooltip 加一個 ⓘ；「套用修正並重跑後段流程」縮成「重跑」，說明放進 ⓘ。
- **原生 樂器頁**：「儲存設定／放棄變更」只在有修改時出現，放棄改成圖示。
- **原生 模型頁**：「申請模型存取」「讀取權杖說明」「驗證」改成圖示按鈕（tooltip 帶名稱）。
- **原生 設定頁**：說明句子收進版本旁的 ⓘ；兩個長清單可摺疊。
- **首次繪製**：`gui/index.html` 內嵌主題底色和 CSS 幾何 loader，JS 載入前不會閃白。啟動只載 `main` 和 runtime；審譜（alphaTab）原本就延後載入。

## 實際跑過的

用 `.cache/guidev/guidev.exe`（scratchpad 的專案複本，port 8769）在內建瀏覽器 1440×900：

1. 從 Trust in you 剪 30 秒 FLAC，用拖放區同一個上傳 API（`POST /api/projects`）匯入 → 首頁出現新歌，只有一個「開始轉譜」（`web-song-imported.jpg`）。
2. 按「開始轉譜」用預設值 → 處理頁逐段進度（`web-transcribing.jpg`），約 5 分鐘後完成，寫出 `input.gp`、`.gp5`、`.mid`、`.musicxml`。
3. 開啟審譜 → 鋼琴捲簾預設顯示（`web-review-new-song.jpg`）。
4. 顯示選單：關掉鋼琴捲簾和時間軸波形，兩者都從頁面消失，`bs.show` 寫入 `{"roll":false,…,"timeline":false}`；重新整理後仍是關的（`review-show-on.jpg` → `review-show-off.jpg`）。
5. 分軌頁波形開關：6 個波形 canvas → 0 → 6。

原生頁用 `go build -tags e2e` 加 `mygo-automation` 截圖：`native-*-before.jpg` / `native-*-after.jpg`（模型、設定）、`native-instruments-before.jpg`、`native-home.jpg`。

`go build ./...` 和 `gui/` 的 `npm run build` 都通過。

## 第二輪：進階模式、一個下載動作、儲存位置

Kidney 追加三點：下載畫面一個需要只留一個按鈕，可選擇存放位置；設定分成簡單（建議設定）和「進階模式」；字串集中好讓之後做英文。

| 問題 | 決定 | 理由 |
| --- | --- | --- |
| 進階模式放哪、預設 | 原生「設定」一個開關，預設關；存在 `%APPDATA%\BandScribe\settings.json`，隨面板狀態（`Advanced`）傳給 WebView。瀏覽器版放在「關於」 | 一個地方決定，WebView 不另做一份 |
| 簡單模式藏什麼 | 側欄的「樂器」「模型」、歌曲卡片的模型設定、審譜的「選區」「對齊」、設定頁的環境檢測與授權、匯出頁的逐檔清單與執行紀錄、處理頁的模型耗時表 | 都是少用但強的功能；模型在第一次轉譜時會自動下載，不需要先進模型頁 |
| 哪些位置可以選 | 「模型與引擎」（模型快取，PDF 辨識引擎也在裡面）和「匯出」 | 這是會佔空間或使用者要找的檔案。模型位置透過既有的 `BANDSCRIBE_MODEL_CACHE` 在程式啟動前設定，不用改 API；換位置下次啟動生效，舊檔不搬 |
| 匯出怎麼變成一個動作 | 原生：選格式＋「匯出」，直接寫到匯出資料夾的「歌名」子資料夾，不再跳存檔對話框；Guitar Pro 會帶上審譜已儲存的修改。瀏覽器版：選格式＋「下載」 | 一個需要一個按鈕；位置在旁邊可以改 |
| 模型頁 | 一行狀態＋一個「下載基本模型／驗證並準備」，資料夾一行；其他模式與明細只在進階模式 | 原本有三段說明加四個按鈕 |
| i18n | 新字串集中在每個元件的一張表：`prefsText`、`exportText`（Go），`TEXT`（App.tsx、ModelSetup.tsx），`SHOW_ITEMS`（show.ts） | 之後的英文 session 一個檔案一張表就能換 |

實際跑過（原生 e2e build，設定檔指向 scratchpad 的匯出資料夾）：

- 簡單模式側欄只有「轉譜」「設定」（開歌後多審譜、分軌、匯出）；打開進階模式後多出「樂器」「模型」，設定頁多出環境檢測與授權，`settings.json` 變成 `"advanced": true`，關掉後回到 `false`（`native-settings-simple.jpg`、`native-settings-advanced.jpg`）。
- trust-clip 按「匯出」（Guitar Pro 8）→ `exports\trust-clip\trust-clip.gp`，57,837 bytes，頁面顯示「已存到 …」（`native-export-done.jpg`）。
- 設定頁的模型位置會讀出實際快取 `C:\Users\kidney\.cache\bandscribe\models（預設）`。
- 瀏覽器：匯出頁只剩格式＋下載，下載連結回 200、57,837 bytes、檔名 `trust-clip.gp`（`web-export-simple.jpg`）；簡單模式審譜沒有選區與對齊，在「關於」打開進階模式後兩個按鈕出現，關於頁多出 2 個區塊。

測完已刪掉測試用的 `settings.json`。測試時跳出 contribution session 的同意對話框，我按了「不同意」，它寫入的 `contribution\state.json` 也已刪掉，所以 Kidney 之後仍會被問一次。

## 沒有驗證的

- 「更換位置」的資料夾選擇對話框沒有實際點選（自動化無法操作系統對話框）；換模型位置後重新啟動、改用新資料夾下載也沒有跑。
- 原生匯出頁只實際匯出 Guitar Pro；MIDI、MusicXML、GP5 走同一段程式但沒有逐一點過。這首沒有審譜修改，所以「帶上已儲存修改」那條路徑沒有跑到。
- 練習伴奏、PDF、分譜的下載在審譜的匯出選單（review-ux 的範圍），這輪沒動。

- 改音 → 儲存 → 匯出 PDF／GP 由 `review-ux` 負責，不在這份。
- 原生視窗裡的 WebView 在自動截圖中是白的，所以顯示開關只在瀏覽器裡驗證，沒有在真 WebView2 內看過。原生歌曲卡片在新歌轉譜完成後的樣子沒截到（自動化時視窗被縮小）。
- 原生樂器頁的修改後狀態沒有截圖；只有 build 和程式碼檢查。
- 「殼先出現」的原生啟動順序屬於 `server-perf` 的 `desktop/main_windows.go`，這裡只處理 WebView 的首次繪製，沒有量啟動時間。
- 模型頁兩個外部連結現在是同一個圖示，只靠 tooltip 區分。
