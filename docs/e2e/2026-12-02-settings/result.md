# 批 7：各樂器預設設定（settings）E2E 紀錄

2026-12-02，分支 `parity/settings`（從 `claude/guitarpro-ui` 537b122 開出）。

## 做了什麼

- `internal/instrumentsettings`：每種樂器的設定，包括啟用與排序、調弦（預設調弦或自訂各弦音高）、Capo、量化格線與三連音偏好、低信心門檻、預設記譜、各奏法的偵測開關與信心門檻、鼓組對應（預設是 GM 標準）、鍵盤分手點。
  - 新增 `catalog.go`，集中列出每種樂器可用的選項和繁中名稱：記譜、格線、三連音、各樂器的奏法清單、GM 鼓聲部、弦數。
  - 自訂調弦的弦數限制：吉他 6／7／8 弦，貝斯 4／5／6 弦。
  - 奏法名稱只接受該樂器清單裡有的項目，例如吉他不能開 slap。
  - 新增 `Decode`（嚴格解析：拒絕未知欄位和尾端多餘 JSON）、`LoadOrDefaults`、`Reset`。
  - 環境變數 `BANDSCRIBE_INSTRUMENT_SETTINGS` 可以換掉設定檔路徑。預設路徑是 `%AppData%\BandScribe\instrument-settings.json`。
- 轉譜接線：`pipeline.Runtime.Config(profile)` 讀取 defaults.yaml 後，會套用已存的設定。桌面版（`/api/info` 預設值和 `/run` 送出）、Web、`bandscribe-cli transcribe` 都用這個函式建 config，所以三邊一起生效。
  - 已修的缺口：
    1. `Run`／`TranscribeRegion` 原本會再套一次設定，蓋掉單次轉譜的覆寫（例如 `--bass-tuning`、桌面版勾選的樂器）。現在只做驗證。
    2. 自訂調弦和 Capo 原本直接報錯。現在會進入指法安排（`symbolic.assignTab`）：Capo 依 Guitar Pro 慣例從夾的格數算起，`Track.Capo` 寫進樂譜。
    3. 量化偏好原本只出警告。現在用 `notation.QuantizeWith` 和 `Preference` 實際限制每拍可選的格線。
    4. 奏法設定只寫進 `track.Info["technique_suggestions"]`，作為審譜時的建議門檻，不會寫進任何音符。techdetect 量出來是 0%，所以沒有接上自動偵測。
- HTTP（`internal/gui/instrument_settings_windows.go`，`Open()` 只多一行 `server.registerInstrumentSettingsRoutes(router)`）：
  - `GET /api/settings/instruments`：回傳 `{path, saved, settings, defaults, catalog}`。
  - `PUT /api/settings/instruments`：送完整文件，驗證不過回 400。
  - `POST /api/settings/instruments/reset`：刪除設定檔，回到預設值。
- CLI（`cmd/bandscribe/config_windows.go`，`main_windows.go` 只多一個 `config` 分派）：`bandscribe-cli config get [--defaults] | set <file|-> | reset | catalog | effective [--profile p]`，都可加 `--settings <path>`。
- 桌面原生頁面 `desktop/instruments_windows.go`：`func (app *desktopApp) instrumentsView(c *ui.Context)`。
  - 每種樂器一列：上移、下移、啟用，加上一行摘要，可展開。
  - 展開後可設定記譜、量化、低信心門檻；吉他和貝斯有調弦、弦數、自訂各弦音名（例如 `G2 D2 A1 E1 B0`）、Capo；鍵盤有分手點；鼓有鼓組對應；各樂器都有奏法開關和門檻滑桿。
  - 儲存後會重新抓 `/api/info`，讓下一次轉譜用新的預設值。
  - 新圖示在本檔的 `init()` 裡加進 `icons` map，沒有改 `style_windows.go`。
- `desktop/settings_windows.go`：如果設定用了自訂調弦，調弦選單會多一個「自訂（樂器設定）」，不會直接顯示英文 key。

## 實際跑過的

環境：`BANDSCRIBE_AUDIOCPP`／`BSDSP`／`BSINFER` 指向主 checkout，PATH 前面加 `D:\Music\BandScribe\bin`。`BANDSCRIBE_INSTRUMENT_SETTINGS=%TEMP%\bs-settings-e2e\instrument-settings.json`，所以沒有寫到使用者真正的設定檔。專案從 `a18b002092e397f0` 複製到 `%TEMP%\bs-settings-e2e\projects\`。

1. CLI 設定：
   - `config get`：顯示 saved=false 的預設值。
   - 把貝斯改成 `bass5_standard`、量化改成 `1/16` 並避免三連音、打開 `slap`（門檻 0.7），用 `cat bass5.json | bandscribe-cli config set -` 存檔，exit 0。
   - `config get` 讀回 `bass5_standard`。
   - 錯誤輸入：7 弦自訂貝斯回 `bass: custom tuning needs 4 to 6 strings`，exit 1；有未知欄位回 `unknown field "x"`，exit 1。
2. `bandscribe-cli config effective --profile balanced`：`bass_tuning=bass5_standard`，`instruments` 依設定排序為 vocals, guitar, piano, other, bass, drums，`quantization={"bass":{"grid":"1/16","triplets":"avoid"}}`，並帶有 `instrument_settings`。
3. HTTP（開發用 headless 後端 127.0.0.1:8873）：
   - `GET /api/settings/instruments`：saved=true，bass 是 `bass5_standard`，catalog 裡貝斯奏法有 Slap 拍弦、Pop 勾弦、悶音等 9 項，弦數 bass [4,5,6]、guitar [6,7,8]。
   - `GET /api/info`：三個 profile 的預設值都是 `bass_tuning=bass5_standard`。
   - `PUT` 一份只有貝斯、而且貝斯用吉他調弦的文件，回 HTTP 400。
   - `POST .../reset`：saved=false，設定檔被刪除，`/api/info` 回到 `auto`，也不再帶設定。
   - 再 `PUT bass5.json`：saved=true。
4. 用桌面版的方式真實轉譜：先從 `/api/info` 的 balanced 預設值組出桌面版 `api.run` 會送的同一份 config，再 `POST /api/projects/a18b002092e397f0/run`。job `06b14556d1e9` 完成，花了 917.8 秒。
   - `manifest.json` 的 config：`bass_tuning=bass5_standard`，帶有 `quantization`，有 `instrument_settings`，warnings 是空的。
   - `score.json`：
     - 軌道順序是 vocals, guitar, piano, other, bass, drums，跟設定一致。
     - 貝斯 `tuning_key=bass5_standard`、`tuning=[43,38,33,28,23]`，1816 個音，用到第 1–5 弦。
     - `info.technique_suggestions={"slap":0.7}`，`notation_preference=tab`。
   - 貝斯量化結果比較：

     | | 原本（auto） | 這次（1/16、避免三連音） |
     |---|---|---|
     | 平均偏移 | 13.1 ms | 21.8 ms |
     | 最大偏移 | 77.1 ms | 39.5 ms |

   - 貝斯 `unplaced` 是 9644。原本專案（auto 選 drop C）是 9913，量級相同，這是貝斯分軌本身就有很多無法放上指板的音，不是這次改動造成的。
   - 用 node 和 alphaTab 1.9 讀回匯出檔：
     - `input.gp`：Bass `strings=5 tuning=[43,38,33,28,23]`，2173 個音（原本是 4 弦 [41,36,31,24]）。
     - `input.gp5`：Bass 同樣是 5 弦。Guitar 是 8 弦，GP5 本來就跳過，原專案也一樣。
     - `input.musicxml`：讀回 6 軌。
5. CLI 轉譜：`bandscribe-cli transcribe input.flac --profile balanced --instruments bass --out %TEMP%\bs-settings-e2e\cli-out`，exit 0，花了 2 分 33 秒。
   - `manifest.json`：config 是 `bass_tuning=bass5_standard`、`instruments=[bass]`（`--instruments` 單次覆寫有效），`quantization.bass={1/16, avoid}`，帶有 `instrument_settings`。
   - `score.json`：貝斯 `bass5_standard [43,38,33,28,23]`，1932 個音，`technique_suggestions={"slap":0.7}`。
   - alphaTab 讀回 `input.gp`：Bass `strings=5 tuning=[43,38,33,28,23]`，2299 個音。
   - 第一次跑的時候，`config effective` 之後我同時做了 HTTP reset 測試，CLI 剛好在設定檔被刪除的那幾秒建 config，結果拿到 `auto` 和 4 弦 drop C。這也反過來證明 CLI 每次都是當下讀檔。設定檔還原後重跑，得到上面的結果。
6. 建置：
   - `go build ./...` 通過。
   - `go build -tags e2e ./desktop` 通過，設定頁可以編譯。
   - `gui/` 執行 `npm ci && npm run build` 通過。
   - `go test ./internal/instrumentsettings/` 通過。這是解析邊界的測試：拒絕 14 種不合法文件，接受預設值和 5 弦貝斯預設調弦。

## 決定

- 設定只在建 config 時套用一次，單次轉譜仍可覆寫：CLI 旗標，或桌面「轉譜設定」頁的勾選與調弦。沒有存設定檔時，行為和以前完全一樣。
- 奏法偵測預設全部關閉、門檻 0.8。就算打開，也只會留下建議門檻給審譜流程，不會自動寫進譜面。
- 鼓組對應的預設是 GM 恆等對應（12 個聲部），使用者可以改成其他 GM 音。
- 固定格線的規則：每拍最細的直分加上對應的三連音，三連音最多到 6 等分。「偏好三連音」會把三連音的懲罰降到 0，直分的懲罰加 0.02。

## 沒有驗證或還沒做的

- 桌面設定頁還沒掛到導覽列（不能改 `views_windows.go`），所以沒有實際點過畫面，只確認能編譯。需要 lead 補上：
  - `pageNames` 加入 `"instruments": "樂器預設"`。
  - rail 底部 `models` 前面加 `app.railItem(c, "instruments", app.api != nil)`。
  - `view()` 的 switch 加 `case "instruments": app.instrumentsView(c)`。
  - 圖示 `icons["instruments"]` 已由 `instruments_windows.go` 的 `init()` 註冊。
- Capo：樂譜模型（`Track.Capo`）和 MusicXML 都會帶 Capo，但 `internal/export/gp/writer.go:351`（`CapoFret` 固定寫 0）和 `internal/export/gp5/gp5.go:350`（capo 固定 0）沒有讀 `Track.Capo`。設定 Capo 後，GP／GP5 的格數會和音高差 Capo 格。這兩處需要負責 exporter 的人補上掛鉤。這次 E2E 沒有測 Capo 和自訂調弦的實際轉譜。
- 鍵盤分手點和預設記譜目前只寫進 `track.Info`（`keyboard_split_point`、`notation_preference`）。大譜表分手和 ScoreView 依偏好切換預設檢視，還沒有任何地方讀這兩個值。
- 奏法建議門檻目前沒有偵測器使用（techdetect 準確率 0%，刻意不接）。
- 沒有量 Neo-Aspect 吉他 30–90 s 的 F1。這次只動到 Runtime.Config 讀設定的路徑：沒有設定檔時行為不變；有設定檔時只影響使用者選的項目。
- Web 版沒有做設定頁，只有 HTTP API。
- `main_windows.go` 的 `--help` 用法說明沒有加 `config` 那一行（限制只能加一個分派）。`bandscribe-cli config --help` 有完整說明。
