import * as alphaTab from '@coderline/alphatab';
import { exportMidi } from './exportMidi';
import { t } from '../shared/i18n';
import { normalizeSinglePassRepeat } from '../review/playbackRepeats';

export type PartFormat = 'gp' | 'mid' | 'musicxml';

export function exportScorePart(score: alphaTab.model.Score, index: number, format: 'gp' | 'mid', voice?: number): Uint8Array {
  const data = alphaTab.model.JsonConverter.scoreToJsObject(score);
  const tracks = data?.get('tracks');
  if (!data || !Array.isArray(tracks) || !tracks[index]) throw new Error(t('export.pdfNoTrack'));

  data.set('tracks', [tracks[index]]);
  data.delete('backingtrack');
  if (voice != null) {
    for (const staff of tracks[index].get('staves')) {
      for (const bar of staff.get('bars')) {
        const selected = bar.get('voices')[voice - 1];
        bar.set('voices', selected ? [selected] : []);
      }
    }
  }
  const part = alphaTab.model.JsonConverter.jsObjectToScore(data);
  if (format === 'gp') return new alphaTab.exporter.Gp7Exporter().export(normalizeSinglePassRepeat(part, alphaTab));

  return exportMidi(part, alphaTab);
}

/** Mirrors internal/gui ExportFilename: run outputs are named after the project. */
export function exportFilename(project: string, file: string) {
  const dot = file.lastIndexOf('.');
  const ext = dot > 0 ? file.slice(dot) : '';
  const stem = dot > 0 ? file.slice(0, dot) : file;
  const name = project.trim().replace(/[<>:"/\\|?*\u0000-\u001f]/g, '_');
  if (!name) return file;
  if (stem === 'input') return name + ext;
  if (stem === 'corrected') return t('export.correctedName', { name }) + ext;
  return file;
}

export function downloadScorePart(data: Uint8Array | string, title: string, format: PartFormat, part?: { name: string; index: number }) {
  const safe = (name: string) => name.replace(/[<>:"/\\|?*\u0000-\u001f]/g, '_').trim();
  const mime = { gp: 'application/octet-stream', mid: 'audio/midi', musicxml: 'application/vnd.recordare.musicxml+xml' };
  const blob = new Blob([typeof data === 'string' ? data : new Uint8Array(data).buffer], { type: mime[format] });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  const suffix = part ? ` - ${part.index + 1} ${safe(part.name) || 'Track'}` : '';
  link.download = `${safe(title) || 'score'}${suffix}.${format}`;
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 30_000);
}
