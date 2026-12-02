import type { ReactNode } from 'react';

// Same 16px grid and 1.5px strokes as icons.tsx, for the keyboard panel only.
type P = { size?: number; className?: string };
function S({ size = 16, className, children }: P & { children: ReactNode }) {
  return (
    <svg viewBox="0 0 16 16" width={size} height={size} className={className} aria-hidden="true" focusable="false"
      fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" strokeLinejoin="round">
      {children}
    </svg>
  );
}

const upper = <path d="M5 2.5h9M5 4.5h9M5 6.5h9" />;
const lower = <path d="M5 9.5h9M5 11.5h9M5 13.5h9" />;

export const K = {
  // Two staves joined by a brace.
  grandStaff: (p: P) => <S {...p}>{upper}{lower}<path d="M3 2.5c-1.2 0-1 2.5-1 4 0 .9-.4 1.5-.9 1.5.5 0 .9.6.9 1.5 0 1.5-.2 4 1 4" /></S>,
  // A note pinned to the upper or lower staff.
  rightHand: (p: P) => <S {...p}>{upper}<path d="M5 9.5h9M5 11.5h9M5 13.5h9" opacity=".35" /><circle cx="9.5" cy="4.5" r="1.6" fill="currentColor" stroke="none" /></S>,
  leftHand: (p: P) => <S {...p}><path d="M5 2.5h9M5 4.5h9M5 6.5h9" opacity=".35" />{lower}<circle cx="9.5" cy="11.5" r="1.6" fill="currentColor" stroke="none" /></S>,
  autoHand: (p: P) => <S {...p}>{upper}{lower}<path d="M2.5 5.5v5M1 9l1.5 1.5L4 9" /></S>,
  // The split line between the hands.
  split: (p: P) => <S {...p}><path d="M2 8h12" strokeDasharray="1.5 2" /><path d="M8 2.5v3M6.5 4 8 5.5 9.5 4M8 13.5v-3M6.5 12 8 10.5 9.5 12" /></S>,
  // A sustain pedal: lever on a hinge.
  pedal: (p: P) => <S {...p}><path d="M2.5 12.5h11M4 12.5 12 6.5l1.25 1.5" /><circle cx="4" cy="12.5" r="1" /></S>,
  pedalOff: (p: P) => <S {...p}><path d="M2.5 12.5h11M4 12.5 12 6.5l1.25 1.5M3 3l10 10" /></S>,
  // Written pitch vs concert pitch.
  transpose: (p: P) => <S {...p}><ellipse cx="5" cy="11.5" rx="2.2" ry="1.6" /><path d="M7.2 11.5V3.5M11.5 3v10M9.75 4.75 11.5 3l1.75 1.75M9.75 11.25l1.75 1.75 1.75-1.75" /></S>,
  crossing: (p: P) => <S {...p}><path d="M2.5 4.5 13.5 11.5M2.5 11.5 13.5 4.5" /></S>,
};
