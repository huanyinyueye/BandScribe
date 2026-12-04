// A fretboard chord box: low string on the left, nut on top (or the starting fret beside it).
// frets are listed from string 1 (highest) down; -1 = muted, 0 = open.
export function ChordDiagram({ frets, label }: { frets: readonly number[]; label: string }) {
  const strings = frets.length;
  const fretted = frets.filter((fret) => fret > 0);
  const high = fretted.length ? Math.max(...fretted) : 0;
  const low = fretted.length ? Math.min(...fretted) : 0;
  const base = high <= 4 ? 1 : low; // first fret drawn
  const rows = 4;
  const gap = 10, top = 16, left = 14, width = gap * (strings - 1), height = 12 * rows;
  const x = (index: number) => left + (strings - 1 - index) * gap; // index 0 = string 1, drawn rightmost
  return <svg className="chord-diagram" viewBox={`0 0 ${left + width + 8} ${top + height + 6}`} role="img" aria-label={label}>
    {Array.from({ length: rows + 1 }, (_, row) => <line key={`f${row}`} x1={left} x2={left + width}
      y1={top + row * 12} y2={top + row * 12} className={row === 0 && base === 1 ? 'nut' : 'fret'} />)}
    {frets.map((_, index) => <line key={`s${index}`} x1={x(index)} x2={x(index)} y1={top} y2={top + height} className="string" />)}
    {base > 1 && <text x={left - 4} y={top + 9} className="base" textAnchor="end">{base}</text>}
    {frets.map((fret, index) => fret < 0
      ? <text key={`m${index}`} x={x(index)} y={top - 4} className="mark" textAnchor="middle">×</text>
      : fret === 0
        ? <circle key={`o${index}`} cx={x(index)} cy={top - 7} r={2.6} className="open" />
        : <circle key={`d${index}`} cx={x(index)} cy={top + (fret - base) * 12 + 6} r={3.6} className="dot" />)}
  </svg>;
}
