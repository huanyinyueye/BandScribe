# BandScribe 桌面工作流程實測

2026 年 12 月 1 日，日本時間。使用 Windows 桌面開發版與隔離專案。證據路徑均相對於本機儲存庫。

| 流程 | 桌面操作與結果 | 證據 |
| --- | --- | --- |
| 第一次轉譜 | 在停用 CUDA、未提供 Hugging Face 權杖的 Windows 桌面版上，從空快取直接按「開始轉譜」。程式自動安裝 4 個基本模型，以 CPU 輕量模式轉出約 12 秒的 MP3，產生 `.gp`、`.gp5`、MIDI、MusicXML，並在審譜頁顯示譜面。另用乾淨快取測過手動安裝入口。 | `.cache/e2e-2026-12-01-workflows/final-111342/onboarding-111921/result.json` 與同目錄截圖、`.cache/e2e-2026-12-01-cpu-model-setup/` |
| 缺少 WebView2 | 以停用 WebView2 的測試執行檔啟動。原生對話框顯示安裝步驟，提供開啟下載頁及關閉。按關閉後正常退出。 | `.cache/e2e-2026-12-01-workflows/native-webview.log` |
| 選區與換樂器 | 在波形選第 4 至 7 小節做吉他重新辨識。確認預覽時原譜無變動，套用只影響指定範圍，撤銷能還原。另將 26 個音移到新小提琴軌，將其中 5 個音移到第 2 聲部，再以 GP 和 MIDI 分譜。 | `.cache/e2e-2026-12-01-region-review/run-1796091334494/` |
| 無權杖重新辨識 | 標準模式下關閉 MuScriptor 存取，桌面仍可用 Basic Pitch 預覽、套用和撤銷。對無聲錄音的有效選區清除原本誤音，保留手動修改、第二聲部及選區外的音。空白 WAV 或音符全數無法安排時沒有建立可套用的預覽。鼓組備援回傳了可預覽的音符。 | `.cache/e2e-2026-12-01-region-fallback-fix/desktop-e2e.log` |
| 重辨識保留已校對的音 | 使用 Basic Pitch 重跑已移調並儲存的無聲選區。先重現三個音遺失一個，再確認套用後音高 `66、69、73` 全部保留。 | `.cache/e2e-2026-12-01-worktree-audit/region-red.log`、`region-after.log` |
| 和弦校正 | 用「校正和弦」預覽並修正重複吉他指型中的半音偏差，保留不同的 Dm／Dmaj7，並測試撤銷。 | `.cache/e2e-2026-12-01-chord-suggestions/webview-e2e.log` |
| 五線譜和弦校正 | 匯入六小節鍵盤譜，修正兩個 F♯4 為 G4，保留合法替代和弦、手動音、相鄰音不同八度及第二軌。確認預覽、套用、撤銷與重開後的音高、奏法、時值及聲部。 | `.cache/e2e-2026-12-01-keyboard-chords/result.log` |
| 修訂競爭 | 桌面選第 4 至 7 小節，分別在預覽、套用和撤銷前透過另一個請求儲存，觸發版本衝突。三次均載入最新譜面、保留選區並可再預覽，過期資料未被寫回。 | `.cache/e2e-2026-12-01-workflows/version-conflict/result.log`、`reloaded.png` |
| 分譜與節奏 | 讀回六軌 MusicXML，匯出人聲第 2 聲部並讀回 `1/6` 拍時值。另用 CLI 驗證 GP 與 MusicXML 會拒絕無法排版的 `1/960` 拍手動音符。 | `.cache/e2e-2026-12-01-workflows/parts.log`、`bad-rhythm.json` |
| PDF、找譜與轉檔 | Audiveris 背景辨識允許切換至審譜，返回時保留原檔與結果。找譜實測 Mutopia 的《Für Elise》三頁 PDF。卡住的 PDF 傳輸在 30 秒回應 408，下一筆請求可接續，正常 PDF 照常輸出 `.mxl`。 | `.cache/e2e-2026-12-01-score-import/desktop-current.log`、`catalog-desktop.log`，以及 `.cache/e2e-2026-12-01-workflows/pdf-timeout.log`、`recognized.mxl` |
| 原生首頁切換審譜與 PDF | 啟動首頁時確認 WebView2 尚未載入。從原生首頁開啟 MusicXML 專案並升半音，切換到 PDF 啟動背景辨識，再經原生首頁回到審譜，確認草稿仍在。返回 PDF 後按「查看辨識譜面」，直接看到 Audiveris 產生的 18 小節譜。回審譜存檔並關閉，從原生最近專案重開後讀回修改過的音高。 | `.cache/e2e-native-review/native-panels-final.log` 及同次執行目錄 `panel-*.png` |
| 審譜切換與修正版 | 從原生最近專案交替編輯兩份譜，分別保留及儲存草稿。另驗證重開音檔專案時預設載入修正版、可以從原生匯出頁另存，以及切頁後可接續套用已完成的選區辨識。 | `.cache/e2e-native-review/native-cross-project-drafts.log`、`.cache/e2e-2026-12-01-p1-review/desktop-run.log` |
| 現成譜校對 | 從 MXL、GP、GP5、雙聲部 GP 和辨識過的 PDF 選擇軌道。用合成音試聽後改音、儲存並關掉桌面程式，重開從最近專案找回五筆修訂。五份原始下載檔與上傳檔逐位元一致。 | `.cache/e2e-2026-12-01-editable-score/current-import-and-save.log`、`current-reopen.log` |
| 鋼琴雙譜表 | 從 Mutopia 的 C Major 978 MXL 及同曲 PDF 分別建立專案。PDF 辨識期間切回音檔匯入頁，之後回到辨識結果。在兩個專案各自修改上下譜表、儲存並重開。重新讀取修正 GP 和 MXL 專案匯出的低音分譜 MusicXML，確認下譜表譜號，以及原和弦的跨小節延音和新起音。兩個原檔下載均逐位元一致。 | `.cache/e2e-2026-12-01-editable-score/piano-save.log`、`piano-reopen.log`、`piano-pdf.log`、`piano-pdf-reopen.log` |
| MusicXML 修復 | 《Für Elise》的原始 MXL 及 Audiveris 辨識的 PDF 都可勾選修復，在確認前顯示五個小節的拍號變更，再建立專案。全譜 106 小節、901 音，匯出的 GP 用 alphaTab 逐一核對拍位、音高和時值。原檔保留，本機重開也可找回專案。 | `.cache/e2e-2026-12-01-musicxml-recovery/desktop.log`、`pdf-desktop.log` |
| 同譜表多聲部 | Mutopia C Major 983 選擇拆分後建立鋼琴專案，修改其中一個聲部、儲存、重開，再從 GP 讀回。另測四個同時發音的小提琴聲部及跨小節延音，原始 MXL 保留。 | `.cache/e2e-2026-12-01-companion-voices/desktop.log`、`02-split-preview.png`、`04-reopened-corrected.png` |
| MusicXML 延音與跳轉 | 經由桌面樂譜匯入建立小提琴專案。跨三小節的 `<tie>` 由兩次起音修正為一個持續三拍的音，匯出的 GP 讀回兩個接續點。另匯入含 D.C. 的樂譜，確認第 3 小節提示、專案建立入口停用，並從直接轉檔的 GP 讀回 D.C.。 | `.cache/e2e-native-ui/xml-tie-before.log`、`xml-tie-and-jump.log`，同次執行目錄中的 `review.png` 及 `direction.png` |
| 切頁與譜表 | 修改鋼琴下譜表音高，切到音檔轉譜及樂譜匯入後返回審譜，確認未儲存修改仍在。純鋼琴譜隱藏 TAB 選項，吉他獨奏則保留 TAB 選擇，與五線譜軌同時顯示時會保留其他聲部的五線譜。 | `.cache/e2e-2026-12-01-editable-score/notation-after-render-fix.log`、`notation-preserved-draft.png`、`notation-mixed.png` |
| 數字簡譜 | 桌面將單旋律的 C、E 顯示為 `1、3`，切回五線譜後仍可播放。簡譜顯示期間匯出單軌 GP，讀回全部六個音及原譜表設定。有和弦、多聲部或鼓組時隱藏簡譜選項。 | `.cache/e2e-2026-12-01-editable-score/numbered-desktop.log`、`numbered-melodies.png` |
| 首次 PDF 安裝檢查與舊專案 | Audiveris 初次查詢回應 503 時顯示可重試，未安裝時顯示下載入口，再試可取得本機已安裝狀態。展開最近專案清單後，成功開啟第 11 筆並找回修訂。 | `.cache/e2e-2026-12-01-editable-score/p2-desktop.log` |
| 批次與重跑 | 確認排隊、取消、重試與錯檔後續跑。同音檔改名仍沿用既有結果。實際取消一次手動重跑、另一次讓重跑在品管階段失敗，兩次均維持舊譜、修訂及對齊。之後從批次開啟可取回修訂第 1 版。另實測成功的重跑可發布四種新檔。 | `.cache/e2e-2026-12-01-batch-review-reuse/result.log`、`.cache/e2e-2026-12-01-batch-cancel-reuse/result.log` |
| 重跑時讀取既有結果 | 對原生桌面後端執行真實重跑，同時連續下載 GP、GP5、MIDI、MusicXML 並讀取對齊。485 輪讀取均成功，每份回應內容皆符合舊版或新版。 | `.cache/e2e-native-review/publication.log` |
| 同名譜面更新 | 從有修正版的六軌 `input.gp` 回設定，只保留貝斯並重跑。重新打開「審譜」後顯示同名的新版本及貝斯譜面。 | `.cache/e2e-2026-12-01-editable-score/rerun-fixed.log`、`rerun-before.png`、`rerun-after.png` |
| 原生結果重讀 | 只有 MIDI 時顯示可另存的檔案與無法審譜的原因。模擬結果摘要首次查詢失敗，重新開啟專案後可看到重跑產出的新版貝斯譜，同版重開仍保留草稿。 | `.cache/e2e-2026-12-01-native-result-refresh/native-e2e.log` |
| 大編制 MIDI 與分譜 | 從桌面匯入 18 軌 GP 並轉出整份 MIDI，再建立審譜專案，單獨匯出第 17 個旋律聲部。使用 MIDI 解析器讀回桌面完整版及 CLI 版本，兩者皆保留 17 軌各自的音色及音高，以及 92 個鼓擊。分譜只有指定的音色及音高，使用第一組 MIDI 連接埠。 | `.cache/e2e-2026-12-01-editable-score/midi-desktop.log`、`midi-readback.log`、`large-ensemble-part.png` |
| 直接轉 MusicXML | 匯入 18 軌 GP，在結果區直接下載 MusicXML，讀回全部軌名和鼓軌；過程未建立專案。 | `.cache/e2e-2026-12-01-editable-score/direct-conversion-desktop.log`、`direct-score-conversion.png` |
| 批次結果與聲部穩定性 | 批次遇到舊預覽會要求重新預覽。全部匯出失敗會保留舊譜，有有效輸出時只發布可用格式。雙譜表的第 2 聲部跨小節維持相同編號，涵蓋延音、休止和只匯出該聲部。 | `.cache/e2e-2026-12-01-batch-export-validation/result.log`、`.cache/e2e-2026-12-01-voice-stability/result.log` |
| 參考譜 | 在審譜側欄附加《Für Elise》、18 軌 Guitar Pro 及 27 小節的 MXL，確認切回修正版保留同一版次，最後移除參考譜。三份參考譜的下載均與原始位元組一致。 | `.cache/e2e-2026-12-01-editable-score/reference-final.log` |
| 混音 | 實際讀取桌面合成音的頻譜，確認兩軌同播、單軌靜音與獨奏、音量調至 0%、節拍器單獨出聲，以及只顯示一軌時仍可切回播放全軌。 | `.cache/e2e-2026-12-01-editable-score/mix-volume-preserved-desktop.log`、`score-mixer-desktop.png` |
| 反覆播放 | 播放順序為 `1 2 3 4 2 3 4 2 5 6`。循環第二次播放的第 2 小節，儲存修正版後仍在該次反覆。手動輸入第 4 至 5 小節可預覽校正。另驗證反覆、分房經修訂與重開後仍可匯出為全譜及分譜。 | `.cache/e2e-2026-12-01-editable-score/repeat-final.log`、`repeat-second-pass-after-save.png`、`.cache/e2e-2026-12-01-bar-repeats/result.log` |
| CLI 反覆與分房 | MIDI 讀回九種播放排列、跨段延音截斷與事件，兩組分房逐音比對 GUI MIDI。GP5 以 alphaTab 與 PyGuitarPro 讀回反覆、分房及修訂音，舊格式範例輸出逐位元一致。 | `.cache/midi-cli-repeats-b718cade/after.log`、`compare.log`、`.cache/e2e-2026-12-01-gp5-repeats/result.log` |
| MIDI 巢狀反覆 | CLI 寫出隱式反覆後接巢狀反覆，讀回小節順序及音符起點與 alphaTab 一致。 | `out/midi-nested-repeat-2026-12-01/readback.log`、`focused-tests.log` |
| 單次反覆 | CLI 匯出的 GP、GP5、MusicXML、MIDI 與介面分譜都按原小節順序播放。桌面直接轉出的 GP 讀回相同順序，原始 MusicXML 參考譜也能逐一跳到第 4 小節。同時有單次反覆與分房時，轉檔顯示小節位置並停止匯出。參考譜仍可看譜及下載逐位元相同的原檔，播放、跳小節與循環停用。切回專案原譜或移除參考譜後恢復播放。一般反覆及分房的四種 CLI 匯出與修正前逐位元一致。 | `.cache/e2e-2026-12-01-single-pass/result.log`、`.cache/e2e-2026-12-01-converter-repeats/reference-final.log`、同目錄 `run-lgSKMh/` 內的兩張參考譜截圖 |
| 鼓譜、鍵盤與調號 | 18 軌 GP 的鼓軌有 92 個鼓擊，修改鼓件後儲存、重開，再匯出鼓軌 GP、MusicXML、MIDI 並讀回。三份 GP5 範例保留七軌的雙聲部。曲中大調、小調轉換以 GP 與 MusicXML 讀回確認。 | `.cache/e2e-2026-12-01-editable-score/drums-*.log`、`.cache/e2e-2026-12-01-gp5-polyphony/`、`.cache/e2e-2026-12-01-bar-keys/result.log` |
| 斷音與重音 | 從雙軌 MusicXML 開啟校對，修改逐音記號、儲存並重開。以 alphaTab 讀回 GP 和 MusicXML 的整譜、鍵盤軌及第 2 聲部，每種格式各核對 8、7、3 個音符事件。另測 Guitar Pro 匯入及 CLI GP5。 | `.cache/e2e-2026-12-01-articulations/result.log`、`downloads-1796113522837/saved-correction.png` |
| 原生關閉與啟動提示 | 在桌面切頁保留草稿，關閉時可取消或放棄修改。儲存後關閉再重開，修訂仍在。若缺少介面檔案，原生視窗會提示如何完整解壓並顯示日誌位置。 | `.cache/isolated-desktop-close-20261201/run-1796095191822/result.log` |
| 貢獻資料 | 桌面確認用途後下載 ZIP，核對原音、修正版 GP、同意用途、版號及 SHA-256。未同意或版本不符時拒絕打包。另確認同長度的替換音檔會被拒絕。 | `.cache/e2e-2026-12-01-contribution-consent/result.log`、`consent.png`、`.cache/e2e-2026-12-01-contribution/browser.log` |

CPU 測試使用停用 CUDA 的電腦。未驗證實體無 GPU 電腦及 Guitar Pro 8 本體。缺少 WebView2 的測試涵蓋提示及正常關閉，下載和安裝 WebView2 需在缺件電腦另驗。貢獻資料目前由使用者自願匯出到本機，未接上遠端收件服務。

整合驗證通過 `go build ./...`、`gui` 內的 `npm run build` 與 `git diff --check`。另以桌面版重跑簡譜、參考譜、反覆播放及 18 軌直接轉檔，見 `.cache/e2e-2026-12-01-editable-score/` 內的 `*-integrated.log`。

## Goal 額度續跑

隔離測試分別驗證未滿 15 分鐘、額度仍未恢復、額度已恢復三種狀態。前兩種未送出續跑請求，第三種只送出一次。證據為 `.cache/e2e-2026-12-01-workflows/goal-quota-fixture.log`。目前桌面工作階段無法連上控制端，未部署常駐監控，尚無真實額度耗盡後的續跑結果。探測見同目錄的 `goal-quota-local-probe.log`。
