# Codex goal：完成 Go + C++ 執行環境，拔掉 Python

交辦日期：2026-11-29。負責：Codex（`codex/gpt-6.2-sol`）。計畫本體：`docs/plans/2026-11-22-go-cpp-runtime.md`。
先讀 repo 的 `AGENTS.md`（audio.cpp 優先、驗收數字、verify 指令）。

## Goal

把計畫的 Phase 2–6 全部做完：安裝包與執行時不含 Python 直譯器、不含任何 Python 套件。
完成條件：
- 桌面 app（`BandScribe.exe` + Go 伺服器 + `bsdsp.dll` + audio.cpp runtime）在沒有 Python 的機器狀態下
  （PATH 拿掉 Python、不帶 `.venv`）從匯入音檔跑到匯出 `.gp/.gp5/.mid/.musicxml`，並在 GUI 裡打開結果。
- 準確度不退步：Neo-Aspect 吉他 30–90 s note F1 ≥ 0.655（對 `out/reference/neo.json`），Roselia 吉他 F1
  不低於現在 Python 版；分軌 SI-SDR、拍點與小節位置和現在一致。數字寫進各階段的 `docs/e2e/<date>-<slug>/result.md`。
- `scripts/package_app.ps1` 產出的 7z 小於 1 GB，回報大小。

## 現況（2026-11-29）

- Phase 1（匯出改 Go）完成：`cmd/bandscribe-export`、`internal/export/*`。
- Phase 2 進行中、未 commit：`native/bsdsp/`、`bandscribe/runtime/bsdsp.py`、`scripts/parity_dsp.py`，
  `sections.py`、`audio_load.py`、`pitch_ensemble.py` 已改呼叫 bsdsp。還沒做：Roselia 吉他 F1 E2E、
  rubberband 去留、`bandscribe/gui/server.py` 的 `chroma_cqt`、`bandscribe/analysis/beat_onnx.py` 的 `soxr`、
  librosa / soxr / numba 從依賴拿掉、`pyguitarpro` / `mido` 移到開發依賴。
- 已知失敗：`test_pipeline_end_to_end_output_structure` 斷言 `device == "cuda"`，現在是 `"cuda (audio.cpp)"`。
- 模型推論：分軌已在 audio.cpp；Beat This! 是 ONNX；MuScriptor、Basic Pitch、ADTOF 還要確認。Phase 6 前
  每個模型都要在 audio.cpp（或 Go 經 onnxruntime 跑 ONNX，依 AGENTS.md 的退路規則），並照 AGENTS.md 對 torch 版驗收。
  MuScriptor + Basic Pitch 的跨模型共識規則不能改。

## 分工

- Codex：Phase 2–6 的所有後端、DSP、符號處理、流程、模型移植、Go 伺服器、打包、測試與 E2E。
- Claude（Opus）：只做前端 UX（`gui/src/` 的畫面與互動）。Codex 不改 `gui/src/` 的版面與樣式；
  伺服器 API 從 FastAPI 搬到 Go 時保持現有端點與 websocket 訊息相容，有任何變動寫進 `docs/INTERFACES.md`。
  必要時只改 `gui/src/api.ts` 的呼叫細節。

## 做法

- 照計畫順序做，每階段結束跑一次真實 E2E 並留 `result.md`；先傾印 Python 中間結果當標準答案（Phase 0 的做法），
  Go / C++ 對齊後才刪 Python 版。
- 被取代的 Python 程式碼要真的刪掉，不留兩套。Python 最後只能留在 `benchmarks/`、`scripts/` 這類開發工具，
  不進安裝包；Phase 6 結束時連 `.venv-notorch` 與 embeddable Python 都不再被打包。
- 每階段只跑相關的快速檢查；階段結束跑一次 verify（Go：`go build ./... && go test ./...`；過渡期 Python 還在時
  加上 `pytest -q`、`ruff check bandscribe`；GUI：`gui/` 的 `npm run build`）。
- 測試照全域規則：只留抓真 bug 的回歸測試與 parity；不寫為了覆蓋率的單元測試。被取代的 Python 測試一起刪。
- 依賴授權照計畫的元件對照表（rubberband 只能當獨立執行檔的選用元件）。
- Commit：在目前分支 `roselia-guitar-accuracy` 上，`type(scope): summary` 一行、小於 100 字元，依邏輯拆分；
  不開新分支。2026-11-30 起可以 push 到 `fork`，並用 gh 開 PR 到 master。測試停止，改成加上 GitHub Actions 自動發佈 exe / dmg。第一個 commit 先收掉現在未 commit 的 bsdsp 工作（parity 與 F1 E2E 通過後）。
- 整個 goal 期間不問 Kidney（包括 grilling）：每個決策自己選建議答案，寫進該階段的 `result.md`，繼續做。
- 每階段結束在 `docs/plans/2026-11-29-codex-goal.md` 底下的進度區補一行（繁體中文）。

## 進度

- Phase 2 完成。Neo-Aspect 吉他 30–90 秒 F1 為 0.783647799，Ringing Bloom 全曲 F1 為 0.813655761，兩首皆與 Python 基準一致。兩首的拍點與小節也一致。見 [整曲驗收](../e2e/2026-11-29-bsdsp/result.md)。
- Phase 3 完成。Ringing Bloom 單吉他與多樂器的 Go 整曲回放，在 QA 前後的譜面、分析、音符與四格式匯出皆與 Python 基準一致。見 [整曲回放](../e2e/2026-11-29-go-symbolic/result.md)。
- Phase 4 完成。Go CLI 從 Neo-Aspect 原始音檔跑完四格式匯出。重新分軌的吉他 30–90 秒 F1 為 0.764705882，拍點與小節對齊。Ringing Bloom 的同分軌回放一致，重新分軌的同設定對照於 Phase 6 完成。見 [Go 流程整曲驗收](../e2e/2026-11-29-go-pipeline/result.md)。
- Phase 5 的 Go 桌面版已從空模型快取完成 Ringing Bloom 五軌轉譜、四格式匯出和 GUI 審譜，重啟後讀回參考譜與校譜資料。吉他全曲 F1 為 0.792574825。見 [桌面驗收](../e2e/2026-11-29-go-desktop/result.md)。
- Phase 6 已移除 Python 產品程式與模型程序。最終四架構 7z 為 590,110,308 位元組，純系統 PATH 與空模型快取的修正版已用 balanced 跑完整首 Ringing Bloom，匯出四格式並開啟桌面譜面。六軌全曲 F1 從 Python 預設後端的 0.786448500 提升至 0.788304339，拍點、強拍、拍號及小節一致。Neo-Aspect 的 Mega 53、SubRoformer 和 SCNet XL CPU 皆完成整曲對照。依 Kidney 指示停止追加測試，原 Roselia 單吉他設定的同條件 Python 對照尚未驗證。見 [執行環境驗收](../e2e/2026-11-29-go-runtime/result.md)。
