import type * as alphaTab from '@coderline/alphatab';
import { t } from '../shared/i18n';
import { musicXmlFormats, readMusicXml } from './musicXml';

export function readReference(data: ArrayBuffer, filename: string, engine: typeof alphaTab, settings?: alphaTab.Settings) {
  const extension = filename.slice(filename.lastIndexOf('.')).toLowerCase();
  return musicXmlFormats.includes(extension)
    ? readMusicXml(data, engine, settings).score
    : engine.importer.ScoreLoader.loadScoreFromBytes(new Uint8Array(data), settings);
}

export async function validateReference(file: File) {
  const engine = await import('@coderline/alphatab');
  try {
    const score = readReference(await file.arrayBuffer(), file.name, engine);
    if (!score.tracks.length || !score.masterBars.length) throw new Error();
  } catch {
    throw new Error(t('scoreio.refReadFailed'));
  }
}
