import type { ReactNode } from 'react';

// Notation glyphs on the same 16px grid as icons.tsx.
type P = { size?: number };
function S({ size = 16, children }: P & { children: ReactNode }) {
  return (
    <svg viewBox="0 0 16 16" width={size} height={size} aria-hidden="true" focusable="false"
      fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" strokeLinejoin="round">
      {children}
    </svg>
  );
}

export const N = {
  crescendo: (p: P) => <S {...p}><path d="M14 4 2 8l12 4" /></S>,
  decrescendo: (p: P) => <S {...p}><path d="M2 4l12 4-12 4" /></S>,
  fermata: (p: P) => <S {...p}><path d="M2.5 11a5.5 5.5 0 0 1 11 0" /><circle cx="8" cy="10" r=".9" fill="currentColor" stroke="none" /></S>,
  tenuto: (p: P) => <S {...p}><path d="M3 8h10" strokeWidth={2} /></S>,
  staccato: (p: P) => <S {...p}><circle cx="8" cy="8" r="1.6" fill="currentColor" stroke="none" /></S>,
  accent: (p: P) => <S {...p}><path d="M3 4.5 13 8 3 11.5" /></S>,
  marcato: (p: P) => <S {...p}><path d="M4 12.5 8 3.5l4 9" /></S>,
  grace: (p: P) => (
    <S {...p}>
      <ellipse cx="4.5" cy="10" rx="1.6" ry="1.1" fill="currentColor" stroke="none" />
      <path d="M6 9.5V3.5c.6 1.2 2 1.5 2 2.8M3.5 8.5 8 5" strokeWidth={1.2} />
      <ellipse cx="11" cy="12" rx="2.2" ry="1.5" fill="currentColor" stroke="none" />
      <path d="M13.1 11.5V3" />
    </S>
  ),
  text: (p: P) => <S {...p}><path d="M3 4h10M8 4v9M6 13h4" /></S>,
  segno: (p: P) => <S {...p}><path d="M11 4.5c-.5-1.5-4.5-1.75-5 .25-.6 2.4 5 2.75 4.4 5.5-.5 2-4.4 1.5-5.4.25M3.5 12.5l9-9" /><circle cx="4.5" cy="7" r=".7" fill="currentColor" stroke="none" /><circle cx="11.5" cy="9" r=".7" fill="currentColor" stroke="none" /></S>,
  coda: (p: P) => <S {...p}><ellipse cx="8" cy="8" rx="3.5" ry="4.5" /><path d="M8 1.5v13M2 8h12" /></S>,
  ritardando: (p: P) => <S {...p}><path d="M2 5h12M2 8h8M2 11h4" /></S>,
  accelerando: (p: P) => <S {...p}><path d="M2 5h4M2 8h8M2 11h12" /></S>,
  hand: (p: P) => <S {...p}><path d="M5 8.5V3.75a1 1 0 0 1 2 0V7.5M7 7V2.75a1 1 0 0 1 2 0V7M9 7.25V3.75a1 1 0 0 1 2 0V8.5M11 6.5a1 1 0 0 1 2 0V9a5 5 0 0 1-5 5 4.5 4.5 0 0 1-3.6-1.8L2.6 9.8a1 1 0 0 1 1.6-1.2L5 9.5" /></S>,
};

// A dynamic mark set in the italic serif that printed music uses.
export function DynamicGlyph({ mark }: { mark: string }) {
  return <span className="dyn-glyph" aria-hidden="true">{mark}</span>;
}
