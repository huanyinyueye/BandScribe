package instrumentsettings

import "bandscribe/internal/tab"

// The catalog lists what each setting may hold, with the Traditional Chinese
// names every client (desktop, web, CLI help) shows instead of internal IDs.

type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type DrumVoice struct {
	Pitch int    `json:"pitch"`
	Label string `json:"label"`
}

// Families is the canonical family list in the default order.
var Families = []Option{
	{"vocals", "人聲"}, {"guitar", "吉他"}, {"piano", "鍵盤"},
	{"other", "其他"}, {"bass", "貝斯"}, {"drums", "鼓"},
}

var Notations = []Option{
	{"staff", "五線譜"}, {"tab", "TAB 譜"}, {"drums", "鼓譜"},
	{"numbered", "簡譜"}, {"grand_staff", "大譜表"},
}

var Grids = []Option{
	{"auto", "自動"}, {"1/4", "四分音符"}, {"1/8", "八分音符"},
	{"1/16", "十六分音符"}, {"1/32", "三十二分音符"},
}

var TripletModes = []Option{{"auto", "自動判斷"}, {"prefer", "偏好三連音"}, {"avoid", "避免三連音"}}

// techniques are the detection switches per family. They name what a
// player of that instrument marks, not one shared guitar list.
var techniques = map[string][]Option{
	"guitar": {
		{"bend", "推弦"}, {"slide", "滑音"}, {"hammer_pull", "搥弦與勾弦"},
		{"harmonic", "泛音"}, {"vibrato", "揉弦"}, {"palm_mute", "悶音"},
		{"ghost_note", "幽靈音"}, {"let_ring", "延音"}, {"dead_note", "死音"}, {"tap", "點弦"},
	},
	"bass": {
		{"slap", "Slap 拍弦"}, {"pop", "Pop 勾弦"}, {"palm_mute", "悶音"},
		{"slide", "滑音"}, {"hammer_pull", "搥弦與勾弦"}, {"harmonic", "泛音"},
		{"ghost_note", "幽靈音"}, {"dead_note", "死音"}, {"vibrato", "揉弦"},
	},
	"drums": {
		{"flam", "裝飾音（Flam）"}, {"ghost_note", "幽靈音"}, {"accent", "重音"},
		{"hihat_open", "Hi-hat 開合"}, {"choke", "鈸止音"},
	},
	"piano":  {{"sustain_pedal", "延音踏板"}},
	"vocals": {{"vibrato", "顫音"}, {"slide", "滑音"}},
	"other":  {{"vibrato", "顫音"}, {"slide", "滑音"}},
}

// Techniques returns the detection switches for a family with their names.
func Techniques(family string) []Option { return techniques[family] }

func TechniqueNames(family string) []string {
	names := make([]string, 0, len(techniques[family]))
	for _, option := range techniques[family] {
		names = append(names, option.ID)
	}
	return names
}

// DrumVoices are the GM pitches the drum transcriber writes; the drum map
// sends each one to the pitch the score should use.
var DrumVoices = []DrumVoice{
	{36, "大鼓"}, {38, "小鼓"}, {42, "閉合 Hi-hat"}, {44, "踩鈸"}, {46, "開放 Hi-hat"},
	{43, "落地鼓"}, {47, "中筒鼓"}, {50, "高筒鼓"}, {49, "碎音鈸"}, {51, "疊音鈸"},
	{52, "中國鈸"}, {55, "水鈸"},
}

// StringCounts lists the string counts a custom tuning may use.
func StringCounts(family string) []int {
	switch family {
	case "guitar":
		return []int{6, 7, 8}
	case "bass":
		return []int{4, 5, 6}
	}
	return nil
}

// CatalogView is every option list a settings editor needs, in one document.
type CatalogView struct {
	Families     []Option            `json:"families"`
	Notations    []Option            `json:"notations"`
	Grids        []Option            `json:"grids"`
	Triplets     []Option            `json:"triplets"`
	Techniques   map[string][]Option `json:"techniques"`
	StringCounts map[string][]int    `json:"string_counts"`
	DrumVoices   []DrumVoice         `json:"drum_voices"`
	Tunings      []tab.Tuning        `json:"tunings"`
}

func Catalog() CatalogView {
	catalog := CatalogView{Families: Families, Notations: Notations, Grids: Grids, Triplets: TripletModes,
		Techniques: map[string][]Option{}, StringCounts: map[string][]int{}, DrumVoices: DrumVoices, Tunings: tab.Tunings()}
	for _, family := range Families {
		catalog.Techniques[family.ID] = Techniques(family.ID)
		if counts := StringCounts(family.ID); counts != nil {
			catalog.StringCounts[family.ID] = counts
		}
	}
	return catalog
}

func Label(options []Option, id string) string {
	for _, option := range options {
		if option.ID == id {
			return option.Label
		}
	}
	return id
}
