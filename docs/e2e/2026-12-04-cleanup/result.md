# 2026-12-04 repo cleanup

## 刪除（commit `chore(repo): drop dated docs…`，都留在 git 歷史）

- `docs/e2e/2026-11-*`、`docs/e2e/2026-12-0[1-3]-*`（38 個資料夾）、`docs/plans/`、`docs/research/`、`docs/adapter_smoke.json`
- `PROGRESS.md`、`QA_PLAN.md`、`BENCHMARKS.md`、`BANDSCRIBE_SPEC.md`
- `internal/export/midi/cli_repeats_test.py`：Python 測試放在 Go 套件裡，需要 `mido`（已不在 pyproject），verify 不會跑；功能完成時補的覆蓋測試，不是 bug 回歸。
- `internal/gui/region_e2e_windows_test.go`：320 行的整合流程，依賴 `.cache/e2e-2026-12-01-*` 的本機產物並下載模型，沒有產物就 skip；不是回歸測試也不是解析邏輯。

## 保留

- 測試：`drumkit_test.go`（bar 191 的回歸）、`instrumentsettings/settings_test.go`（使用者輸入的解析）、`scoreops/lyrics_test.go`（歌詞切分解析）。`tools/benchmarks/fetch_musdb_test.py` 是下載 MUSDB test split 的工具，不是測試。
- `docs/QUICKSTART.md`（`scripts/package_app.ps1` 打包時複製）、`docs/CLI.md`（`cmd/bandscribe` 註解指向）、`docs/agent-skill.md`、`docs/BUILDING.md`、`docs/INTERFACES.md`（都是現行內容，12-01～12-02 更新過）。
- `out/reference/neo.json`、AGENTS.md/CLAUDE.md、LICENSE、`docs/e2e/2026-12-04-*`。

## 自問自答的決定（grilling，採建議答案）

- 程式碼註解還指向已刪的 docs（`desktop/*_windows.go`、`gui/src/shared/styles.css`、`internal/score/parts.go`、`internal/transcription/consensus.go`、`bandscribe/models/defaults.yaml`）→ 不改。都只是註解，文件在 git 歷史可查，而且這些檔案屬於其他 session。
- `native/bsdsp/README.md` 的 markdown 連結會壞 → 改成路徑加 `git show 5a392b0:…`。
- `.claude/launch.json` 的 `ui-mockup` 項目用 `docs/plans` 當網站根目錄 → 不動。檔案有其他 session 未提交的修改；這項只給開發時看 UI 草稿，現在會指向空目錄，由統籌 session 決定是否刪掉。
- 根目錄 `desktop.exe`、`desktop-e2e.exe`、`bin/`、`.pytest_cache` 等是 gitignore 的建置產物 → 不刪，其他 session 可能正在用。
- 安裝包大小：`docs/e2e/2026-12-04-package-size/result.md` 尚未產生，README 只描述 GPU／CPU 兩版、不寫數字，留給統籌 session 補。

## README

改成繁中、給使用者：做什麼、GPU／CPU 怎麼選、快速開始、功能、本機處理、授權、命令列、開發（建置與驗證指令）。

## 驗證

見下方。
- `go build ./...`：通過。
- `go vet ./...`：通過（刪掉兩個測試後）。
- `npm run build`（gui/）：`tsc` 失敗在 `src/review/ScoreView.tsx:1714`（`onExported` 不在 props 型別裡）。原因是 review-ux session 還沒提交的 `gui/src/review/Corrections.tsx` 修改，和這次清理無關（這次沒碰 gui 程式碼）；等該 session 完成後由統籌 session 重跑。

## 補安裝包大小（package-size 4c263da 之後）

- README 寫入 GPU 7z 約 182 MB、CPU 7z 約 28 MB、檔名、第一次用顯示卡時另下載約 385 MB 的 cuBLAS、CPU 版仍可用 DirectX 12 加速部分模型。
- 重跑（review-ux、ui-simplify 已提交後）：`go build ./...` 通過，`go vet ./...` 通過，`npm run build` 通過。工作目錄當時還有 server-perf 等 session 未提交的修改。
