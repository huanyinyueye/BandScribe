# 轉譜前在確認卡上設定各聲部（2026-12-05）

使用者回饋：樂器設定不直覺，想在轉譜確認前調。這次把調弦、移調夾、記譜方式搬到分軌後的「要轉哪幾軌？」卡片上，每個勾選的聲部各有一列。

## 實際跑了什麼

桌面版（`go build -tags e2e ./desktop`，用 mygo-automation 操作），歌曲是 12 Song I am.（專案 55fa409a291e5c89）。

1. 打開「調整設定重新轉譜」，確認卡上每個勾選的聲部底下出現調弦、移調夾、記譜（`01-confirm-card.jpg`）。
2. 只留吉他，設成 Drop D、夾 2、五線譜，按「轉譜 1 軌」（`02-guitar-drop-d-capo2-staff.jpg`）。
3. 按下後 `%APPDATA%\BandScribe\instrument-settings.json` 的吉他立刻變成 `guitar_drop_d`、capo 2、`staff`，所以設定在任務開始前就存好了，下一首歌也會從這裡開始。
4. 轉譜跑完（和雙吉他的基準測試共用 GPU，約 1.5 小時）。結果：
   - `config.json`：`guitar_tuning: guitar_drop_d`、`capo: {guitar: 2}`、`instruments: [guitar]`。
   - `run/score.json` 吉他軌：`tuning_key: guitar_drop_d`、`tuning: [64, 59, 55, 50, 45, 38]`（第六弦 D）、`capo: 2`、`notation_preference: staff`、3735 個音。
5. 審譜頁（`03-review-staff-capo2.jpg`）：譜首有「Capo fret 2」，只顯示五線譜。

## 跑的時候發現並修掉的問題

吉他、貝斯選五線譜原本沒有效果：審譜頁一律從「五線譜＋TAB」開始，沒有讀 `notation_preference`。這是舊問題，但現在設定就擺在確認卡上，使用者一定會注意到。修法：審譜頁打開時依轉譜前選的記譜方式決定起始顯示（五線譜→只顯示五線譜，TAB→五線譜＋TAB，簡譜→簡譜），之後使用者在顯示選單裡改的仍以使用者為準。修完後重開同一首歌，畫面從五線譜＋TAB 變成只有五線譜。

## 沒有驗證的部分

- WebView 版（瀏覽器殼）的轉譜流程：它用自己的確認畫面，這次只改了原生殼的確認卡。
- 自動轉譜模式（不經過確認卡）：照舊用設定頁或上一首存下的設定，沒有實跑。
- PDF 和 Guitar Pro 匯出：五線譜選項沒有影響匯出內容，匯出時仍在匯出面板自己選。
- 英文介面下的確認卡排版。
