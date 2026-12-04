# 扒譜／轉譜工具現況與 BandScribe 專業缺口（2026-12-04）

## 問題

BandScribe 要補哪些專業能力，使用者才很少需要再打開 Guitar Pro？本文盤點各樂器族的開源與商業工具（介面、演算法、使用者抱怨），對照 BandScribe 現有程式碼，列出缺口與路線圖。

做法：Codex（`codex exec`，預設 gpt-6.1-terra，唯讀沙盒＋網搜）做初步廣搜；本文每條事實都由我重新打開原始頁面（repo README、原始碼、issue、官方文件、論文摘要、論壇原帖）核對過，附連結。Codex 有一處與原始頁面不符（AnthemScore 和弦），已改正；它標為 UNVERIFIED 或我打不開的，列在最後「未驗證」。

## BandScribe 目前已經有的（判斷缺口的基準）

只列和本題相關的，路徑都是 repo 內實際檔案：

- 分軌：`bs_roformer_sw`（6 軌，唯一的吉他／鋼琴來源）＋`subroformer` 交叉驗證與混合（`bandscribe/models/defaults.yaml` `separation:`）。樂器只有 `[vocals, drums, bass, guitar, piano, other]`，**吉他只有一軌**。
- 轉譜：MuScriptor medium＋Basic Pitch 共識；鼓 MuScriptor＋ADTOF；吉他 ±1 半音移調集成投票、強力和弦去八度（同檔 `transcription:`）。
- 拍點：`beat_this`；`internal/analysis/timing.go`（拍號／穩定脈衝擬合）、`key.go`（調性）、`sections.go`（段落相似度）。
- TAB：DP 指法（`internal/tab/assign.go`，GuitarSet 調過權重）、技巧偵測（`internal/techdetect/techniques.go`：滑音、搥勾、悶音等候選）。
- 審譜：TAB／五線／鼓譜編輯、鋼琴卷簾（`gui/src/review/PianoRoll.tsx`）、拍速圖編輯（`TempoMapEditor.tsx`：BPM、拍號、拆拍、插小節、段落、反覆）、選區操作（`RegionReview.tsx`：重新辨識且可選模型、換軌、換聲部、移調、量化、自動校正和弦）。
- 低信心：`thresholds.low_confidence: 0.5`，以「?」標記並在譜上著色（`ScoreView.tsx` `markLowConfidence`），strict 模式直接刪。
- 和弦：`internal/scoreops/song.go` `identifyChord` 用**單一軌**已轉出的音，做**音級集合完全比對**（`internal/score/song_annotations.go` `ChordQualities`：三和弦、sus、6、7、maj7、m7b5、dim7、9、maj9、m9），可加低音斜線。沒有音訊色度、沒有跨軌（貝斯＋吉他＋鍵盤）合併、沒有 11/13/add9、沒有調內級數。
- 練習：調音器、A–B 速度訓練、預備拍（`gui/src/review/practice.ts`）、伴奏匯出（`internal/practice`）。**沒有**把使用者即時彈奏和譜對時。
- 匯入：GP（gp/gpx/gp3–5）、MusicXML、alphaTex、PDF（Audiveris）（`desktop/app_windows.go:204,262`）。**沒有 MIDI 匯入**。
- 貢獻：可匯出 `bandscribe-contribution-<id>.zip`（`gui/src/export/ContributionExport.tsx`），但沒有回收或彙整流程。
- 介面語言：只有繁中字串，`gui/src` 與 `desktop/` 沒有 i18n 機制。

## 一、工具地圖（依樂器族）

### 吉他／貝斯（TAB）

| 工具 | 值得抄的介面 | 演算法 | 使用者抱怨 |
|---|---|---|---|
| **Guitar Pro 8**（功能基準） | 音軌（audio track）＋**Sync Points**：把譜對到原曲，拖小節線或三角點即重算速度，可從速度自動化產生同步點或反向匯出；巢狀連音；指令面板（`>Cm` 直接輸入和弦、`pickstroke ud` 套樣式）；和弦／音階圖庫；Design Mode 對齊小節。[What's new](https://guitar-pro.com/docs/gp8/basics/intro/whats-new) | 無自動轉譜 | — |
| | 匯入 gp3–gp/PowerTab/MIDI/ASCII/TablEdit/MusicXML，匯出含 PowerTab、TablEdit、PDF。[features](https://www.guitar-pro.com/c/14-guitar-pro-features) | | |
| **Klangio Guitar2Tabs**（商業） | 上傳／YouTube／錄音 → TAB＋五線，可編輯後匯出 PDF、量化與未量化 MIDI、MusicXML、GP。[guitar2tabs](https://klang.io/guitar2tabs/) | 閉源；分「單樂器／多樂器／Rock 模式」，失真吉他建議用 Rock 模式或單錄。[help](https://klang.io/help/improve-quality/) | MusicRadar 評測：多樂器錄音、搖擺與不規則節奏、鼓都差；拍首（anacrusis）只能以整拍移動；和弦庫沒有 9 和弦，Bb9 被寫成 Fm7。[MusicRadar](https://www.musicradar.com/music-tech/klang-io-promises-to-turn-audio-into-notated-transcriptions-lead-sheets-and-guitar-tabs-but-does-it-actually-work-klang-io-transcription-studio-review)；r/transcribe 認為校稿成本接近手扒。[reddit](https://www.reddit.com/r/transcribe/comments/1kokpmb/is_klangio_worth_the_money/) |
| **Songsterr AI**（商業） | YouTube 連結或音檔 → 互動 TAB，**節奏吉他與主奏吉他分開成兩軌**，另有貝斯、鼓、人聲、鍵盤／合成器、弦、管；TAB 跟著原錄音播放；網站版有「Detect chords」在 TAB 上方給綠色和弦建議。[help](https://www.songsterr.com/help) | 閉源 | 重複的 riff 每次寫得不一樣、貝斯和吉他混在一起、鼓錯，有人要求標示「未經人工修過的 AI 譜」。[r/Songsterr](https://www.reddit.com/r/Songsterr/comments/1r7qgxq/anyone_kind_of_sick_of_songsterrs_ai/)；排隊產生後沒結果也沒失敗通知。[squier-talk](https://www.squier-talk.com/threads/anybody-use-songsterr-ai-to-get-tabs-for-a-song.212341/) |
| **Capo**（商業，macOS/iOS） | 點和弦名 → 換和弦或換指型，**點指型即試聽**；替代和弦依「匹配強度」排序列在下方，作者說誤判時正解通常就在清單裡；可打 `bbadd9`、`f#7(#5)` 搜尋。[editing chords](https://support.supermegaultragroovy.com/category/capo-touch/editing-chords.html)；變速、移調、微調舊錄音音準、分離樂器、和弦／拍點／調偵測。[free edition](https://supermegaultragroovy.com/products/capo/support/free-edition.html) | 閉源 | — |
| **TuxGuitar** | 開源 GP 類編輯器 | 無自動轉譜 | 留言最多的 issue 之一是 MusicXML 匯出缺記號。[#289](https://github.com/helge17/tuxguitar/issues/289)；GP5 存檔錯誤。[#109](https://github.com/helge17/tuxguitar/issues/109) |
| **alphaTab**（BandScribe 已用來渲染） | 網頁 GP／MusicXML 渲染與播放 | — | 早期議題：寫譜音高 vs 實際音高。[#139](https://github.com/CoderLine/alphaTab/issues/139) |
| **研究：TART**（2026） | — | 四段式：音訊→MIDI、技巧分類（滑、推、打板）、**以音訊為條件的 T5** 做弦／格指派、產生 TAB。零樣本平均 Tab F1 71.8%（弦格），端到端 54.08%。[arXiv 2609.11904](https://arxiv.org/pdf/2609.11904) | 論文自述：現有系統抓不到技巧、弦格常錯、只在乾淨錄音上訓練。 |
| **研究：SynthTab** | — | 合成大量弦位準確的資料；表格顯示 TabCNN 跨資料集掉很多（GuitarSet 訓練測 IDMT 67.1，測 EGDB 53.3）。[synthtab.dev](https://synthtab.dev/) | 資料集過擬合 |
| **研究：TabCNN** | — | CQT→CNN 每弦分類，GuitarSet。[repo](https://github.com/andywiggins/tab-cnn) | — |

### 鼓

| 工具 | 介面 | 演算法 | 抱怨 |
|---|---|---|---|
| **ADTOF**（BandScribe 已用） | — | 359 小時眾包資料訓練；授權 CC BY-NC-SA。[repo](https://github.com/MZehren/ADTOF) | — |
| **hear-score 鼓頁** | 原音波形、鼓聲波形、對數頻譜、未量化落點五線與鼓件列**共用時間軸**；PDF 只在匯出時量化並提示同鼓件同格合併數。[README](https://github.com/LiRenTech/hear-score) | HPSS＋頻帶起音啟發式；自述「無法保證只剩架子鼓」。 | 自述限制 |
| **Basic Pitch** | — | 不支援鼓；維護者說模型為音高設計。[#30](https://github.com/spotify/basic-pitch/issues/30) | — |
| **Omnizart drum** | — | 提供 drum 模組；README 說從頭訓練不收斂。[repo](https://github.com/Music-and-Culture-Technology-Lab/omnizart) | macOS 跑不動。[#38](https://github.com/Music-and-Culture-Technology-Lab/omnizart/issues/38) |

### 鋼琴／鍵盤

| 工具 | 介面 | 演算法 | 抱怨 |
|---|---|---|---|
| **Transkun** | — | 神經 semi-CRF 直接解出音符區間，再預測力度；pip `transkun in.mp3 out.mid`。[repo](https://github.com/Yujia-Yan/Transkun) | 注意預設權重不含踏板延長。 |
| **AnthemScore**（商業） | 一鍵增刪音、滑桿智慧增減音、**聽著點擊下拍定小節**、改單小節拍號／調號／速度、加三連音、拍數加倍或減半；選樂器自動選譜表與音域。[lunaverus](https://lunaverus.com/) | 機器學習偵測音、打擊、拍點、樂器 | FAQ 自承：**不偵測人聲與和弦**；非 A440 調音的歌處理不準，要先用 Audacity 移調。[FAQ](https://lunaverus.com/faq)（Codex 初稿說它能出和弦符號，與 FAQ 不符，已改正） |
| **Pop2Piano** | — | 流行歌音訊→鋼琴改編。[repo](https://github.com/sweetcocoa/pop2piano) | — |
| **Klangio Melody Scanner** | 任意歌曲→鋼琴改編（列於 Klangio 產品線）。[guitar2tabs 頁底](https://klang.io/guitar2tabs/) | 閉源 | — |
| **MuseScore Audio-to-Score**（beta） | Studio 4.7.6 首頁 Convert：PDF、音訊、YouTube/Audio.com 連結→MSCZ，可對結果評分回饋。[4.7.6](https://musescore.org/en/4.7.6) | 自研模型；目前認得獨奏鋼琴與木吉他，MP3 上限約 3 分鐘。[Muse Group](https://www.mu.se/posts/musescore-audio-score-features) | （論壇抱怨頁擋爬蟲未能打開，見「未驗證」） |

### 人聲／旋律

| 工具 | 介面 | 演算法 | 抱怨 |
|---|---|---|---|
| **Tony**（Sonic Visualiser 家族） | 為獨唱設計的音高＋音符轉錄，人工修正。[tony](https://www.sonicvisualiser.org/tony/) | pYIN 系 | — |
| **RMVPE** | — | 混音中直接估人聲音高。[repo](https://github.com/Dream-High/RMVPE) | — |
| **hear-score 哼唱頁** | 麥克風即時音高與音符、錄完可回聽匯出。[README](https://github.com/LiRenTech/hear-score) | YIN＋穩定音合併，約 32 ms 一幀 | 自述：同音連續無停頓會被合併。 |
| **YourMT3+** | HF Space 示範 | MT3 系語言模型解碼，加階層注意力與 MoE；論文自述可直接轉人聲、但在流行歌上仍有限。[arXiv 2407.04822](https://arxiv.org/abs/2407.04822) | — |
| **Melodyne** | 以「音符 blob」直接改音高、時值的標竿。[celemony](https://www.celemony.com/en/melodyne/what-is-melodyne) | DNA 可在單一複音樂器錄音中分出和弦各音 | 官方說明：DNA **依音高分音、不依樂器**，同一軌兩個樂器彈同音只會出一個 blob。[help center](https://helpcenter.celemony.com/M5/doc/melodyneStudio5/en/M5tour_AudioAlgorithms?env=standAlone)——所以雙吉他必須先分軌再轉。 |
| **Basic Pitch**（BandScribe 已用） | — | 與樂器無關的多音模型 | 0.4.0 的**逐幀**輸出隨時間漂移，530 秒檔案到尾端差 −2.7 秒；音符層輸出不受影響。[#190](https://github.com/spotify/basic-pitch/issues/190)。BandScribe 的 `internal/infer/basic_pitch.go:63` 有視窗校正項，`internal/techdetect/basic_pitch.go` 以樣本位置計時；本次未實測漂移，建議在 Neo-Aspect 尾段驗一次。 |

### 弦樂、管樂

| 工具 | 介面 | 演算法 | 抱怨 |
|---|---|---|---|
| **Klangio Violin2Notes／Wind2Notes** | 產品線有弦樂與管樂專用 app。[guitar2tabs 頁底](https://klang.io/guitar2tabs/) | 閉源 | MusicRadar：中提琴和小提琴被併到同一譜表。（同上評測） |
| **STRAdi**（ISMIR 2026） | — | 因果（串流）小提琴轉譜＋符號追蹤做即時跟譜；提琴靜音段比純音訊追蹤穩。[arXiv 2612.01513](https://arxiv.org/abs/2612.01513) | 論文自述：弱起音、顫音、滑音難。 |
| **MVSep 2026-03 新分軌模型** | Lead/Rhythm Guitar、Plucked Strings、Keys、Brass、Woodwind、SATB 合唱等。[MVSep news](https://mvsep.com/news/67) | 閉源權重 | — |
| **Transcribe!** | 給管樂手的移調樂器處理。[overview](https://seventhstring.com/xscribe/overview.html) | — | — |

### 合成器／電子

| 工具 | 說明 |
|---|---|
| **Klangio Transcription Studio** | 評測者用純合成器曲目：旋律與貝斯不行，和弦大致對。[MusicRadar](https://www.musicradar.com/music-tech/klang-io-promises-to-turn-audio-into-notated-transcriptions-lead-sheets-and-guitar-tabs-but-does-it-actually-work-klang-io-transcription-studio-review) |
| **Basic Pitch** | 與樂器無關的多音轉譜；BandScribe 已用作共識的一方。MVSep 也上架此模型。[MVSep news](https://mvsep.com/news/67) |

### 整團多樂器、分軌

| 工具 | 介面 | 演算法 | 抱怨 |
|---|---|---|---|
| **MT3** | Colab | 每 2 秒片段獨立轉錄後拼接，只出原始 note on/off，沒有拍號。維護者在 [#121](https://github.com/magenta/mt3/issues/121) 說明；使用者匯入 MuseScore 後拍號、樂器歸屬約 60–70% 對。 | Colab 常壞。[#134](https://github.com/magenta/mt3/issues/134) |
| **Omnizart** | CLI | music、drum、vocal、vocal-contour、chord、beat 六個模組。[repo](https://github.com/Music-and-Culture-Technology-Lab/omnizart) | 安裝問題佔多數（[#6](https://github.com/Music-and-Culture-Technology-Lab/omnizart/issues/6)） |
| **Demucs v4** | — | HTDemucs；6 軌實驗模型「吉他還可以，鋼琴大量滲漏」；repo 已封存不維護。[repo](https://github.com/facebookresearch/demucs) | 分軌常把合成器和吉他混在一起。[#291](https://github.com/facebookresearch/demucs/issues/291) |
| **Ableton Live** | 轉 MIDI 分成 Drums to MIDI、Melody to MIDI（單音）、Harmony to MIDI（複音）三種，各自可設預設音色。[help](https://help.ableton.com/hc/en-us/articles/209071029-Using-defaults) | 閉源 | — |
| **MSST（ZFTurbo）** | — | BS-RoFormer、Mel-RoFormer、SCNet 等訓練／推論，含轉 ONNX/TensorRT。[repo](https://github.com/ZFTurbo/Music-Source-Separation-Training) | — |
| **All-In-One（allin1）** | — | 一次輸出 BPM、beats、downbeats、`beat_positions`、段落邊界與標籤（intro/verse/chorus）。[repo](https://github.com/mir-aidj/all-in-one) | Windows 需自編 NATTEN |
| **Moises**（商業） | 分軌、變速、即時調與和弦、**capo 與簡化和弦指型建議**、段落跳轉、在伴奏上錄影錄音。[features](https://moises.ai/features/)；分軌含 **Lead & Rhythm Guitar** 與 Acoustic & Electric Guitar 兩種吉他分離模型。[newsroom](https://moises.ai/newsroom/product-announcements/new-guitar-separation-models/) | 閉源 | 使用者說 Moises 對簡單歌給出怪和弦。[reddit](https://reddit.com/r/musicians/comments/1mipokb/moises_ai_or_chord_ai_or_chordify) |
| **Chordify**（商業） | 和弦時間軸 | 閉源 | 和弦都對、調卻判成 A（應是 D），且無法手改調。[support 論壇](https://support.chordify.net/hc/en-us/community/posts/30310317313053-Chordify-Detects-Wrong-Key)；舊帖：沒 7 和弦、遇拍號變化就壞。[reddit](https://reddit.com/r/musictheory/comments/2gsyp4/chordify) |

### 頻譜／手扒輔助（WaveTone 類）

| 工具 | 值得抄的介面 | 演算法 |
|---|---|---|
| **WaveTone**（Windows 免費） | 頻譜鋼琴卷簾；解析參數「每秒區塊數」「每半音區塊數」（可到 10 cent）；**分析聲道可選 Stereo、L−R、L+R、L、R**；基頻解析；鍵解析（長條顯示各調可能性）；和弦偵測（右鍵看候選、雙擊直接改名、可輸入構成音、Ctrl+點增刪偵測點）；用 key 顯示**級數名**；單音模式能在泛音強於基音時找基音；錄音後直接解析；MTC 與 Domino 同步。[手冊・応用機能](https://ackiesound.ifdef.jp/doc/wthelp/htuse2.html) | 頻譜分析＋自動採譜靈敏度 |
| **noteDigger**（GPL-3.0，370★） | 仿 WaveTone 的純前端：在秒軸上畫小節軸，**拖小節線改該小節之後的 BPM，Shift 拖只動這一條**；「節拍吸附」模式讓音符吸到小節線與其細分；小節右鍵「合併下一小節」等修節奏型；把 AI 轉出的音軌**鎖定靜音當描圖底稿**；按住 \` 暫時互換音符與原音音量；音符力度用透明度顯示。[README](https://github.com/madderscientist/noteDigger) | 節拍：onset 包絡＋自相關 tempogram＋**Ellis DP beat tracking**（`dataProcess/bpmEst.js` `EllisBeatTrack`／`beatTrackDp`）；NNLS 諧波去除強化基頻；和弦：去諧波 CQT→chroma→模板＋Viterbi（`plugins/chordEst.js`）；匯出 MIDI 時依小節自適應量化。 |
| **Transcribe!** | 不做自動轉譜，專注導航：標記段落／小節／拍、具名迴圈、踏板控制、即時變速變調、**Mono/Karaoke（含反相）聲道混合**、EQ、把低音升八度聽清楚、頻譜「note/chord guessing」並可畫成卷簾。[overview](https://seventhstring.com/xscribe/overview.html) | 頻譜 |
| **Sonic Visualiser** | 研究用分層檢視與標註，Vamp 外掛生態（Chordino、pYIN、Tony 同家族）。[sonicvisualiser.org](https://www.sonicvisualiser.org/) | 外掛 |

noteDigger 的 issue 只有 6 則，其中 [#3](https://github.com/madderscientist/noteDigger/issues/3) 要求「AI 分離樂器再出五線譜」，正好是 BandScribe 已做的部分。

### 拍點、和弦、即時跟譜（演算法元件）

- **beat_this**（BandScribe 已用）：ISMIR 2024，不用 DBN 後處理。[repo](https://github.com/CPJKU/beat_this)
- **BTC**：雙向 Transformer 和弦辨識，`--voca True` 為大詞彙。[repo](https://github.com/jayg996/BTC-ISMIR19)
- **ChordFormer**：Conformer，**結構化輸出**（root/triad、bass、7、9、11、13 六個頭）＋HMM 解碼；評測用 301 類（含轉位、延伸、sus、斜線）。[repo](https://github.com/mwaseemrandhawa/ChordFormer)、[arXiv 2502.11840](https://arxiv.org/html/2502.11840v1)
- **Matchmaker**（Apache-2.0，ISMIR 2025）：即時音訊／MIDI 對譜，OLTW（Dixon、Arzt）、HMM、切換 Kalman、粒子濾波；評估輸出拍誤差與每幀延遲。[repo](https://github.com/pymatchmaker/matchmaker)

### 即時輸入練習（play-along）

- **Yousician**：設定有緩衝大小、ASIO 驅動、輸入聲道、**延遲校正**。[support](https://support.yousician.com/hc/en-us/articles/203751452-Game-tab) 使用者回報校正不起來時，解法是同一介面 ASIO 輸入輸出、低緩衝、把輸出接回輸入做校正。[reddit](https://reddit.com/r/yousician/comments/1ot4ovk/issues_with_calibration_and_timing_on_pc_app)
- **Rocksmith**：單音準、**和弦常判 Miss**，使用者試換拾音器、增益、重新校正都不穩。[reddit](https://reddit.com/r/rocksmith/comments/248mo6/chords_dont_always_register)
- **Guitar Pro 8**：建議用 ASIO 外接音效卡接吉他以降低延遲（[features FAQ](https://www.guitar-pro.com/c/14-guitar-pro-features)）；沒有評分式對拍。

## 二、專業缺口逐項評估

### 1. 即時吉他／DI 輸入對拍（play-along alignment）
- **現況**：只有調音器、A–B 變速、預備拍；沒有把彈奏和譜比對。
- **誰做最好**：Yousician／Rocksmith 有遊戲化判定但和弦判定是公認痛點；GP8 沒有判定。開源參考是 Matchmaker（OLTW／HMM）與 STRAdi（「先轉錄再符號追蹤」更穩）。
- **BandScribe 的優勢**：我們已有乾淨的譜和對到原曲的拍速圖，不需要即時「跟譜」去猜位置——使用者在譜上選段落、跟著節拍器或原曲彈，位置由播放時鐘決定。問題簡化為「已知位置的起音時間差」。
- **建議做法**：WebView 用 `getUserMedia` 擷取 DI（或桌面殼走 WASAPI exclusive），先做**延遲校正**（輸出 click、輸入回錄、互相關求延遲），再用輕量起音偵測（頻譜通量）對譜上每個音的預期時間求差；單音段另用 YIN（已有 `detectPitch`）驗音高。和弦只判「是否在時窗內有起音＋主要音級是否命中」，不逐弦判，避開 Rocksmith 的痛點。顯示：每音早／晚 ms 的色點＋整段平均偏移與標準差。錄完可離線用 Basic Pitch（audio.cpp 已接）重算音高做第二輪。
- **工作量**：M（起音與延遲校正）；逐音高判定 L。

### 2. 雙吉他拆分（節奏／主奏、雙軌、聲像）
- **現況**：6 軌分離只出一條吉他。
- **誰做最好**：Moises（Lead & Rhythm Guitar 分離，[newsroom](https://moises.ai/newsroom/product-announcements/new-guitar-separation-models/)）、MVSep 2026-03 的 Lead/Rhythm Guitar（[news](https://mvsep.com/news/67)）都是閉源權重；Songsterr AI 直接產出節奏／主奏兩條 TAB（[help](https://www.songsterr.com/help)），但使用者說它常把貝斯混進吉他、重複 riff 寫不一致。WaveTone 與 Transcribe! 早就提供 L／R／L−R／L+R 分析聲道。Melodyne 官方也說同軌兩樂器彈同音分不開——轉譜前一定要先拆。
- **建議做法（分兩步）**：
  1. **聲像拆分（S）**：對吉他分軌做 STFT，每個時頻點算左右能量比（pan index），聚類成「左／中／右」三個遮罩，重合成三條候選吉他軌；兩條相關係數很高且聲像對稱 → 標為「雙錄（doubled）」只轉一軌。搖滾雙吉他多半左右硬 pan，這招成本最低。
  2. **模型拆分（L）**：找可下載權重的 lead/rhythm 模型；只有 MSST 格式權重時，走 audio.cpp 已支援的 RoFormer 架構轉換。找不到開放權重前先不做。
- **成功指標**：以有雙吉他的 Roselia 曲目（左右分軌已知）量每條的 note F1；doubled 判定與人工標記比對。

### 3. 進階和弦（延伸音、斜線、指型→TAB、調與功能）
- **現況**：只用單軌已轉出的音做完全集合比對；漏一個五度就認不出；沒有 11/13/add；沒有級數。
- **誰做最好**：音訊端 ChordFormer（結構化、301 類）；介面端 Capo（候選依匹配強度排序、點指型試聽、打字搜尋 `bbadd9`）與 WaveTone（候選、級數名、直接改）；Moises（capo 與簡化指型）。商業品抱怨集中在「調判錯且不能改」（Chordify）、「沒有 9 和弦」（Klangio）、AnthemScore 乾脆不做和弦。
- **建議做法**：
  - 符號端（S）：`identifyChord` 改成**加權模板評分**（允許省略五度、加入 add9/11/13/7sus4），**合併同拍的貝斯軌最低音**決定斜線，輸出前 3 候選與分數；介面照 Capo：點和弦名列出候選（依分數排序）、點指型試聽、可打字搜尋。
  - 調與級數（S）：已有 `analysis.EstimateKey`，在和弦符號旁加級數（I、V/V、♭VII），允許使用者覆寫調，修 Chordify 被罵的點。
  - 音訊端（M–L）：把 ChordFormer 或 BTC 移植到 audio.cpp，用色度在「轉譜漏音」時補判；兩路不一致處標低信心。
  - 指型（S）：已有 `diagram()`；加 capo 建議與「簡化指型」切換（照 Moises）。
- **成功指標**：在有和弦標註的歌（Isophonics 子集或自有 GP 參考譜的 chord 欄位）算 mir_eval 的 root/majmin/sevenths/tetrads 正確率。

### 4. 拍點／小節吸附與網格推論（noteDigger）
- **現況**：beat_this 演算法比 noteDigger 的 Ellis DP 新；拍速圖編輯以**表單**為主（BPM、拍號、拆拍），不是直接在時間軸上拖。
- **誰做最好**：noteDigger（拖小節線、Shift 只動一條、吸附到小節細分）；GP8 Sync Points；AnthemScore「聽著點下拍」。
- **建議做法（M）**：在波形／卷簾上方加小節軸：拖動小節線＝改該段 BPM（後面跟著平移），Shift 拖＝只動這一條（局部 rubato），點按節拍鍵＝tap 下拍；卷簾與鼓時間線的編輯一律「吸附到拍格細分」，可切成自由（秒）。這同時修 Klangio 被罵的「拍首只能整拍移」。
- **成功指標**：Neo-Aspect 全曲的 beat／downbeat F-measure 不變或提升；人工修一首歌拍速圖的操作次數（記錄 undo 堆疊長度）下降。

### 5. 頻譜編輯（WaveTone 類）
- **現況**：有原曲波形、分軌波形、卷簾；**沒有頻譜底圖**。
- **建議做法（M）**：在卷簾背景畫 CQT（每半音 3–5 bins），強度滑桿；可選「去諧波」（照 noteDigger 的 NNLS 模板，或直接用 Basic Pitch 的 contour 輸出當底圖——audio.cpp 已在跑 Basic Pitch，不必多一個模型）；分析聲道 L／R／L−R／分軌切換（與缺口 2 共用）。點空白處畫音＝在該頻譜峰上新增音。
- **成功指標**：在 Neo-Aspect 吉他 30–90 s 手修到參考譜所需時間；頻譜繪製 < 1 s（以快取保存）。

### 6. 換樂器／重配器（吉他→鋼琴等）
- **現況**：選區可「移到另一條樂器軌」，但只是搬音，不重新配置音域或聲部。
- **誰做最好**：Pop2Piano、Klangio Melody Scanner（生成式鋼琴改編）；AnthemScore 選樂器自動配音域與譜表。
- **建議做法（M）**：先做**規則式重配**：吉他→鋼琴（拆左右手：低音＋和弦根音到左手，旋律／高聲部到右手，已有 `score/keyboard.go` 的分手邏輯可重用）；鋼琴→吉他（壓到 6 弦音域、DP 指法、超出 span 的音移八度或刪掉並標低信心，這套在 SongEditFlow 已有雛形）；任意→貝斯（取最低聲部）。生成式（Pop2Piano 類）列 L，等規則版用過再說。
- **成功指標**：產出的譜可彈性檢查（吉他 span ≤ max_span、鋼琴每手 ≤ 一個八度＋三度）100% 通過；人工抽查 5 首可接受。

### 7. 更聰明的編排（簡化、樂段）
- **現況**：有段落偵測（`sections.go`）與反覆記號編輯。
- **建議做法（S–M）**：利用段落相似度自動提議「這 8 小節與第 9–16 小節相同 → 用反覆記號」；提供「簡化」難度切換（去裝飾音、合併快速分解和弦為和弦符號＋節奏斜線），對應 mySongBook「simplified scores」。allin1 的段落標籤（verse/chorus）可當命名提示，但它依賴 NATTEN 與 madmom，要移植到 audio.cpp 成本高，先用現有 `sections.go`。
- **成功指標**：匯出 PDF 頁數下降；段落邊界與人工標記 ±1 小節內的比例。

### 8. 低信心處理（自動接受高信心）
- **現況**：單一門檻 0.5；hear-score 也直說其顏色「不是經過校準的機率」。
- **建議做法（S–M）**：
  - **校準**：用已有參考譜（`out/reference/neo.json` 等）擬合每樂器的 isotonic／Platt 校準，讓「0.9」真的接近 90% 正確。
  - **三段制**：高於上門檻自動接受、不打「?」；中間打「?」；低於下門檻預設隱藏但可一鍵顯示（照 hear-score 的即時強度過濾滑桿，不必重跑模型）。
  - **複核佇列**：審譜時「下一個低信心」鍵逐一跳，並把使用者接受／刪除的結果寫進貢獻包——這正是使用者資料回饋機制的資料來源。
- **成功指標**：在 Neo-Aspect 上，被自動接受的音的 precision ≥ 0.95；需要人工看的「?」數量下降 ≥ 40%，整體 F1 不降。

### 9. 更多樂器與譜格式
- **樂器**：MVSep 已有 Keys、Brass、Woodwind、Plucked Strings、SATB 等專門分軌（閉源）；開放權重的替代需另找。人聲旋律：RMVPE（音高）→ 音符分段，比 MuScriptor 更適合主唱線。
- **格式**：GP8 能讀 PowerTab、TablEdit、MIDI、ASCII；BandScribe 缺 **MIDI 匯入**（hear-score、noteDigger 都有）與 PowerTab；MuseScore 已能自己從音訊轉 MSCZ，與我們競爭但限鋼琴與木吉他。
- **建議**：MIDI 匯入（S–M，當參考譜與起點）；MSCZ／ABC／LilyPond 不急，MusicXML 已能涵蓋。

### 10. 中英雙語介面
- **現況**：字串全寫死繁中。GP 有 13 種語言含繁簡中文（[features FAQ](https://www.guitar-pro.com/c/14-guitar-pro-features)）。
- **建議（M）**：WebView 用一個 `strings.ts` 字典＋`navigator.language`，桌面殼 Go 端同一份 JSON；先抽字串不改文案。

### 11. 使用者資料貢獻
- **現況**：可匯出 zip，但沒有回收。MuseScore Convert 讓使用者對每次轉換評分回饋（[4.7.6](https://musescore.org/en/4.7.6)）；Klangio 也說靠回饋改進。
- **建議（M）**：zip 內容標準化為「原始模型輸出＋使用者最終譜＋逐音動作（接受、刪、改音高、改時間）」；只在使用者主動按下時上傳到 HF dataset（遵守本機處理承諾，預設不上傳）；把它當校準（缺口 8）與重新訓練的資料。

## 三、路線圖（依優先順序）

| # | 缺口 | 使用者價值 | 誰做最好 | BandScribe 做法（推論走 audio.cpp） | 規模 | 成功指標 |
|---|---|---|---|---|---|---|
| 1 | 低信心校準＋自動接受＋複核佇列 | 高：直接減少審譜時間 | （無人做好；hear-score 至少承認未校準） | 用參考譜擬合校準；三段門檻；「下一個 ?」鍵 | S–M | 自動接受 precision ≥ 0.95；「?」數 −40% |
| 2 | 時間軸上拖小節線＋拍格吸附＋tap 下拍 | 高：拍格錯會讓整份譜錯 | noteDigger、GP8 Sync Points、AnthemScore | 小節軸互動（拖、Shift 拖、tap），卷簾吸附 | M | beat/downbeat F 不降；修一首的操作數下降 |
| 3 | 進階和弦（加權模板、跨軌斜線、候選、級數、可改調） | 高：主唱／節奏吉他最常看的就是和弦 | WaveTone 介面、ChordFormer 演算法 | 先符號端 S，再音訊端 ChordFormer 移植 audio.cpp | S → M–L | mir_eval sevenths／tetrads 準確率 |
| 4 | 雙吉他聲像拆分 | 高：搖滾團幾乎都有兩把吉他 | MVSep Lead/Rhythm（閉源）、WaveTone L−R | STFT 聲像遮罩聚類＋doubled 判定；模型版等開放權重 | S → L | 雙吉他曲各軌 note F1；doubled 判定正確率 |
| 5 | 頻譜底圖＋點峰畫音 | 中高：模型漏音時能自己補 | WaveTone、noteDigger、Transcribe! | 卷簾背景 CQT／Basic Pitch contour，聲道切換 | M | 手修到參考譜的時間 |
| 6 | 即時 DI 對拍 | 中高：樂手練習直接受益，GP 沒有 | Yousician（校正）、Matchmaker、STRAdi | 延遲校正＋起音時間差；和弦只判起音與主要音級 | M（音高判定 L） | 校正後 click 回錄誤差 < 5 ms；起音判定 F ≥ 0.9 |
| 7 | MIDI 匯入＋規則式換樂器 | 中：和 DAW、團員交換 | GP8 匯入、AnthemScore 樂器配置 | MIDI→score；吉他↔鋼琴↔貝斯規則重配 | S–M | 可彈性檢查 100% 通過 |
| 8 | 中英雙語＋貢獻回收 | 中：擴大使用者與資料 | GP（13 語）、MuseScore 評分回饋 | 字串字典；標準化貢獻包、使用者主動上傳 | M | 英文 UI 無殘留中文；每月回收貢獻數 |
| 9 | 簡化難度／自動反覆 | 中 | mySongBook simplified | 段落相似度提議反覆；簡化濾鏡 | S–M | PDF 頁數、段落邊界準確 |
| 10 | 人聲旋律專用模型（RMVPE） | 中 | Tony、RMVPE | RMVPE 移植 audio.cpp＋音符分段 | M | 主唱線 note F1（需人聲參考） |
| 11 | 弦／管／鍵等更多分軌 | 低中：樂團核心外 | MVSep 專門模型 | 等開放權重；不做閉源 | L | 各軌 SI-SDR |

### 前 8 名（給 Kidney 的短版）

1. **低信心校準＋自動接受**：讓 0.9 真的是 90%，高信心音不再打「?」，審譜只看該看的。
2. **時間軸直接拖小節線、拍格吸附、tap 下拍**：noteDigger／GP8 的核心手感，修 Klangio 被罵的拍首問題。
3. **和弦升級**：容錯模板、貝斯決定斜線、右鍵候選、級數與可改調。
4. **雙吉他聲像拆分**：左右 pan 遮罩先做，doubled 自動判定。
5. **頻譜底圖**：模型漏音時直接在峰上補音。
6. **即時 DI 對拍**：延遲校正＋每音早晚 ms，GP 沒有這功能。
7. **MIDI 匯入＋吉他／鋼琴／貝斯互轉**。
8. **中英雙語＋貢獻回收**（回收的資料再餵給第 1 項的校準）。

## 未驗證或只看到二手資料

- Songsterr AI tabs 的功能細節：官方頁面需要 JS，只讀到標題與描述。
- Chordino（NNLS Chroma）官方頁 `code.soundsoftware.ac.uk` 連不上、`vamp-plugins.org` 文件頁 404；本文只寫「Sonic Visualiser 有 Vamp 生態」。
- MuseScore 論壇「匯入 MP3 與譜同步播放以利扒譜」的需求帖（musescore.org/en/node/381804、node/83666）只看到搜尋摘要，原頁擋爬蟲。
- GAPS 資料集 repo 連結 404；只引用 SynthTab 頁面與 TART 論文中的數字。
- MVSep Lead/Rhythm Guitar 的 SDR（9.21／9.02）只見於搜尋摘要的 API 頁，未打開確認；權重是否開放未查到。
- Klangio、Songsterr、Moises、Chordify 的演算法都閉源，本文只寫其公開說法與使用者回報。
- Rocksmith 的和弦判定抱怨來自 2014 年舊帖，Rocksmith+ 現況未驗證。
- Codex 列出但本文未採用（沒有重新打開核對）：RipX 更新紀錄、SpectraLayers unmix、ScoreCloud、BeatNet、FretNet、trimplexx、guitar-transcription-with-inhibition、Anticipatory Music Transformer、MusicXML 4.0 規格頁、TuxGuitar 格式說明、Riffstation、Logic 音訊轉 MIDI。要用前請再查。

## 對 BandScribe 的意義

- BandScribe 在「分軌→多樂器→可編輯譜→GP 匯出」這條線上，已經比 noteDigger、hear-score、MT3、Omnizart 完整；MT3 使用者在 #121 抱怨的「原始時間轉成譜」正是我們拍速圖＋量化已處理的部分。
- 真正讓人回去開 GP 的，是**拍格修正的手感、和弦表達力、雙吉他、與錄音同步練習**——這四項都不需要換主模型，多數是介面與符號端工作，符合「audio.cpp 優先」的規則；需要新模型的只有 ChordFormer、RMVPE、lead/rhythm 分軌，都列在後段。
