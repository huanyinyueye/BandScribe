# 批 4：PDF 與列印輸出（2026-12-02）

分支 `parity/pdf`（從 `claude/guitarpro-ui` 537b122 開出）。

## 做了什麼

- `gui/src/scorePdf.ts`：用 alphaTab 的 SVG 引擎（不需要 DOM）把樂譜排成 A4 頁面，再寫成 PDF 或列印用的 SVG 頁。
  - 範圍：整份樂譜或單一軌道。記譜：標準＋TAB、只有標準譜、只有 TAB、簡譜（只有單聲部、無和弦、非鼓的軌道能選）。
  - 標題、速度、段落、反覆、和弦名稱與和弦圖、歌詞、奏法都由 alphaTab 自己畫，這裡只負責搬到 PDF。
  - 音樂符號：alphaTab 輸出的是 SMuFL 字元，改用 `/font/Bravura.svg` 的字形外框轉成路徑，PDF 不用嵌入音樂字型。
  - 一般文字（標題、速度、段落、和弦名、拉丁歌詞）寫成真正的 PDF 文字（Times／Helvetica），可以搜尋、複製。
  - 中日文等標準字型編不了的文字：在瀏覽器裡用 canvas 以 4 倍解析度畫成圖片貼上（`canvasTextImage`）。列印路徑則保留為真文字。
  - 每頁頁尾左邊是標題、右邊是「頁碼 / 總頁數」。15 mm 邊界；單軌每個 alphaTab px 印成 0.6 pt（五線譜高約 7 mm），三軌以上縮成 0.42 pt。
  - 不會改動畫面上的 score：先用 JsonConverter 複製一份再設定記譜。
  - alphaTab 的「♪ alphaTab.net」標示照原樣保留（授權要求，不可移除）。
- `gui/src/PdfExport.tsx`（＋ `PdfExport.css`、`pdfIcons.tsx`）：匯出側欄用的獨立元件。範圍下拉選單、四個記譜圖示按鈕（hover 顯示說明，不適用的會停用）、「下載 PDF」、「列印」。
- 列印後備：`printPages` 把頁面放進隱藏 iframe，`@page { size: A4; margin: 0 }`，呼叫系統列印對話框（WebView2 可在其中另存 PDF）。
- CLI：`bandscribe-cli pdf <專案資料夾|樂譜檔> --out <file.pdf> [--track <軌道 ID 或索引>] [--notation both|score|tab|numbered] [--title] [--gui gui/dist] [--browser <msedge.exe>]`。
  - 專案資料夾會先用 `scoreops.Export` 把目前修訂版輸出成 GP，再排版。
  - 做法：CLI 在 127.0.0.1 隨機埠提供 `gui/dist` 與樂譜，用系統內建的 Microsoft Edge（Windows 11 都有）以 headless 開 `pdf-render.html`，頁面用同一份 `scorePdf.ts` 產生 PDF 後 POST 回 CLI。沒有打包任何瀏覽器；找不到 Edge 時會說明並可用 `--browser` 指定 Chrome。
  - 結束時用 `taskkill /T` 收掉 Edge 的整個行程樹，暫存 profile 一併刪除。
- 新相依套件：`jspdf@4.2.1`（精確版本，2026-03 發布）。沒有用 svg2pdf.js：alphaTab 的 SVG 只有固定的小子集（path、rect、text、translate/rotate 的 g），自己轉換比較好控制字型，也能在 node 直接驗證。

## 實際跑過的

測試專案：`a18b002092e397f0`（01 - OP - Trust in you，6 軌），複製到 scratchpad 後只動複本。

1. CLI 編輯（同時驗證批 1／3 的 CLI）：`score edit` 依序 apply-chords（guitar 16–40 小節）、paste-lyrics（vocals，含中日文）、set_techniques ×3（palm_mute、vibrato＋let_ring、bend 4 個四分音）→ revision 5；`score export --format gp` 成功。
2. node＋alphaTab 讀回上面的 GP：**和弦、歌詞、奏法都沒有寫進 GP**（Codex 的 `internal/export/gp/techniques.go`、`song_annotations.go` 還沒接到 writer，不在本批範圍）。所以另寫 `scripts/demo.mjs`，直接在 alphaTab 模型上加歌詞、3 個和弦圖、反覆（小節 19–21，2 次）、P.M.／揉弦／Let ring／自然泛音／推弦／滑音，存成 demo.gp 用來驗 PDF 排版。
3. node 產生 PDF（`scripts/make.mjs`）＋ pdfjs-dist 讀回（`scripts/verify.mjs`，抽文字並用 @napi-rs/canvas 轉 PNG 看圖）：

| 輸入 | 範圍／記譜 | 頁數 | 大小 | 排版＋寫檔 | 讀回文字 |
| --- | --- | --- | --- | --- | --- |
| input.gp | Guitar，標準＋TAB | 23 | 1.75 MB | 369＋520 ms | 標題、`= 750` 等速度、Section 1–20 全部找到 |
| input.gp | Guitar，只有 TAB | 11 | 0.47 MB | 229＋188 ms | 同上 |
| input.gp | Bass，只有標準譜 | 23 | 2.39 MB | 326＋633 ms | 同上 |
| demo.gp | Guitar，標準＋TAB | 24 | 1.88 MB | 747＋1026 ms | 和弦圖 Am／E／D、P.M.、N.H.、LetRing、full（推弦）都在 |
| demo.gp | 整份 6 軌 | 199 | 19.0 MB | 1.9＋7.8 s | Section 1–20 |
| demo.gp（vocals 簡化成單音） | Vocals，簡譜 | 13 | — | — | 簡譜數字、升降記號、八度點正確 |

   PDF 頁面尺寸 595.28×841.89 pt（A4），metadata Title 正確。截圖：`guitar-techniques-chords-repeat.png`、`numbered.png`。
4. CLI 經 headless Edge 產生 PDF（真實執行，用 `gui/dist` 的 build）：
   - `pdf <專案> --track guitar --notation tab`：10 頁、467 KB、5.3 s。截圖 `cli-guitar-tab.png`。
   - `pdf demo.gp --track 0 --notation score`：16 頁、2.08 MB、2.8 s；7 段中日文（6 個歌詞音節＋作者欄「BandScribe 測試」）以圖片畫出，0 段遺失。截圖 `cli-vocals-cjk-lyrics.png`。
   - `pdf <專案>`（整份 6 軌）：176 頁、17.2 MB、13.5 s。
   - 錯誤情況：`--browser` 指到不存在的檔案、`--track nope` 都回明確錯誤、exit 1。跑完後沒有殘留 msedge 行程或暫存資料夾。
5. 瀏覽器（Vite dev＋暫時的測試頁，掛上 `PdfExport` 元件，測完已刪）：選 Vocals、只有標準譜、按「下載 PDF」→ 產生 2,078,265 bytes、開頭 `%PDF-`、檔名 `Trust in you - 1 Vocals.pdf`，狀態顯示「已產生 PDF，共 16 頁。」。列印用的 SVG 頁（`pageToSvg`）在瀏覽器顯示正確，中日文是真文字。
6. `go build ./...`、`gui/` 的 `npm run build` 通過。

## 決定

- PDF 檔名沿用分譜規則：`<標題> - <軌號> <軌名>.pdf`；整份樂譜是 `<標題>.pdf`。轉譜結果的標題是 `input` 時改用專案名稱。
- 中日文用圖片而不嵌字型：系統字型（msjh.ttc 等）是 TTC，jsPDF 讀不了，打包 CJK 字型又太大。代價是這些字在 PDF 裡不能搜尋；需要可搜尋的中日文時用「列印 → 另存 PDF」。
- 記譜選項每次從固定狀態設定（標準＋TAB＝標準譜＋有弦樂器的 TAB），不依賴審譜畫面目前切到哪種記譜。
- 三軌以上縮小比例，是為了讓一頁至少有機會放兩個系統。

## 沒驗證到／已知問題

- 桌面版 WebView2 裡實際按「下載 PDF」與「列印」沒有跑：元件還沒掛進 `ScoreView.tsx`（不能改），只在 Vite dev 的瀏覽器測試頁跑過下載；`window.print()` 會開系統對話框，沒有實際送印。
- 和弦、歌詞、奏法目前只能靠 alphaTab 模型裡已有的資料：Go 的 GP writer 還沒寫出這些（見上），接好之後轉譜結果與修正版才會在 PDF 出現。
- 這個專案的轉譜結果每小節速度很怪（750、739、94、55…），PDF 只是照實畫出，來源在速度地圖，不在本批。
- 密集的轉譜段落 alphaTab 會一行只排一小節，整份 6 軌要約 200 頁、17–19 MB，產生需 8–14 秒；元件會顯示忙碌狀態但主執行緒會卡住這段時間。
- 參考 GP（Neo-Aspect、Ringing Bloom）沒有歌詞、和弦、反覆，所以這幾項用 demo.gp 驗證。

## 掛載方式（給 lead）

在 `ScoreView.tsx` 的匯出側欄（`<div className="insp-body" hidden={panel !== 'export'}>` 裡的 `<div className="al">`），放在「下載整份 MusicXML」按鈕之後、`RevisionExports` 之前：

```tsx
import PdfExport from './PdfExport';
...
<PdfExport score={scoreReady ? atRef.current?.score ?? null : null}
  tracks={tracks.map((track) => ({ index: track.index, name: track.name }))}
  defaultTrack={partTrack}
  title={project.meta.name}
  disabled={exporting} />
```

`title` 只在樂譜沒有標題或標題是 `input` 時使用。

`score` 會被複製，不會改到畫面上的樂譜，也不用像分譜匯出那樣先還原簡譜設定。
