const familyLabels: Record<string, string> = {
  vocals: '人聲', drums: '鼓', bass: '貝斯', guitar: '吉他', piano: '鋼琴', other: '其他',
};

export const familyLabel = (family: string) => familyLabels[family] ?? family;

export function fmtTime(seconds: number): string {
  return `${Math.floor(seconds / 60)}:${String(Math.floor(seconds % 60)).padStart(2, '0')}`;
}
