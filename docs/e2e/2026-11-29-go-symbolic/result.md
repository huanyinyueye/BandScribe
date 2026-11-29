# Phase 3 符號處理整曲回放

Ringing Bloom 用同一批模型結果回放單吉他與多樂器流程。兩組的 QA 前後 `score.json`、QA 結果、拍點、強拍、拍號、小節、分析、最終音符、歸因與共識統計均為 0 差異。`.gp` 的 zip 成員名稱、順序及內容一致。`.gp5`、`.mid` 和 `.musicxml` 逐位元組相同。

本階段沿用 Python 的上游模型與 DSP 輸出作為固定輸入。Go 保留 MuScriptor 與 Basic Pitch 的吉他共識規則。鼓組肢體超負荷判定採 Python 的 20 ms 群聚窗，多樂器回放因此與基準一致。

## 實測

| 回放 | 固定輸入 | Go 產物與 QA 報告 | 比對紀錄 |
|---|---|---|---|
| 單吉他 | `.cache/parity/ringing` | `.cache/parity/go-ringing/` | `.cache/parity/go-ringing-parity.log` |
| 多樂器 | `.cache/parity/ringing-band` | `.cache/parity/go-ringing-band/` | `.cache/parity/go-ringing-band-parity.log` |

以 `.venv/Scripts/python.exe -m scripts.parity_symbolic <固定輸入> <Go 產物>` 執行。兩次皆退出 0。整曲 F1 和分軌 SI-SDR 由實際推論階段量測。

Go `go build ./...`、`go test ./...`、GUI `npm run build`、Python Ruff 均通過。過渡期 Python 測試為 220 通過、1 略過。
