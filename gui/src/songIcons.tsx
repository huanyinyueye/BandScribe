import type { ReactNode } from 'react';

// Song editor and technique glyphs, on the same 16px grid and 1.5px stroke as icons.tsx.
type P = { size?: number };
function S({ size = 16, children }: P & { children: ReactNode }) {
  return (
    <svg viewBox="0 0 16 16" width={size} height={size} aria-hidden="true" focusable="false"
      fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" strokeLinejoin="round">
      {children}
    </svg>
  );
}

export const SI = {
  // Whole-song transpose: a note with up and down arrows.
  transpose: (p: P) => <S {...p}><path d="M5.5 11.5V3.5" /><ellipse cx="4" cy="11.75" rx="1.6" ry="1.2" /><path d="M11.5 2.5v4.25M9.75 4.25l1.75-1.75 1.75 1.75M11.5 13.5V9.25M9.75 11.75l1.75 1.75 1.75-1.75" /></S>,
  // Tuning pegs on a headstock.
  tuning: (p: P) => <S {...p}><path d="M6 14V5.5L8 2l2 3.5V14" /><path d="M6 6.5H3.5M6 9.5H3.5M10 6.5h2.5M10 9.5h2.5" /><circle cx="3" cy="6.5" r=".6" fill="currentColor" /><circle cx="3" cy="9.5" r=".6" fill="currentColor" /><circle cx="13" cy="6.5" r=".6" fill="currentColor" /><circle cx="13" cy="9.5" r=".6" fill="currentColor" /></S>,
  // Chord diagram grid with dots.
  chord: (p: P) => <S {...p}><path d="M3.5 3h9M3.5 3v10.5M6.5 3v10.5M9.5 3v10.5M12.5 3v10.5M3.5 6.5h9M3.5 10h9" /><circle cx="6.5" cy="4.75" r="1" fill="currentColor" stroke="none" /><circle cx="9.5" cy="8.25" r="1" fill="currentColor" stroke="none" /></S>,
  // Speech line under a note: lyrics.
  lyrics: (p: P) => <S {...p}><path d="M6.5 8.5V2.5l5-1" /><ellipse cx="5" cy="8.5" rx="1.6" ry="1.2" /><path d="M2.5 12h4M8.5 12h5M2.5 14.25h7" /></S>,
  capo: (p: P) => <S {...p}><path d="M2.5 5h11M2.5 8h11M2.5 11h11" strokeWidth={1} /><rect x="6.25" y="2.5" width="3.5" height="11" rx="1" fill="currentColor" stroke="none" /></S>,
  wand: (p: P) => <S {...p}><path d="M3 13l7-7M9 3.5V2M12.5 7H14M11.5 4.5l1-1M5.5 3l.5 1.5M13 10l-1.5-.5" /><path d="M9.25 5.25l1.5 1.5" /></S>,
  paste: (p: P) => <S {...p}><rect x="3.5" y="3" width="9" height="11" rx="1" /><path d="M6 3V2h4v1M5.75 7h4.5M5.75 9.5h4.5M5.75 12h2.5" /></S>,
  range: (p: P) => <S {...p}><path d="M2.5 3v10M13.5 3v10M5 8h6M6.75 6.25 5 8l1.75 1.75M9.25 6.25 11 8l-1.75 1.75" /></S>,
  // Techniques.
  bend: (p: P) => <S {...p}><path d="M2.5 13.5h4c2.5 0 4-3 4-9.5" /><path d="M8.5 6l2-2.5 2 2.5" /></S>,
  bendRelease: (p: P) => <S {...p}><path d="M2 13.5c2.5 0 3-9 6-9s3.5 9 6 9" /><path d="M6 6.5l2-2.25 2 2.25" /></S>,
  preBend: (p: P) => <S {...p}><path d="M4 13.5V3.5h8.5" /><path d="M2.25 5.5 4 3.5l1.75 2" /></S>,
  preBendRelease: (p: P) => <S {...p}><path d="M3.5 13.5V3.5c4 0 5 10 9.5 10" /><path d="M1.75 5.5 3.5 3.5l1.75 2" /></S>,
  slideUp: (p: P) => <S {...p}><circle cx="3.5" cy="12" r="1.25" /><circle cx="12.5" cy="4" r="1.25" /><path d="M5 10.75l6-5.5" /></S>,
  slideDown: (p: P) => <S {...p}><circle cx="3.5" cy="4" r="1.25" /><circle cx="12.5" cy="12" r="1.25" /><path d="M5 5.25l6 5.5" /></S>,
  slideInBelow: (p: P) => <S {...p}><path d="M2 13l7-6" /><circle cx="11.5" cy="5.5" r="1.75" fill="currentColor" stroke="none" /></S>,
  slideInAbove: (p: P) => <S {...p}><path d="M2 3l7 6" /><circle cx="11.5" cy="10.5" r="1.75" fill="currentColor" stroke="none" /></S>,
  slideOutUp: (p: P) => <S {...p}><circle cx="4.5" cy="10.5" r="1.75" fill="currentColor" stroke="none" /><path d="M7 9l7-6" /></S>,
  slideOutDown: (p: P) => <S {...p}><circle cx="4.5" cy="5.5" r="1.75" fill="currentColor" stroke="none" /><path d="M7 7l7 6" /></S>,
  hammerOn: (p: P) => <S {...p}><path d="M3 10.5C3 6 13 6 13 10.5" /><path d="M5.5 13.5h1.5M5 11.5v4M7.5 11.5v4" strokeWidth={1.2} /><path d="M10 11.5v4M10 13.5h2M12 11.5v4" strokeWidth={1.2} /></S>,
  pullOff: (p: P) => <S {...p}><path d="M3 10.5C3 6 13 6 13 10.5" /><path d="M6.5 15.5v-4h1.25a1.1 1.1 0 0 1 0 2.2H6.5" strokeWidth={1.2} /></S>,
  tap: (p: P) => <S {...p}><path d="M5 3.5h6M8 3.5v6" /><path d="M5.5 13.5h5" /><path d="M8 10.5v1.5" /></S>,
  naturalHarmonic: (p: P) => <S {...p}><path d="M8 2.5 13.5 8 8 13.5 2.5 8z" /></S>,
  artificialHarmonic: (p: P) => <S {...p}><path d="M8 2.5 13.5 8 8 13.5 2.5 8z" /><path d="M8 6v4M6 8h4" strokeWidth={1.2} /></S>,
  vibrato: (p: P) => <S {...p}><path d="M1.5 8.5c1-1.5 2-1.5 3 0s2 1.5 3 0 2-1.5 3 0 2 1.5 3 0" /></S>,
  wideVibrato: (p: P) => <S {...p}><path d="M1.5 8c1.25-3.5 2.5-3.5 3.25 0s2 3.5 3.25 0 2-3.5 3.25 0 2 3.5 3.25 0" /></S>,
  palmMute: (p: P) => <S {...p}><path d="M2.5 11h2.5l1.25-3 1.5 6 1.5-6 1.25 3h3" /><path d="M3 4h2.5M4.25 2.5v3" strokeWidth={1.2} /></S>,
  letRing: (p: P) => <S {...p}><ellipse cx="4" cy="10" rx="1.75" ry="1.25" fill="currentColor" stroke="none" /><path d="M5.5 8.5c2-2 5.5-2 8 0" strokeDasharray="1.5 1.5" /></S>,
  deadNote: (p: P) => <S {...p}><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" /></S>,
  ghostNote: (p: P) => <S {...p}><path d="M4.5 3c-2 2.5-2 7.5 0 10M11.5 3c2 2.5 2 7.5 0 10" /><ellipse cx="8" cy="8" rx="1.9" ry="1.4" fill="currentColor" stroke="none" /></S>,
};
