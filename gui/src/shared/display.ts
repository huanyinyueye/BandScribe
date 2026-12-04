import { Key, t } from './i18n';

const familyKeys: Record<string, Key> = {
  vocals: 'shared.familyVocals', drums: 'shared.familyDrums', bass: 'shared.familyBass',
  guitar: 'shared.familyGuitar', piano: 'shared.familyPiano', other: 'shared.familyOther',
};

export const familyLabel = (family: string) => (familyKeys[family] ? t(familyKeys[family]) : family);

export function fmtTime(seconds: number): string {
  return `${Math.floor(seconds / 60)}:${String(Math.floor(seconds % 60)).padStart(2, '0')}`;
}
