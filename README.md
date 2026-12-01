# BandScribe

Local audio transcription and score editing for band music (J-Rock, Metal, Prog).
Turn MP3, WAV or FLAC into a score, or open an existing score to review and export individual parts.

- Spec: `BANDSCRIBE_SPEC.md`
- Desktop workflow verification: `docs/e2e/2026-12-01-workflows/result.md`
- Runtime migration history: `docs/plans/2026-11-29-codex-goal.md`
- Measurements: `BENCHMARKS.md`
- Programmatic interfaces and the output directory layout: `docs/INTERFACES.md`
- Windows development and native build instructions: `docs/BUILDING.md`

**Use the default audio transcription pipeline for personal, non-commercial projects.**
It uses weights under CC BY-NC 4.0 (MuScriptor) and CC BY-NC-SA 4.0 (ADTOF).
Per-model licences are listed on the About page and in `bandscribe/models/registry.yaml`.

## Windows 安裝與首次使用

從 [GitHub Releases](https://github.com/huanyinyueye/BandScribe/releases) 下載 Windows x64 壓縮包，整包解壓縮後執行 `BandScribe.exe`。套件含 FFmpeg 和原生執行元件。Windows 11 x64 可用 CPU，有相容的 NVIDIA 驅動時可用 CUDA 加速。以下功能表描述目前開發版，發行包的需求及功能以各版說明為準。

開發版的音檔匯入、批次、設定、模型和匯出使用原生視窗。開啟樂譜匯入、預覽或審譜時才載入 Microsoft Edge WebView2，若缺少 WebView2，頁面會提供下載入口。

匯入音檔並按「開始轉譜」。第一次需要網路，程式會自動下載和安裝基本模型。模型預設存到 `%USERPROFILE%\.cache\bandscribe\models`，在「音訊模型」可先下載、重試及查看實際路徑。CPU 預設輕量，偵測到 CUDA 則預設標準。MuScriptor 是選用模型。操作步驟見[快速開始](docs/QUICKSTART.md)。

## 主要功能

| 功能 | 可做的事 |
| --- | --- |
| 音檔轉譜 | 匯入 MP3、WAV、FLAC，分析節拍與拍號，辨識各樂器音符並產生吉他／貝斯 TAB。 |
| 分軌與試聽 | 分離人聲、鼓、貝斯、吉他、鋼琴與其他聲部，可單獨試聽或靜音。 |
| 批次轉譜 | 一次加入多個錄音，依序處理。可取消、重試，完成後逐首打開審譜。再次加入同一音檔會沿用既有結果及修訂。 |
| 審譜與校對 | 看譜時可聽原曲、分軌或合成音，循環播放、調速、對齊錄音。在 TAB、鼓譜和五線譜逐音修改音高、時值、聲部及斷音、重音、強重音。 |
| 選區校正 | 選小節後預覽移調、量化、換軌、換聲部、局部重新辨識，以及吉他 TAB 或鍵盤等多音軌的和弦修正。確認後套用，可撤銷上一筆選區操作。 |
| 匯出與分譜 | 整份可匯出 `.gp`、`.gp5`、MIDI、MusicXML。有已儲存修訂時可另存修正版 `.gp`。審譜頁可指定單軌和聲部，匯出 `.gp`、MIDI 或 MusicXML。 |
| 樂譜匯入與轉檔 | 開啟 Guitar Pro、MusicXML／MXL 或 alphaTex，分軌預覽並轉成 `.gp` 或 MIDI。相容樂譜可直接轉成 MusicXML。可從相容軌道建立審譜專案，分別編輯鋼琴上下譜表，或將現有樂譜附到音檔專案作參考。單旋律可切換數字簡譜。 |
| 找譜與 PDF | 在 Mutopia 搜尋公開授權的印刷譜並直接預覽。另裝 Audiveris 後可在背景辨識 PDF，下載 MusicXML、`.gp` 或 MIDI。 |
| 貢獻校對資料 | 在本機產生原音檔、修訂譜與同意用途的配對 ZIP。使用者可自行交給維護者，供評估與改善轉譜模型。 |

請確認你有權處理、改作與分享原檔及其衍生檔案。轉譜、PDF 辨識與格式轉換可能有錯誤或遺漏，下載後請校對。

## Command line

From the extracted package in PowerShell:

    .\bandscribe-cli.exe transcribe song.flac --out out/song
    .\bandscribe-cli.exe transcribe song.mp3 --profile balanced --guitar-tuning guitar_drop_d
    .\bandscribe-cli.exe transcribe --help

The result is in `out/song/exports/` (`.gp` is the main file; open it in Guitar Pro 8).
Notes the pipeline is unsure about carry a `?` above the beat. `manifest.json` lists every
model with its version and sha256, peak VRAM, timings and warnings.

The installed app and CLI run without Python. See `docs/BUILDING.md` for
development and verification commands.
