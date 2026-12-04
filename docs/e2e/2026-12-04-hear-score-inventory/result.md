# hear-score 盤點：審譜工具、PDF、logo 與左上角（2026-12-04）

Kidney 要求用 Codex 盤點 [hear-score](https://github.com/LiRenTech/hear-score)，加強審譜工具和 PDF 轉換，並整理 logo 與左上角。Codex（`codex exec -s read-only`）的盤點全文在 `codex-inventory.md`。hear-score 的功能（piano roll、分軌波形等）由另一個 session 另外實作，記錄在 `../2026-12-04-hear-score-features/`。

## Logo 與左上角

- 吉祥物：先做了 4 個黑底方向（`logo-candidates.png`），Kidney 選了戴耳機的貓。第一版缺左耳、左上有污點，所以用參考圖重新產生，選最乾淨的 cat_3。之後依要求改成紫色，三種紫放在 `logo-purple-options.png`，採用 a（#a77bff，和 app 的薰衣草主色相同）。
- 一張圖用在所有地方：`desktop/icon.png`（視窗、工作列、系統匣）、`BandScribe.ico` 與 `.syso`（256–16 px，32 px 以下改用頭部特寫）、`gui/public/logo.png`、`favicon.png`。刪掉 `icon.svg` 和兩個舊的向量 logo。各尺寸放在 `logo-sizes.png`。
- 原生 rail：左上的貓可以點擊回到首頁，hover 和按下時有彈簧縮放，tooltip 會顯示版本。開啟歌曲後，歌名顯示在審譜、分軌、匯出這幾頁的入口上方。用 e2e 版加 `mygo-automation` 實測：點貓後回到首頁，歌曲卡片也出現了（`rail-logo.png`，WebView 在自動截圖裡是白的）。
- WebView 頂欄：「貓＋BandScribe」可點，回到首頁。歌名改成按鈕，點了會開審譜；轉譜中顯示百分比，審譜有未儲存修改時顯示一個點。在瀏覽器實測過點擊與 tooltip。

## 審譜工具

在瀏覽器（1400×900，01 - OP - Trust in you 的複本）實測：

| 項目 | 之前 | 之後（實測） |
| --- | --- | --- |
| 點和弦裡的某個音 | 永遠選到最高音 | 第 17 小節和弦依序點 5／6／3，改音編輯器分別選到 5／6／3（alphaTab `noteMouseDown`，`includeNoteBounds`） |
| 在 TAB 編輯器移音 | 只能用 Shift＋方向鍵 | 可以拖曳：6 品往上一弦、往右拖，變成 1 品（音高不變），位置往右。Ctrl+Z 一步還原。拖到小節尾時會縮短時值，不會被推回去 |
| 播放時手動捲動 | 會被拉回游標 | 滾輪捲到 6000 後，播放 2.5 秒仍停在原處，並出現「回到播放位置」按鈕；按下後回到播放中的小節（1023）並恢復跟隨 |
| 縮放 | 畫面跳到別處 | 放大兩級，第 86 小節仍在畫面中段（scrollTop 從 8000 自動調到 13245） |

## PDF 匯出

- 根本原因：每個音樂符號每出現一次，就把 Bravura 的整段外框寫一次。改成每個字形定義一次（PDF form XObject），之後只用矩陣引用。
- 量測（`scripts/make.mjs`，同一份 input.gp）：

| 範圍 | 頁數 | 之前 | 之後 | 寫檔時間 |
| --- | --- | --- | --- | --- |
| Guitar，標準譜＋TAB | 23 | 1.75 MB | 0.46 MB | 3.1 s → 0.96 s |
| 全部 6 軌 | 177 | 17.2 MB | 2.93 MB | 14.8 s → 3.3 s |

  用 pdfjs 把第 2、7 頁轉成 PNG，前後版本沒有任何像素差超過 64，文字讀回（速度記號、20 個段落）相同。
- 匯出面板：可以改標題和副標題、先預覽頁面（前 8 頁縮圖，可點開放大），也會顯示提醒（缺少的音樂符號、以圖片寫入的中日文、略過的文字）。完成訊息會顯示頁數和大小。在 WebView 實測：Guitar、副標題「OP · 吉他」→「已產生 PDF，共 22 頁，447 KB」，並提醒「1 段中日文以圖片寫入」。

## PDF 匯入（辨識）

- 之前要自己把 Audiveris 裝在 Program Files，否則 PDF 辨識無法使用（這台電腦也沒有安裝）。
- 現在畫面上有「下載 PDF 辨識引擎」：從官方 release 下載 `Audiveris-5.11.0-windowsConsole-x86_64.msi`（85,062,430 bytes，SHA-256 固定為 `5f1b4e96…dda95f71`），用 `msiexec /a` 解到模型快取的 `audiveris/5.11.0/` 底下，不需要管理員權限，也不會進打包檔。系統已安裝的 Audiveris 仍然優先使用。
- 實測（WebView）：選一份 3 頁的 PDF → 按下載，進度顯示「31 / 85 MB」「79 / 85 MB」→「正在解開安裝檔…」→ 按鈕變成「辨識 PDF」→ 33 秒後辨識完成，打開成可編輯的預覽（35 小節，A 大調）。

## 沒有驗證到的

- 在真正的桌面版 WebView2 裡，沒有實際按「下載 PDF」、預覽和引擎下載（這些是在瀏覽器裡跑同一套 gui/dist 與後端）。預覽放大時，審譜游標層在模擬視窗的截圖裡透出一個淡紫色框；取樣圖片像素是白色，DOM 堆疊也正確，但沒有用肉眼在真 WebView 確認過。
- 辨識品質只看了一份測試 PDF。小節數和原譜沒有逐一比對；3 頁原譜的實際小節數沒有核對。
- 拖曳只在 TAB 編輯器上做（非 TAB 的改音是清單形式）；沒有多選，也沒有 tie／slur 編輯（Codex 盤點的第 6、7 項）。
- 打包：`scripts/package_app.ps1` 沒有重跑。

`go build ./...`、`gui/` 的 `npm run build` 都通過。
