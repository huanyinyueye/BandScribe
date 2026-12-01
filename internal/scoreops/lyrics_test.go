package scoreops

import (
	"strings"
	"testing"
)

func TestSplitLyrics(t *testing.T) {
	for _, test := range []struct {
		text, want string
	}{
		{"hel-lo world", "hel/begin lo/end world/single"},
		{"a-ma-zing _ grace", "a/begin ma/middle zing/end _ grace/single"},
		{"夢を見て", "夢/single を/single 見/single て/single"},
		{"きゃっ ちゅう", "きゃっ/single ちゅ/single う/single"},
		{"「咲き誇れ」、Ringing", "「咲/single き/single 誇/single れ」、/single Ringing/single"},
		{"ラーメン 日々", "ラ/single ー/single メ/single ン/single 日々/single"},
	} {
		var got []string
		for _, lyric := range splitLyrics(test.text) {
			if lyric == nil {
				got = append(got, "_")
			} else {
				got = append(got, lyric.Text+"/"+lyric.Syllabic)
			}
		}
		if strings.Join(got, " ") != test.want {
			t.Errorf("splitLyrics(%q) = %q, want %q", test.text, strings.Join(got, " "), test.want)
		}
	}
}
