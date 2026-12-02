// Drum glyphs on the shared 16px grid (see icons.tsx): a kit piece is drawn as its notehead on
// a small percussion staff, the articulations as the marks a drummer reads on the page.
import type { ReactNode } from 'react';

type P = { size?: number; className?: string };

function Svg({ size = 16, className, children, box = '0 0 16 16' }: P & { box?: string; children: ReactNode }) {
  const [, , w, h] = box.split(' ').map(Number);
  return (
    <svg viewBox={box} width={(size * w) / h} height={size} className={className} aria-hidden="true"
      focusable="false" fill="none" stroke="currentColor" strokeWidth={1.5} strokeLinecap="round" strokeLinejoin="round">
      {children}
    </svg>
  );
}

// Staff line 0 is the top line (F5) as in Guitar Pro; each step is half a line gap.
const GAP = 2.2;
const TOP = 5;
const yOf = (staffLine: number) => TOP + (staffLine * GAP) / 2;

function Head({ notehead, y }: { notehead: string; y: number }) {
  const x = 12;
  switch (notehead) {
    case 'x':
      return <path d={`M${x - 1.7} ${y - 1.7}l3.4 3.4M${x + 1.7} ${y - 1.7}l-3.4 3.4`} strokeWidth={1.4} />;
    case 'circle-x':
      return <g strokeWidth={1.1}><circle cx={x} cy={y} r={2.1} /><path d={`M${x - 1.4} ${y - 1.4}l2.8 2.8M${x + 1.4} ${y - 1.4}l-2.8 2.8`} /></g>;
    case 'diamond':
      return <path d={`M${x} ${y - 2}l2 2-2 2-2-2z`} strokeWidth={1.2} />;
    default:
      return <ellipse cx={x} cy={y} rx={2.1} ry={1.5} transform={`rotate(-20 ${x} ${y})`} fill="currentColor" stroke="none" />;
  }
}

/** One kit piece: its notehead at its place on the five-line drum staff, with ledger lines. */
export function PieceGlyph({ staffLine, notehead, foot, size = 32 }: { staffLine: number; notehead: string; foot: boolean; size?: number }) {
  const y = yOf(staffLine);
  const ledgers: number[] = [];
  for (let line = -2; line >= staffLine; line -= 2) ledgers.push(yOf(line));
  for (let line = 10; line <= staffLine; line += 2) ledgers.push(yOf(line));
  return (
    <Svg size={size} box="0 -3 24 23">
      <g strokeWidth={0.6} opacity={0.45}>
        {[0, 2, 4, 6, 8].map((line) => <path key={line} d={`M2 ${yOf(line)}h20`} />)}
      </g>
      {ledgers.map((ly) => <path key={ly} d={`M8.5 ${ly}h7`} strokeWidth={0.8} />)}
      <Head notehead={notehead} y={y} />
      <path d={foot ? `M10.1 ${y}v4` : `M13.9 ${y}v-4`} strokeWidth={1} />
    </Svg>
  );
}

export const D = {
  /** Ghost note: a notehead in parentheses. */
  ghost: (p: P) => <Svg {...p}><path d="M4.5 3.5c-2 2.6-2 6.4 0 9M11.5 3.5c2 2.6 2 6.4 0 9" /><circle cx="8" cy="8" r="1.6" fill="currentColor" stroke="none" /></Svg>,
  /** Accent: the > wedge. */
  accent: (p: P) => <Svg {...p}><path d="M3.5 4.5 12.5 8l-9 3.5" /></Svg>,
  /** Strong accent (marcato): the ^ roof. */
  marcato: (p: P) => <Svg {...p}><path d="M4 12 8 3.5l4 8.5" /></Svg>,
  /** Flam: a slashed grace note leaning on the main note. */
  flam: (p: P) => (
    <Svg {...p}>
      <ellipse cx="4.2" cy="11.2" rx="1.5" ry="1.1" transform="rotate(-20 4.2 11.2)" fill="currentColor" stroke="none" />
      <path d="M5.5 10.8V5M3.3 8.8l4.4-2.6" strokeWidth={1.1} />
      <ellipse cx="10.6" cy="12" rx="2.2" ry="1.6" transform="rotate(-20 10.6 12)" fill="currentColor" stroke="none" />
      <path d="M12.6 11.4V2.5" />
    </Svg>
  ),
  /** Choke: a cymbal grabbed right after the hit. */
  choke: (p: P) => (
    <Svg {...p}>
      <path d="M2 7.5c2-1.6 10-1.6 12 0M8 6.3V4.5" />
      <path d="M5.5 10.5c.9 1.7 4.1 1.7 5 0M5.5 10.5v-1.2M10.5 10.5v-1.2M8 11.6V9.2" strokeWidth={1.2} />
    </Svg>
  ),
  /** Replace one piece with another across the selected bars. */
  swap: (p: P) => <Svg {...p}><path d="M3 5.5h9.5M10 3l2.5 2.5L10 8M13 10.5H3.5M6 8l-2.5 2.5L6 13" /></Svg>,
};
