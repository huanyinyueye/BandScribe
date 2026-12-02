import type * as alphaTab from '@coderline/alphatab';
import { normalizeSinglePassRepeat } from '../review/playbackRepeats';

const melodicChannels = [0, 1, 2, 3, 4, 5, 6, 7, 8, 10, 11, 12, 13, 14, 15];

export function exportMidi(score: alphaTab.model.Score, engine: typeof alphaTab): Uint8Array {
  const normalized = normalizeSinglePassRepeat(score, engine);
  const part = normalized === score
    ? engine.model.JsonConverter.jsObjectToScore(engine.model.JsonConverter.scoreToJsObject(score))
    : normalized;
  const midi = new engine.midi.MidiFile();
  midi.format = engine.midi.MidiFileFormat.MultiTrack;
  let melodicTracks = 0;
  const tracksPerPort = Math.floor(melodicChannels.length / 2);
  const ports = part.tracks.map((track) => {
    const playback = track.playbackInfo;
    if (track.isPercussion) {
      playback.primaryChannel = playback.secondaryChannel = 9;
      return 0;
    }
    const port = Math.floor(melodicTracks / tracksPerPort);
    const offset = (melodicTracks % tracksPerPort) * 2;
    playback.primaryChannel = port * 16 + melodicChannels[offset];
    playback.secondaryChannel = port * 16 + melodicChannels[offset + 1];
    melodicTracks++;
    return port;
  });
  new engine.midi.MidiFileGenerator(part, null, new engine.midi.AlphaSynthMidiFileHandler(midi, true)).generate();
  class MidiPort extends engine.midi.MidiEvent {
    constructor(track: number, private port: number) {
      super(track, 0, engine.midi.MidiEventType.Meta);
    }
    writeTo(stream: Parameters<alphaTab.midi.MidiEvent['writeTo']>[0]) {
      stream.writeByte(0xff);
      stream.writeByte(0x21);
      stream.writeByte(1);
      stream.writeByte(this.port);
    }
  }
  for (const [index, port] of ports.entries()) {
    if (port > 0) midi.tracks[index].events.unshift(new MidiPort(index, port));
  }
  return midi.toBinary();
}
