package midiimport

import (
	"encoding/binary"
	"strings"
	"testing"
)

// smf builds a format-0 file from raw track bytes.
func smf(ppq int, events ...byte) []byte {
	out := []byte("MThd\x00\x00\x00\x06\x00\x00\x00\x01")
	out = binary.BigEndian.AppendUint16(out, uint16(ppq))
	out = append(out, "MTrk"...)
	out = binary.BigEndian.AppendUint32(out, uint32(len(events)))
	return append(out, events...)
}

func TestReadParsesWhatWritersEmit(t *testing.T) {
	// PPQ 100 (not a multiple of 24); running status; note-on velocity 0 as note-off;
	// a drum hit on channel 10; a 3/4 meter and a key of D major.
	data := smf(100,
		0x00, 0xff, 0x58, 0x04, 3, 2, 24, 8,
		0x00, 0xff, 0x59, 0x02, 2, 0,
		0x00, 0xc0, 40, // violin
		0x00, 0x90, 60, 90,
		0x32, 64, 80, // running status: E4 on after an eighth
		0x32, 60, 0, // C4 off by velocity 0 after a quarter
		0x00, 64, 0,
		0x00, 0x99, 36, 100,
		0x19, 0x89, 36, 0,
		0x00, 0xff, 0x2f, 0x00,
	)
	sheet, err := Read(data, "t")
	if err != nil {
		t.Fatal(err)
	}
	if len(sheet.Tracks) != 2 || sheet.Tracks[1].Kind != "drums" || sheet.Tracks[0].Info["instrument"] != "violin" {
		t.Fatalf("tracks = %+v", sheet.Tracks)
	}
	if bar := sheet.Bars[0]; bar.Numerator != 3 || bar.Denominator != 4 {
		t.Fatalf("meter = %d/%d", bar.Numerator, bar.Denominator)
	}
	if fifths, _ := sheet.KeyFifths(); fifths != 2 {
		t.Fatalf("key fifths = %d", fifths)
	}
	notes := sheet.Tracks[0].Notes
	if len(notes) != 2 || notes[0].Pitch != 60 || notes[0].DurQ.String() != "1/1" ||
		notes[1].Pitch != 64 || notes[1].PosQ.String() != "1/2" || notes[1].DurQ.String() != "1/2" {
		t.Fatalf("notes = %+v", notes)
	}
}

func TestReadRejectsWhatItCannotPlace(t *testing.T) {
	for name, data := range map[string][]byte{
		"not midi":  []byte("RIFF0000WAVE"),
		"smpte":     append([]byte("MThd\x00\x00\x00\x06\x00\x00\x00\x01\xe7\x28"), "MTrk\x00\x00\x00\x00"...),
		"truncated": smf(96, 0x00, 0x90, 60),
		"no notes":  smf(96, 0x00, 0xff, 0x2f, 0x00),
		"meter 3/3": smf(96, 0x00, 0xff, 0x58, 0x04, 3, 7, 24, 8, 0x00, 0x90, 60, 90, 0x60, 60, 0),
	} {
		if _, err := Read(data, "t"); err == nil || strings.Contains(err.Error(), "panic") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
