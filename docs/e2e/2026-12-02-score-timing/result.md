# 樂譜時間結構驗收

2026-12-02，Windows 桌面版與 CLI。完整轉譜使用 balanced、Drop D，僅辨識吉他。比較主工作樹先前保存的兩首吉他轉譜輸出。參考軌均為 Distortion Guitar，對齊偏移 Neo-Aspect 為 +0.172125 秒，Ringing Bloom 為 0 秒。

| 指標 | Neo-Aspect 修改前 → 後 | Ringing Bloom 修改前 → 後 |
| --- | ---: | ---: |
| 30–90 秒 note F1 | 0.710 → 0.765 | 0.797 → 0.824 |
| 30–90 秒 GP 回讀 note F1 | 0.717 → 0.769 | 0.791 → 0.824 |
| 全曲 note F1 | 0.671 → 0.681 | 0.809 → 0.811 |
| 速度標記變化次數 | 163 → 0 | 194 → 0 |
| 拍號變化次數 | 65 → 1 | 77 → 0 |
| BPM 平均絕對誤差 | 41.14 → 0 | 33.66 → 0 |
| 小節線平均絕對誤差 | 55.97 → 37.68 ms | 43.09 → 14.66 ms |

小節線誤差是比較區間內每條估計小節線與最近參考小節線的距離。Neo-Aspect 維持 180 BPM，1/4 弱起後進入 4/4。Ringing Bloom 維持 195 BPM、4/4。逐曲原始統計在 [metrics.jsonl](metrics.jsonl)。

## 桌面與 CLI

從原生最近專案開啟 Neo-Aspect，在 WebView 選取前奏、開啟小節與速度、預覽 142 BPM、套用、從分譜匯出四格式，再撤銷回 180 BPM。修訂 `2 → 3 → 4`，過期寫入回 HTTP `409`。歷史回讀維持正確的 `start_q: "0/1"`。

- [預覽](01-preview.png)、[套用](02-saved.png)、[匯出](03-exports.png)
- [桌面驗收輸出](desktop.json)

以同一首真實譜另開 CLI 驗收專案，經 stdin 傳入 JSON。先預覽後套用速度，再驗證拍號、拆合、插刪、段落、反覆與兩房、清空、貼上、三連音及撤銷。alphaTab 讀回 GP、GP5 各 229 小節，143 BPM、3/4、Verse、反覆兩次、第一與第二房，指定小節各 12 個三連音拍。另檢查 MusicXML 的排練記號、速度、反覆和連音，以及 MIDI 的速度、拍號、段落事件。CLI 撤銷後版本為 `14`。實際操作及輸出大小在 [operations.json](operations.json)。

```powershell
go build -o out/batch1/bandscribe-cli.exe ./cmd/bandscribe
node out/batch1/operations-check.mjs
go build -o out/batch1/BandScribe.exe ./desktop
powershell -NoProfile -ExecutionPolicy Bypass -File out/batch1/desktop-check.ps1
go build ./...
npm --prefix gui run build
```

上述 `out/` 下的驗收腳本與轉譜產物留在工作樹本機。兩項建置已通過。

## 決策與待驗證

- 保留既有 Beat This! `final0` ONNX 入口。模型輸出拍點與強拍，全曲相位與強拍一致性用於後處理。來源、MIT 授權與權重雜湊記在 `bandscribe/models/registry.yaml`。本次比較為既有端到端結果與新後處理，另行比較原版 Torch 的拍點輸出仍待完成。
- 穩定的譜面速度與原音 `beat_times` 分開，讓速度編輯改變匯出譜面，同時保持原音對齊。GUI 與 CLI 共用 `scoreops` 及同一套修訂。操作的小節索引從零開始，範圍包含首尾。
- 段落目前由自相似備援提供候選，Neo-Aspect 有 17 筆。分數採自相似新穎度，尚未校準為模型機率。All-In-One 的權重授權與實曲結果仍待核對。
