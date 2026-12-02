# 視覺方向 A（深色色調卡片）實作 E2E

2026-12-02。Kidney 從 `docs/plans/2026-12-02-ui-directions-v3.html` 選了 A。原生 MyGo 殼和 WebView 審譜頁共用同一組色票（`desktop/style_windows.go` 的 `palette`、`gui/src/shared/styles.css` 的 `:root`），深色和亮色各一套。

## 元件

| 元件 | 原生（Go） | WebView |
| --- | --- | --- |
| 按鈕 | `button()`：實心／色調／外框／文字，40 px 與 56 px 兩種高度；hover 8%、按下 12% 狀態層，按下時圓角彈簧變方；停用是 10% 灰底加 38% 字；載入中把圖示換成變形載入 | `.btn`、`.tbtn`、`.tbtn.play` 同樣的狀態層、圓角變化與停用樣式 |
| 圖示按鈕 | `iconButton()` 40 px 圓形，按下變圓角方形 | `.tbtn` |
| 幾何變形載入 | `shapeLoader()`：七種形狀輪流變形並旋轉，可放在 primary container 圓裡 | `shared/Loader.tsx` 的 `ShapeLoader`，形狀與時間曲線跟原生一樣 |
| 波浪進度 | `wavyProgress()` | `WavyProgress` |
| 卡片、清單列 | `card()`、`art()`，最近的專案、批次佇列、歌曲卡片 | `.sec`、`.list`、`.drop`、審譜左側的軌道卡片 |
| 完成提示 | 角落浮出的卡片：爆炸形狀彈出、勾號畫出來 | — |
| 導覽列 | 84 px 寬，選取頁的藥丸底色彈簧展開，圖示下有短名稱；最下面是外觀切換 | — |

舊的心跳圓點、藍色強調色和細線分隔都拿掉了。軌道左邊的彩色側條改成樂器圖示的淡色圓角底。

## 實際操作（e2e 桌面程式，獨立專案資料夾與 WebView 設定檔）

- 首頁（沒開歌）：拖放卡片包住大的「選取音檔」實心按鈕、「加入多份音檔」色調按鈕、「開啟樂譜」外框按鈕：`home.png`；亮色：`home-light.png`。
- 開 `1-08 軌跡`：歌曲卡片有封面漸層、速度／拍號／調性／小節數，下面一張卡片放「開始審譜」和「調整設定重新轉譜」：`song.png`。
- 審譜：工具列的播放鍵是 primary 藥丸，左側錄音、合成音和每一軌都是色調卡片，樂器圖示帶各軌顏色：`review-dark.png`。按外觀按鈕切到亮色，原生殼和 WebView 一起換：`review-light.png`。
- 批次轉譜 clip-a、clip-b（沿用既有結果）：佇列列變成卡片，右下角浮出「批次轉譜完成／2 首完成」卡片：`queue-done.png`。
- 批次轉譜 clip-c、clip-d、視窗縮到最小：
  - 工作列按鈕下出現進度條：`taskbar-running.png`（只截 BandScribe 的按鈕）。
  - 系統匣圖示的提示是「BandScribe：clip-d.flac 轉譜 4%（批次剩 1 首）」。點圖示彈出面板，clip-c 已完成，clip-d 顯示變形載入與波浪進度：`tray-running.png`；完成後的面板：`tray-flyout.png`。
- 外觀選擇存在 `%AppData%\BandScribe\appearance`，下次開啟沿用。測完已切回「跟隨系統」。

## 配色（Kidney：「可以讓我們自己選配色嗎」）

- 8 種種子色：紫、藍、青、綠、橘、紅、粉、灰。每種用 Material 3 的方式產生五組色調（主色、次色、第三色、中性、中性變體），再排成深色、亮色兩組角色：卡片底色、按鈕、進度、選取狀態一起換。原生在 `desktop/scheme_windows.go`，比較頁 `docs/plans/2026-12-02-ui-directions-v3.html` 第 0 區用同樣的步驟（CIE L* 當色調、LCh 色相與彩度、超出 sRGB 就降彩度）。
- 設定頁（導覽列最下面，原本的「關於」）最上面一張卡片：跟隨系統／亮色／深色三個圖示切換，下面一排色塊，滑過顯示名稱，選中的變圓角方形加勾號。
- 選擇存在 `%AppData%\BandScribe\appearance`（`{"mode":…,"scheme":…}`），重開沿用；原生端在 0.36 秒內用 Oklab 漸變過去，WebView 從殼收到整組 CSS 變數，同樣淡入。
- 實測：選「青」：`settings-teal.png`，審譜頁播放鍵、軌道選取、導覽列一起換：`review-teal.png`。選「橘」加亮色：`settings-orange-light.png`、`review-orange-light.png`，譜上的游標也跟著換成橘色。

## 修掉的問題

- MyGo 的 `Theme.SetSource` 不會傳到嵌在原生視窗裡的 WebView：改由 `bandscribe:panel` 事件帶 `Theme`，WebView 設 `html[data-theme]`。
- 批次轉譜不在 `app.running` 裡，工作列一開始只顯示不定進度：改成也讀佇列目前的工作。
- 系統匣面板裡不能點的列被自動變暗：拿掉 `Disabled`。

## 沒有驗證

- 系統通知的縮圖（`noticeImage`）：兩次批次都沿用既有結果，視窗還在前景就完成，所以沒有跳系統通知；之後要在視窗背景時跑一首新歌確認。Windows 版通知仍然不能放按鈕。
- 系統匣圖示預設在 Windows 的「隱藏的圖示」裡，要使用者自己拖到工作列。
- 關掉主視窗後在背景繼續轉譜：沒做，關閉視窗仍會結束程式。
- 動畫的手感（彈簧強度、形狀變換速度、換配色的漸變）只在截圖和自動操作下看過，沒有人實際按過。
- 審譜頁上方的波形時間軸是 canvas，換配色後要等下一次重畫才換色。
- 匯出頁、模型頁、樂器頁沿用新的按鈕和色票，但版面沒有改成卡片。
