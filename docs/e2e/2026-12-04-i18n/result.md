# 繁體中文／English 雙語介面

BandScribe 的原生殼（`desktop/`）、WebView 頁面（`gui/src/**`）、API 錯誤訊息（`internal/gui`）和匯出／PDF 介面，現在都從同一份字典取字。設定裡可以切換語言，預設跟隨 Windows 的顯示語言，選擇會記住。

## 做法

| 問題 | 決定 | 理由 |
| --- | --- | --- |
| 字典放哪 | `internal/i18n/locales/{zh-TW,en}/<namespace>.json`，平的 `"key": "text"` | Go 用 `//go:embed` 讀，WebView 用 `import` 讀同一批檔案，兩邊不會不同步 |
| 分成幾個檔 | 每個功能區一個 namespace（common、app、review、corrections、editors、scoreio、export、shared、desktop、api；其他 session 之後又加了 timeline、playalong、arrange、chords） | 很多 session 同時改，各自的 namespace 檔不容易互相覆蓋 |
| 呼叫方式 | WebView：`t('review.saveDone', { n })`（key 有型別檢查），句中有元素用 `tn()`。原生殼：`tr("desktop.key", "n", 3)`。API：`apiError(status, "api.key")`／`apiErrorf(...)`，較深層的錯誤用 `i18n.New(...)` | 一個 key 對一句完整的話，佔位符 `{name}`；英文單數另加 `key_one` |
| 語言從哪來 | 原生「設定」的「語言」選單（跟隨系統／繁體中文／English），存在 `settings.json` 的 `language`；空字串表示用 `GetUserDefaultUILanguage`（任何中文都對到繁中，其他語言對到英文） | 一個地方決定 |
| WebView 怎麼知道 | 面板網址帶 `?lang=`，面板狀態也帶 `Lang`；切換時 `setLang()` 讓整頁重新渲染，不重新載入，所以審譜草稿不會丟。瀏覽器版在「關於」頁有自己的選單（存在 localStorage） | 不重新載入就不會丟掉未儲存的編輯 |
| API 錯誤怎麼翻 | WebView 寫入 `bandscribe-lang` cookie，原生殼送 `X-BandScribe-Lang` header；server 把語言寫進 `Content-Language`，`writeError` 依它翻譯 | 不用改 30 個 `writeError` 呼叫點的簽名；沒有對應 key 的純文字錯誤照原樣送出，舊程式不會壞 |
| 資料裡的中文 | 樂器目錄、鼓件名稱、cuBLAS 名稱在 API 邊界依穩定 id 換成英文，儲存格式不變 | 專案檔和設定檔不受語言影響 |
| 繁中用字 | 保留原文，沒有改寫 | 這次只搬字串，不改內容 |
| 檢查工具 | `node tools/i18n/check.mjs`：比對兩種語言的 key 和佔位符，並確認英文裡沒有 CJK。`tools/i18n/cjk-scan.js`：掃描畫面上的文字和 title／aria-label／placeholder | 給之後加字的 session 用 |

字典共 2075 個 key（zh-TW），英文 2118 個（多出的是 `_one` 單數形）。

## 端到端實測

### WebView（瀏覽器，guidev 在 :8781，專案是複製到 scratchpad 的兩首歌）

英文介面下對每一頁跑 CJK 掃描（畫面文字加上 title、aria-label、placeholder、alt）：

| 頁面 | 進階關 | 進階開 |
| --- | --- | --- |
| 音檔轉譜（首頁）、批次轉譜、匯入樂譜 | 0 | 0 |
| 轉譜設定（含展開的進階區塊） | 0 | 0 |
| 處理進度（含模型耗時表） | 0 | 0 |
| 審譜（兩首歌） | 0 | 0 |
| 審譜面板：檢視、編輯音符、選區、對齊、歌曲、技巧與記號、練習、匯出／另存 | — | 各 0 |
| 分軌、匯出（含執行紀錄）、音訊模型、關於（含模型授權表、資料貢獻） | 0 | 0 |

- 第一輪掃描找到 1 個問題：審譜軌道列 tooltip 用了日文中點「・」當分隔符。已改成 `review.trackTip`，英文用「 · 」。
- 「strict」原本是寫死的英文標籤，改成 `app.strictLabel`。
- 「關於」頁的進階模式按鈕原本是灰底的小按鈕，和新的語言列並排時很突兀，兩列改成一樣寬的平面列。
- 語言切換：在「關於」選 English，畫面立即變成英文，`<html lang>` 和 cookie 同步更新，重新載入後仍是英文。同一個分頁送 `POST /api/scores/catalog {"query":""}`，回應是 `Enter 1 to 120 characters to search for scores.`。
- 預設跟隨系統：這台電腦是 zh-TW，沒有存過選擇時開出來是繁中。

截圖：`web-en-*.jpg`（home、batch、import、settings、progress、review、review-edit、stems、export、models、about）和 `web-zh-*.jpg`（home、review、settings、stems、export、about）。

### 原生殼（`go build -tags e2e` 加 `mygo-automation`，用 scratchpad 的 APPDATA，不碰真的 settings.json）

以英文啟動，對每一頁取完整快照，再 grep CJK：

```
home: 16 elements, 0 CJK
instruments: 35 elements, 0 CJK
instruments-expanded: 42 elements, 0 CJK
models: 37 elements, 0 CJK
settings: 73 elements, 0 CJK
song-review（側欄＋面板外框）: 16 elements, 0 CJK
export: 41 elements, 0 CJK
```

- 第一次啟動先跳出資料貢獻同意視窗，英文版見 `native-en-consent.png`。
- 第一輪找到 1 個問題：模型頁的「NVIDIA cuBLAS 13.2.1.1（GPU 加速）」名稱寫死在 `pipeline`。已改成 pipeline 只給名稱，API 依請求的語言加上 `api.cublasName`。
- 切換語言：在設定把「Language」改成「繁體中文」，整個殼立即變成繁中，`settings.json` 存成 `"language": "zh-TW"`；重新啟動後仍是繁中。再切回 English 時，原本快取的模型清單還是舊語言，所以改成切換語言時清掉模型和環境檢測的快取（`desktop/prefs_windows.go`）。改完後模型頁會跟著切換，兩個方向都實測過。

截圖：`native-en-*.png`（home、instruments、instruments-expanded、models、settings、export、consent）和 `native-zh-*.png`（home、instruments、models、settings）。

## 沒有驗證到的

- 原生殼內嵌的 WebView：`mygo-automation` 的截圖和 `eval` 都拿不到內嵌 WebView 的內容（截圖是白的），computer-use 也找不到這個測試版程式，所以沒有直接看到原生殼裡的審譜頁。它載入的是同一份 `gui/dist`，語言由網址 `?lang=` 和面板狀態 `Lang` 傳入，這條路徑只檢查了程式碼；頁面本身在瀏覽器裡已經兩種語言都看過。
- `npm run build`：一度卡在另一個 session 還沒完成的 `PlayAlong.tsx` 型別錯誤；對方修好後，主工作樹重跑 `npm run build` 通過。`go build ./...` 通過。
- 匯出的 PDF 內文、鼓組 API、伴奏與匯入的錯誤回應：只確認會照請求語言出字並能編譯，沒有逐一觸發。
- 其他 session 新加的 namespace（timeline、playalong、arrange、chords）由它們自己維護，英文掃描時沒有發現遺漏。
- 仍會送出中文、但不在這次範圍內的：`internal/arrange` 的報告文字和 `scoreops` 的部分錯誤字串，在英文介面下觸發時仍是中文。
