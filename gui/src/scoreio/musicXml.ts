import type * as alphaTab from '@coderline/alphatab';
import { t } from '../shared/i18n';

export const musicXmlFormats = ['.musicxml', '.mxl', '.xml'];

export function readMusicXml(data: ArrayBuffer, engine: typeof alphaTab, settings = new engine.Settings()) {
  const reader = engine.Environment.buildImporters().find((candidate) => candidate.name === 'MusicXML');
  if (!reader || !('_extractMusicXml' in reader) || typeof reader._extractMusicXml !== 'function') {
    throw new Error(t('scoreio.noXmlReader'));
  }
  reader.init(engine.io.ByteBuffer.fromBuffer(new Uint8Array(data)), settings);
  const source = reader._extractMusicXml();
  const xml = new DOMParser().parseFromString(source, 'application/xml');
  if (xml.getElementsByTagName('parsererror').length) throw new Error(t('scoreio.musicXmlFailed'));

  let changed = false;
  let starts = 0;
  let stops = 0;
  for (const note of xml.getElementsByTagNameNS('*', 'note')) {
    const children = [...note.children];
    const notations = children.filter((child) => child.localName === 'notations');
    const tied = children.filter((child) => child.localName === 'tied').concat(
      notations.flatMap((entry) => [...entry.children].filter((child) => child.localName === 'tied')),
    );
    const ties = children.filter((child) => child.localName === 'tie');
    const hasType = (entries: Element[], type: string) => entries.some((entry) => entry.getAttribute('type') === type);
    const playback = ['stop', 'start'].filter((type) => hasType(ties, type) || hasType(tied, type));
    if (playback.includes('start')) starts++;
    if (playback.includes('stop')) stops++;
    if (playback.every((type) => hasType(tied, type))) continue;

    const notation = notations[0] ?? note.appendChild(xml.createElementNS(note.namespaceURI, 'notations'));
    for (const type of playback) {
      const entry = tied.find((candidate) => candidate.getAttribute('type') === type)
        ?? xml.createElementNS(note.namespaceURI, 'tied');
      entry.setAttribute('type', type);
      notation.appendChild(entry);
    }
    changed = true;
  }
  const prepared = changed ? new XMLSerializer().serializeToString(xml) : source;
  reader.init(engine.io.ByteBuffer.fromBuffer(new TextEncoder().encode(prepared)), settings);
  const score = reader.readScore();
  let linked = 0;
  for (const track of score.tracks) for (const staff of track.staves) for (const bar of staff.bars) {
    for (const voice of bar.voices) for (const beat of voice.beats) for (const note of beat.notes) {
      if (note.isTieDestination && note.tieOrigin) linked++;
    }
  }
  return { score, completeTies: linked === starts && linked === stops };
}
