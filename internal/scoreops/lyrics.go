package scoreops

import (
	"strings"
	"unicode"

	"bandscribe/internal/score"
)

// splitLyrics turns pasted lyrics into one entry per vocal note. Spaces separate words and
// hyphens separate a word's syllables. CJK text has no spaces between syllables, so each
// character takes one note; small kana, the iteration mark and punctuation stay with the
// character before them. "_" leaves one note without a syllable (a nil entry).
func splitLyrics(text string) []*score.Lyric {
	var lyrics []*score.Lyric
	for _, word := range strings.Fields(text) {
		if word == "_" {
			lyrics = append(lyrics, nil)
			continue
		}
		parts := strings.FieldsFunc(word, func(char rune) bool { return char == '-' || char == '‐' })
		for index, part := range parts {
			if pieces := cjkSyllables(part); len(pieces) > 0 {
				for _, piece := range pieces {
					lyrics = append(lyrics, &score.Lyric{Text: piece, Syllabic: "single"})
				}
				continue
			}
			mark := "middle"
			switch {
			case len(parts) == 1:
				mark = "single"
			case index == 0:
				mark = "begin"
			case index+1 == len(parts):
				mark = "end"
			}
			lyrics = append(lyrics, &score.Lyric{Text: part, Syllabic: mark})
		}
	}
	return lyrics
}

// cjkSyllables splits a part that contains CJK characters, or returns nil when it has none.
// Each CJK character is a syllable and a run of other letters stays one word. Opening
// punctuation joins the next syllable, other punctuation the previous one.
func cjkSyllables(part string) []string {
	if !strings.ContainsFunc(part, isCJK) {
		return nil
	}
	var pieces []string
	pending, word := "", ""
	flush := func() {
		if word != "" {
			pieces = append(pieces, pending+word)
			pending, word = "", ""
		}
	}
	for _, char := range part {
		switch {
		case isCJK(char):
			flush()
			pieces = append(pieces, pending+string(char))
			pending = ""
		case unicode.Is(unicode.Ps, char) || unicode.Is(unicode.Pi, char):
			flush()
			pending += string(char)
		case word == "" && len(pieces) > 0 && (attachesToPrevious(char) || unicode.IsPunct(char) || unicode.IsMark(char)):
			pieces[len(pieces)-1] += string(char)
		default:
			word += string(char)
		}
	}
	flush()
	if pending != "" {
		pieces[len(pieces)-1] += pending
	}
	return pieces
}

func isCJK(char rune) bool {
	return !attachesToPrevious(char) && (unicode.In(char, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) ||
		char == 'ー' || char == '〇')
}

func attachesToPrevious(char rune) bool {
	return strings.ContainsRune("ぁぃぅぇぉっゃゅょゎゕゖァィゥェォッャュョヮヵヶㇰㇱㇲㇳㇴㇵㇶㇷㇸㇹㇺㇻㇼㇽㇾㇿ々ゝゞヽヾ", char)
}
