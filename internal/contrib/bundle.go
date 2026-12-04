package contrib

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"bandscribe/internal/audio"
	"bandscribe/internal/score"
	"bandscribe/internal/scoreops"
)

const (
	Schema          = 1
	maxFeatureBytes = 40 << 10 // packed spectrogram bytes per song; later bars keep notes only
	MaxSealedBytes  = 256 << 10
	featureFPS      = 20
	featureLowMIDI  = 24
	featureBins     = 85 // MIDI 24..108
	featureDBFloor  = -80.0
	featureFFTSize  = 4096
	featureMaxBarSe = 8.0 // longer bars keep notes but no feature
)

// ErrNothingToShare means the song has no saved note corrections.
var ErrNothingToShare = errors.New("no corrected bars to share")

// Bundle is the plaintext a contribution seals: corrected bars with the
// model's own notes for them and a coarse spectrogram of the stem. It holds no
// title, file name, path, lyrics or audio.
type Bundle struct {
	Schema         int               `json:"schema"`
	ContributionID string            `json:"contribution_id"`
	OwnerHash      string            `json:"owner_hash"`
	Created        string            `json:"created"` // UTC day
	AppVersion     string            `json:"app_version"`
	ConsentVersion int               `json:"consent_version"`
	Revision       int               `json:"revision"`
	Models         map[string]string `json:"models"`
	Song           SongInfo          `json:"song"`
	Bars           []BarSample       `json:"bars"`
}

type SongInfo struct {
	Bars        int         `json:"bars"`
	BarsChanged int         `json:"bars_changed"`
	Tracks      []TrackInfo `json:"tracks"`
}

type TrackInfo struct {
	ID     string `json:"id"`
	Family string `json:"family"`
	Kind   string `json:"kind"`
	Tuning []int  `json:"tuning,omitempty"`
	Capo   int    `json:"capo,omitempty"`
}

type BarSample struct {
	Index       int           `json:"index"`
	Numerator   int           `json:"numerator"`
	Denominator int           `json:"denominator"`
	BPM         float64       `json:"bpm"`
	Seconds     float64       `json:"seconds"`
	BeatTimes   []float64     `json:"beat_times,omitempty"` // seconds from the bar start
	Tracks      []TrackSample `json:"tracks"`
}

type TrackSample struct {
	ID        string   `json:"id"`
	Model     [][]any  `json:"model"`
	Corrected [][]any  `json:"corrected"`
	Feature   *Feature `json:"feature,omitempty"`
}

// Feature is a semitone log-magnitude spectrogram, frames × bins, row-major,
// 4-bit levels packed two per byte (high nibble first): 0 = featureDBFloor
// dBFS, 15 = 0 dBFS.
type Feature struct {
	Stem    string `json:"stem"`
	FPS     int    `json:"fps"`
	LowMIDI int    `json:"low_midi"`
	Bins    int    `json:"bins"`
	Bits    int    `json:"bits"`
	Frames  int    `json:"frames"`
	Data    []byte `json:"data"`
}

type BuildOptions struct {
	AppVersion     string
	ConsentVersion int
	InstallSecret  []byte
	Now            time.Time
}

// Summary describes a built bundle locally; Title never leaves the machine.
type Summary struct {
	ContributionID string    `json:"contribution_id"`
	BaseHash       string    `json:"base_score_sha256"`
	Revision       int       `json:"revision"`
	BarsChanged    int       `json:"bars_changed"`
	FeatureBars    int       `json:"feature_bars"`
	Tracks         []string  `json:"tracks"`
	PlainBytes     int       `json:"plain_bytes"`
	SealedBytes    int       `json:"sealed_bytes"`
	EditedAt       time.Time `json:"edited_at"`
}

// EditState reports the saved correction revision of a project and when it was
// last written, without building anything.
func EditState(project string) (hash string, revision int, edited time.Time, err error) {
	_, hash, err = scoreops.Original(project)
	if err != nil {
		return "", 0, time.Time{}, err
	}
	path := filepath.Join(project, "corrections", hash, "score.json")
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return hash, 0, time.Time{}, nil
	}
	if err != nil {
		return "", 0, time.Time{}, err
	}
	var stored struct {
		Revision int `json:"revision"`
	}
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &stored)
	}
	return hash, stored.Revision, info.ModTime(), err
}

func ContributionID(secret []byte, baseHash string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(baseHash))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

func OwnerHash(secret []byte) string {
	sum := sha256.Sum256(secret)
	return hex.EncodeToString(sum[:])
}

// Build reads one project's model score, its saved corrections and stems, and
// returns the gzip'd bundle JSON. One CPU pass, no model.
func Build(ctx context.Context, project string, options BuildOptions) ([]byte, Summary, error) {
	data, hash, err := scoreops.Original(project)
	if err != nil {
		return nil, Summary{}, err
	}
	model, err := score.Parse(data)
	if err != nil {
		return nil, Summary{}, err
	}
	record, editedHash, err := scoreops.Load(project)
	if err != nil {
		return nil, Summary{}, err
	}
	if editedHash != hash || record.Revision <= 0 {
		return nil, Summary{}, ErrNothingToShare
	}
	_, _, editedAt, err := EditState(project)
	if err != nil {
		return nil, Summary{}, err
	}
	edited := record.Score

	bundle := Bundle{
		Schema:         Schema,
		ContributionID: ContributionID(options.InstallSecret, hash),
		OwnerHash:      OwnerHash(options.InstallSecret),
		Created:        options.Now.UTC().Format("2006-01-02"),
		AppVersion:     options.AppVersion,
		ConsentVersion: options.ConsentVersion,
		Revision:       record.Revision,
		Models:         modelVersions(project),
		Song:           SongInfo{Bars: len(edited.Bars)},
	}
	summary := Summary{ContributionID: bundle.ContributionID, BaseHash: hash, Revision: record.Revision, EditedAt: editedAt}

	modelTracks := map[string]*score.Track{}
	for index := range model.Tracks {
		modelTracks[model.Tracks[index].ID] = &model.Tracks[index]
	}
	type pair struct{ model, edited *score.Track }
	var shared []pair
	for index := range edited.Tracks {
		track := &edited.Tracks[index]
		if original := modelTracks[track.ID]; original != nil {
			shared = append(shared, pair{original, track})
		}
	}

	features, featureBytes := 0, 0
	for bar := range edited.Bars {
		var samples []TrackSample
		for _, tracks := range shared {
			before, after := barNotes(tracks.model, bar), barNotes(tracks.edited, bar)
			if notesEqual(before, after) {
				continue
			}
			sample := TrackSample{ID: tracks.edited.ID, Model: encodeNotes(before, true), Corrected: encodeNotes(after, false)}
			info := edited.Bars[bar]
			if featureBytes < maxFeatureBytes && info.EndTime-info.StartTime <= featureMaxBarSe {
				feature, err := stemFeature(ctx, project, tracks.edited.ID, info.StartTime, info.EndTime)
				if err != nil && ctx.Err() != nil {
					return nil, Summary{}, ctx.Err()
				}
				switch {
				case feature == nil:
				case featureBytes+len(feature.Data) <= maxFeatureBytes:
					sample.Feature = feature
					features++
					featureBytes += len(feature.Data)
				default:
					featureBytes = maxFeatureBytes // budget spent: later bars keep notes only
				}
			}
			samples = append(samples, sample)
			if !slices.Contains(summary.Tracks, tracks.edited.ID) {
				summary.Tracks = append(summary.Tracks, tracks.edited.ID)
			}
		}
		if len(samples) == 0 {
			continue
		}
		info := edited.Bars[bar]
		sample := BarSample{Index: bar, Numerator: info.Numerator, Denominator: info.Denominator,
			BPM: round(info.BPM, 100), Seconds: round(info.EndTime-info.StartTime, 1000), Tracks: samples}
		for _, beat := range info.BeatTimes {
			sample.BeatTimes = append(sample.BeatTimes, round(beat-info.StartTime, 1000))
		}
		bundle.Bars = append(bundle.Bars, sample)
	}
	if len(bundle.Bars) == 0 {
		return nil, Summary{}, ErrNothingToShare
	}
	for _, id := range summary.Tracks {
		track := edited.Tracks[slices.IndexFunc(edited.Tracks, func(t score.Track) bool { return t.ID == id })]
		bundle.Song.Tracks = append(bundle.Song.Tracks, TrackInfo{ID: track.ID, Family: track.Family, Kind: track.Kind,
			Tuning: track.Tuning, Capo: track.Capo})
	}
	bundle.Song.BarsChanged = len(bundle.Bars)
	summary.BarsChanged, summary.FeatureBars = len(bundle.Bars), features

	plain, err := json.Marshal(bundle)
	if err != nil {
		return nil, Summary{}, err
	}
	summary.PlainBytes = len(plain)
	compressed, err := gzipBytes(plain)
	return compressed, summary, err
}

func modelVersions(project string) map[string]string {
	var manifest struct {
		Models map[string]struct {
			Version string `json:"version"`
		} `json:"models"`
	}
	versions := map[string]string{}
	if data, err := os.ReadFile(filepath.Join(project, "run", "manifest.json")); err == nil && json.Unmarshal(data, &manifest) == nil {
		for id, model := range manifest.Models {
			versions[id] = model.Version
		}
	}
	return versions
}

func barNotes(track *score.Track, bar int) []score.Note {
	var notes []score.Note
	for _, note := range track.Notes {
		if note.Bar == bar {
			notes = append(notes, note)
		}
	}
	slices.SortStableFunc(notes, func(a, b score.Note) int {
		if order := a.PosQ.Cmp(b.PosQ); order != 0 {
			return order
		}
		return a.Pitch - b.Pitch
	})
	return notes
}

func noteKey(note score.Note) string {
	var text strings.Builder
	fmt.Fprintf(&text, "%s %s %d %v %v %d", note.PosQ, note.DurQ, note.Pitch, intOrNil(note.String), intOrNil(note.Fret), note.VoiceNumber())
	for _, technique := range note.Techniques {
		fmt.Fprintf(&text, " %s:%d", technique.Kind, technique.QuarterTones)
	}
	return text.String()
}

func notesEqual(a, b []score.Note) bool {
	return slices.EqualFunc(a, b, func(x, y score.Note) bool { return noteKey(x) == noteKey(y) })
}

// encodeNotes: [pos_q, dur_q, pitch, string, fret, voice, techniques, conf (model side only)].
func encodeNotes(notes []score.Note, withConf bool) [][]any {
	out := [][]any{}
	for _, note := range notes {
		var techniques []string
		for _, technique := range note.Techniques {
			techniques = append(techniques, string(technique.Kind))
		}
		row := []any{note.PosQ.String(), note.DurQ.String(), note.Pitch, intOrNil(note.String), intOrNil(note.Fret), note.VoiceNumber(), techniques}
		if withConf {
			row = append(row, round(note.Conf, 1000))
		}
		out = append(out, row)
	}
	return out
}

func intOrNil(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func round(value, scale float64) float64 { return math.Round(value*scale) / scale }

// stemFeature returns nil when the track has no stem file.
func stemFeature(ctx context.Context, project, stem string, start, end float64) (*Feature, error) {
	if end <= start || start < 0 {
		return nil, nil
	}
	path := filepath.Join(project, "run", "stems", stem+".wav")
	if _, err := os.Stat(path); err != nil {
		return nil, nil
	}
	const pad = 0.1 // seconds, more than half an FFT window at 44.1 kHz
	samples, first, err := audio.ReadWAVSection(ctx, path, max(0, start-pad), end+pad)
	if err != nil {
		return nil, err
	}
	mono := make([]float64, samples.Frames())
	for frame := range mono {
		var sum float64
		for channel := range samples.Channels {
			sum += float64(samples.Data[frame*samples.Channels+channel])
		}
		mono[frame] = sum / float64(samples.Channels)
	}
	rate := float64(samples.Rate)
	offset := start*rate - float64(first) // bar start inside mono
	frames := int(math.Round((end - start) * featureFPS))
	feature := &Feature{Stem: stem, FPS: featureFPS, LowMIDI: featureLowMIDI, Bins: featureBins, Bits: 4, Frames: frames}
	levels := make([]byte, 0, frames*featureBins)

	window := make([]float64, featureFFTSize)
	var windowSum float64
	for index := range window {
		window[index] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(index)/featureFFTSize)
		windowSum += window[index]
	}
	binOf := make([]int, featureFFTSize/2)
	for index := range binOf {
		binOf[index] = -1
		if index == 0 {
			continue
		}
		midi := 69 + 12*math.Log2(float64(index)*rate/featureFFTSize/440)
		if bin := int(math.Round(midi)) - featureLowMIDI; bin >= 0 && bin < featureBins {
			binOf[index] = bin
		}
	}
	re, im := make([]float64, featureFFTSize), make([]float64, featureFFTSize)
	power := make([]float64, featureBins)
	for frame := range frames {
		center := offset + float64(frame)*rate/featureFPS
		begin := int(math.Round(center)) - featureFFTSize/2
		for index := range re {
			value := 0.0
			if at := begin + index; at >= 0 && at < len(mono) {
				value = mono[at]
			}
			re[index], im[index] = value*window[index], 0
		}
		fft(re, im)
		clear(power)
		for index, bin := range binOf {
			if bin >= 0 {
				magnitude := 2 * math.Hypot(re[index], im[index]) / windowSum
				power[bin] += magnitude * magnitude
			}
		}
		for _, value := range power {
			db := 10 * math.Log10(value+1e-12)
			level := (min(0, max(featureDBFloor, db)) - featureDBFloor) / -featureDBFloor
			levels = append(levels, byte(math.Round(level*15)))
		}
	}
	feature.Data = make([]byte, (len(levels)+1)/2)
	for index, level := range levels {
		feature.Data[index/2] |= level << (4 * (1 - index%2))
	}
	return feature, nil
}

// fft is an in-place iterative radix-2 transform; len must be a power of two.
func fft(re, im []float64) {
	n := len(re)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		angle := -2 * math.Pi / float64(size)
		wr, wi := math.Cos(angle), math.Sin(angle)
		for start := 0; start < n; start += size {
			cr, ci := 1.0, 0.0
			for k := range size / 2 {
				a, b := start+k, start+k+size/2
				tr := re[b]*cr - im[b]*ci
				ti := re[b]*ci + im[b]*cr
				re[b], im[b] = re[a]-tr, im[a]-ti
				re[a], im[a] = re[a]+tr, im[a]+ti
				cr, ci = cr*wr-ci*wi, cr*wi+ci*wr
			}
		}
	}
}
