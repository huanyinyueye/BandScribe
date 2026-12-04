// A4 PDF and print output of an alphaTab score.
//
// alphaTab lays the score out with its SVG engine (no DOM needed), we place the rendered systems on A4
// pages, and write the pages either as a PDF (jsPDF, vector paths and real text) or as SVG pages for the
// browser's print dialog. Music symbols come out of alphaTab as SMuFL text in the "alphaTab" web font;
// they are turned into outlines from Bravura.svg so the PDF needs no embedded music font.
// The module runs in the WebView and in plain node (the E2E check imports it directly).
import type * as AlphaTab from '@coderline/alphatab';
import { t } from '../shared/i18n';

type At = typeof AlphaTab;
type Score = AlphaTab.model.Score;
type Staff = AlphaTab.model.Staff;

export type PdfNotation = 'both' | 'score' | 'tab' | 'numbered';

export type PdfOptions = {
  /** Track indexes to print, in score order. Empty prints every track. */
  tracks: number[];
  notation: PdfNotation;
  /** Shown as the score title when the score has none (transcriptions are titled "input"). */
  title: string;
  /** Replaces the score's own title when set. */
  titleOverride?: string;
  /** Printed under the title when set (artist, arranger…). */
  subtitle?: string;
};

type Seg = ['M', number, number] | ['L', number, number] | ['C', number, number, number, number, number, number] | ['Z'];
type Rgba = [number, number, number, number];
/** A music symbol placed by matrix: written once per document and reused, which keeps PDFs small. */
export type GlyphOp = { t: 'glyph'; code: number; outline: GlyphOutline; matrix: Matrix; color: Rgba };
export type DrawOp =
  | GlyphOp
  | { t: 'fill'; segs: Seg[]; color: Rgba }
  | { t: 'stroke'; segs: Seg[]; color: Rgba; width: number }
  | {
    t: 'text'; text: string; x: number; y: number; size: number; serif: boolean; bold: boolean; italic: boolean;
    align: 'left' | 'center' | 'right'; baseline: 'alphabetic' | 'hanging' | 'middle' | 'ideographic'; color: Rgba; angle: number;
  };
export type PdfPage = { ops: DrawOp[] };
/** missingGlyphs counts music symbols Bravura has no outline for; they are left out of the page. */
export type ScorePages = { title: string; pages: PdfPage[]; width: number; height: number; missingGlyphs: number };

// A4 in PDF points, 15 mm margins. One alphaTab px prints as 0.6 pt (staff height about 7 mm, close to
// Guitar Pro); band scores with three or more tracks print smaller so a page holds more than one system.
export const A4 = { width: 595.28, height: 841.89 };
const MARGIN = 42.5;
const FOOTER = 18;
const PT_PER_PX = 0.6;
const PT_PER_PX_BAND = 0.42;

// A glyph outline in font units with the y axis turned down, and its bounding box.
type GlyphOutline = { segs: Seg[]; box: [number, number, number, number] };
type Glyph = { advance: number; d: string; outline?: GlyphOutline };
export type GlyphFont = { unitsPerEm: number; glyphs: Map<number, Glyph> };

/** Reads the SMuFL outlines from alphaTab's Bravura.svg (an SVG font, y axis up). */
export function parseGlyphFont(svgFont: string): GlyphFont {
  const defaultAdvance = Number(/<font\b[^>]*horiz-adv-x="([\d.]+)"/.exec(svgFont)?.[1] ?? 1000);
  const unitsPerEm = Number(/units-per-em="([\d.]+)"/.exec(svgFont)?.[1] ?? 1000);
  const glyphs = new Map<number, Glyph>();
  for (const match of svgFont.matchAll(/<glyph\b([^>]*?)\/?>/g)) {
    const attrs = parseAttrs(match[1]);
    const unicode = decodeEntities(attrs.unicode ?? '');
    const code = unicode.codePointAt(0);
    if (code == null || [...unicode].length !== 1) continue;
    glyphs.set(code, { advance: Number(attrs['horiz-adv-x'] ?? defaultAdvance), d: attrs.d ?? '' });
  }
  return { unitsPerEm, glyphs };
}

/** Whether every staff of the track can show numbered (jianpu) notation: one voice, single notes. */
export function supportsNumbered(staff: Staff): boolean {
  if (staff.isPercussion) return false;
  let hasNotes = false;
  for (const bar of staff.bars) {
    for (const voice of bar.voices) for (const beat of voice.beats) {
      if (beat.notes.length === 0) continue;
      if (voice.index !== 0 || beat.notes.length > 1 || beat.notes[0].isDead) return false;
      hasNotes = true;
    }
  }
  return hasNotes;
}

export function hasTablature(staff: Staff): boolean {
  return staff.isStringed && !staff.isPercussion && staff.tuning.length > 0;
}

/** Notation modes that make sense for the chosen tracks (empty = whole score). */
export function availableNotations(score: Score, tracks: number[]): PdfNotation[] {
  const chosen = tracks.length ? tracks.map((index) => score.tracks[index]).filter(Boolean) : score.tracks;
  const staves = chosen.flatMap((track) => track.staves);
  const modes: PdfNotation[] = ['both', 'score'];
  if (staves.length && staves.every(hasTablature)) modes.push('tab');
  if (staves.length && staves.every(supportsNumbered)) modes.push('numbered');
  return modes;
}

/** Lays the score out on A4 pages. Works on a copy; the caller's score is not changed. */
export function layoutScore(at: At, source: Score, glyphFont: GlyphFont, options: PdfOptions): ScorePages {
  const settings = new at.Settings();
  settings.core.engine = 'svg';
  settings.core.enableLazyLoading = false;
  settings.display.layoutMode = at.LayoutMode.Page;
  settings.display.scale = 1;
  settings.display.staveProfile = options.notation === 'score' ? at.StaveProfile.Score
    : options.notation === 'tab' ? at.StaveProfile.Tab : at.StaveProfile.Default;

  const score = at.model.JsonConverter.jsObjectToScore(at.model.JsonConverter.scoreToJsObject(source), settings);
  const title = options.titleOverride?.trim()
    || (!score.title.trim() || score.title.trim().toLowerCase() === 'input' ? options.title : score.title);
  score.title = title;
  if (options.subtitle != null) score.subTitle = options.subtitle.trim();
  const indexes = options.tracks.length ? options.tracks.filter((index) => score.tracks[index]) : score.tracks.map((_, index) => index);
  if (!indexes.length) throw new Error(t('export.pdfNoTrack'));
  for (const index of indexes) {
    const staves = score.tracks[index].staves;
    const numbered = options.notation === 'numbered' && staves.every(supportsNumbered);
    for (const staff of staves) {
      // The review view may have switched staves to numbered; print from a known state instead.
      staff.showNumbered = numbered;
      staff.showSlash = false;
      staff.showStandardNotation = !numbered;
      staff.showTablature = !numbered && hasTablature(staff);
    }
  }

  const contentWidth = A4.width - 2 * MARGIN;
  const contentHeight = A4.height - 2 * MARGIN - FOOTER;
  const ptPerPx = indexes.length >= 3 ? PT_PER_PX_BAND : PT_PER_PX;
  const renderer = new at.rendering.ScoreRenderer(settings);
  renderer.width = Math.round(contentWidth / ptPerPx);
  const chunks: { x: number; y: number; width: number; height: number; svg: string }[] = [];
  let failure: unknown = null;
  renderer.partialRenderFinished.on((result) => {
    if (typeof result.renderResult === 'string') {
      chunks.push({ x: result.x, y: result.y, width: result.width, height: result.height, svg: result.renderResult });
    }
  });
  renderer.error.on((error) => { failure = error; });
  renderer.renderScore(score, indexes);
  renderer.destroy();
  if (failure) throw failure instanceof Error ? failure : new Error(String(failure));
  if (!chunks.length) throw new Error(t('export.pdfNoContent'));
  chunks.sort((left, right) => left.y - right.y || left.x - right.x);

  const musicFontSize = settings.display.resources.engravingSettings.musicFontSize || 34;
  const pages: PdfPage[] = [];
  const missing = { count: 0 };
  let page: PdfPage = { ops: [] };
  let cursor = 0;
  let lastRowY = Number.NaN;
  for (const chunk of chunks) {
    // Chunks that share a row (same y) stay together.
    const sameRow = chunk.y === lastRowY;
    let scale = ptPerPx;
    let height = chunk.height * scale;
    if (height > contentHeight) {
      scale = contentHeight / chunk.height;
      height = contentHeight;
    }
    if (!sameRow && cursor > 0 && cursor + height > contentHeight) {
      pages.push(page);
      page = { ops: [] };
      cursor = 0;
    }
    const top = sameRow ? cursor - height : cursor;
    const matrix: Matrix = [scale, 0, 0, scale, MARGIN + chunk.x * scale, MARGIN + top];
    svgToOps(chunk.svg, matrix, glyphFont, musicFontSize, page.ops, missing);
    if (!sameRow) cursor += height;
    lastRowY = chunk.y;
  }
  if (page.ops.length) pages.push(page);

  pages.forEach((sheet, index) => {
    const y = A4.height - MARGIN + 4;
    const base = { y, size: 8, serif: false, bold: false, italic: false, baseline: 'alphabetic' as const, color: [110, 110, 110, 1] as Rgba, angle: 0 };
    sheet.ops.push({ ...base, t: 'text', text: title, x: MARGIN, align: 'left' });
    sheet.ops.push({ ...base, t: 'text', text: `${index + 1} / ${pages.length}`, x: A4.width - MARGIN, align: 'right' });
  });
  return { title, pages, width: A4.width, height: A4.height, missingGlyphs: missing.count };
}

// ---------- alphaTab SVG subset -> draw ops ----------

type Matrix = [number, number, number, number, number, number];
const IDENTITY: Matrix = [1, 0, 0, 1, 0, 0];

function multiply(m: Matrix, n: Matrix): Matrix {
  return [
    m[0] * n[0] + m[2] * n[1], m[1] * n[0] + m[3] * n[1],
    m[0] * n[2] + m[2] * n[3], m[1] * n[2] + m[3] * n[3],
    m[0] * n[4] + m[2] * n[5] + m[4], m[1] * n[4] + m[3] * n[5] + m[5],
  ];
}

function apply(m: Matrix, x: number, y: number): [number, number] {
  return [m[0] * x + m[2] * y + m[4], m[1] * x + m[3] * y + m[5]];
}

function parseTransform(value: string | undefined): Matrix {
  let result = IDENTITY;
  if (!value) return result;
  for (const [, name, raw] of value.matchAll(/(\w+)\s*\(([^)]*)\)/g)) {
    const v = raw.split(/[\s,]+/).filter(Boolean).map(Number);
    let next: Matrix = IDENTITY;
    if (name === 'translate') next = [1, 0, 0, 1, v[0] ?? 0, v[1] ?? 0];
    else if (name === 'scale') next = [v[0] ?? 1, 0, 0, v[1] ?? v[0] ?? 1, 0, 0];
    else if (name === 'matrix' && v.length === 6) next = v as Matrix;
    else if (name === 'rotate') {
      const a = (v[0] ?? 0) * Math.PI / 180, cos = Math.cos(a), sin = Math.sin(a);
      next = [cos, sin, -sin, cos, 0, 0];
      if (v.length === 3) next = multiply(multiply([1, 0, 0, 1, v[1], v[2]], next), [1, 0, 0, 1, -v[1], -v[2]]);
    }
    result = multiply(result, next);
  }
  return result;
}

function parseAttrs(source: string): Record<string, string> {
  const attrs: Record<string, string> = {};
  for (const [, name, double, single] of source.matchAll(/([\w:-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')/g)) attrs[name] = double ?? single ?? '';
  return attrs;
}

function decodeEntities(text: string): string {
  return text.replace(/&(#x[0-9a-f]+|#\d+|amp|lt|gt|quot|apos|#39);/gi, (_, entity: string) => {
    const lower = entity.toLowerCase();
    if (lower.startsWith('#x')) return String.fromCodePoint(parseInt(lower.slice(2), 16));
    if (lower.startsWith('#')) return String.fromCodePoint(parseInt(lower.slice(1), 10));
    return ({ amp: '&', lt: '<', gt: '>', quot: '"', apos: "'" } as Record<string, string>)[lower] ?? '';
  });
}

function styleMap(style: string | undefined): Record<string, string> {
  const map: Record<string, string> = {};
  for (const part of (style ?? '').split(';')) {
    const colon = part.indexOf(':');
    if (colon > 0) map[part.slice(0, colon).trim()] = part.slice(colon + 1).trim();
  }
  return map;
}

function parseColor(value: string | undefined, fallback: Rgba | null): Rgba | null {
  if (!value) return fallback;
  const v = value.trim().toLowerCase();
  if (v === 'none' || v === 'transparent') return null;
  let m = /^#([0-9a-f]{6})$/.exec(v);
  if (m) return [parseInt(m[1].slice(0, 2), 16), parseInt(m[1].slice(2, 4), 16), parseInt(m[1].slice(4, 6), 16), 1];
  m = /^#([0-9a-f]{3})$/.exec(v);
  if (m) return [...m[1]].map((c) => parseInt(c + c, 16)).concat(1) as Rgba;
  m = /^rgba?\(([^)]*)\)$/.exec(v);
  if (m) {
    const [r, g, b, a = 1] = m[1].split(',').map((s) => Number(s.trim()));
    return a <= 0 ? null : [r, g, b, a];
  }
  if (v === 'black') return [0, 0, 0, 1];
  if (v === 'white') return [255, 255, 255, 1];
  return fallback;
}

type Frame = { matrix: Matrix; music: boolean; fill?: string };

function svgToOps(svg: string, base: Matrix, font: GlyphFont, musicFontSize: number, out: DrawOp[], missing: { count: number }) {
  const stack: Frame[] = [{ matrix: base, music: false }];
  const tokens = /<!--[\s\S]*?-->|<(\/?)([a-zA-Z]+)((?:[^>"']|"[^"]*"|'[^']*')*?)(\/?)>|([^<]+)/g;
  let text: { attrs: Record<string, string>; frame: Frame; content: string } | null = null;
  for (const token of svg.matchAll(tokens)) {
    const [, closing, tag, rawAttrs, selfClosing, chars] = token;
    if (chars != null) { if (text) text.content += chars; continue; }
    if (!tag) continue;
    const top = stack[stack.length - 1];
    if (closing) {
      if (tag === 'text' && text) { emitText(text.attrs, text.frame, decodeEntities(text.content), font, musicFontSize, out, missing); text = null; }
      else if (tag === 'g' && stack.length > 1) stack.pop();
      continue;
    }
    const attrs = parseAttrs(rawAttrs ?? '');
    if (tag === 'g') {
      const frame: Frame = {
        matrix: multiply(top.matrix, parseTransform(attrs.transform)),
        music: top.music || (attrs.class ?? '').split(/\s+/).includes('at'),
        fill: attrs.fill ?? top.fill,
      };
      if (!selfClosing) stack.push(frame);
    } else if (tag === 'text') {
      const frame = { ...top, matrix: multiply(top.matrix, parseTransform(attrs.transform)) };
      if (selfClosing) continue;
      text = { attrs, frame, content: '' };
    } else if (tag === 'path') {
      emitPath(parsePath(attrs.d ?? ''), attrs, top, out);
    } else if (tag === 'rect') {
      const x = Number(attrs.x ?? 0), y = Number(attrs.y ?? 0), w = Number(attrs.width ?? 0), h = Number(attrs.height ?? 0);
      if (!(w > 0 && h > 0)) continue;
      emitPath([['M', x, y], ['L', x + w, y], ['L', x + w, y + h], ['L', x, y + h], ['Z']], attrs, top, out);
    }
  }
}

function emitPath(segs: Seg[], attrs: Record<string, string>, frame: Frame, out: DrawOp[]) {
  if (!segs.length) return;
  const style = styleMap(attrs.style);
  const fill = parseColor(style.fill ?? attrs.fill ?? frame.fill, [0, 0, 0, 1]);
  const stroke = parseColor(style.stroke ?? attrs.stroke, null);
  const placed = transformSegs(segs, frame.matrix);
  const scale = Math.sqrt(Math.abs(frame.matrix[0] * frame.matrix[3] - frame.matrix[1] * frame.matrix[2]));
  if (fill) out.push({ t: 'fill', segs: placed, color: fill });
  if (stroke) out.push({ t: 'stroke', segs: placed, color: stroke, width: Number(attrs['stroke-width'] ?? 1) * scale });
}

function transformSegs(segs: Seg[], m: Matrix): Seg[] {
  return segs.map((seg): Seg => {
    if (seg[0] === 'Z') return seg;
    if (seg[0] === 'C') {
      const [a, b] = apply(m, seg[1], seg[2]), [c, d] = apply(m, seg[3], seg[4]), [e, f] = apply(m, seg[5], seg[6]);
      return ['C', a, b, c, d, e, f];
    }
    const [x, y] = apply(m, seg[1], seg[2]);
    return [seg[0], x, y];
  });
}

function glyphOutline(glyph: Glyph): GlyphOutline {
  if (glyph.outline) return glyph.outline;
  const segs = parsePath(glyph.d).map((seg): Seg => seg[0] === 'Z' ? seg
    : seg[0] === 'C' ? ['C', seg[1], -seg[2], seg[3], -seg[4], seg[5], -seg[6]] : [seg[0], seg[1], -seg[2]]);
  const box: [number, number, number, number] = [Infinity, Infinity, -Infinity, -Infinity];
  for (const seg of segs) for (let i = 1; i + 1 < seg.length; i += 2) {
    const x = seg[i] as number, y = seg[i + 1] as number;
    box[0] = Math.min(box[0], x); box[1] = Math.min(box[1], y); box[2] = Math.max(box[2], x); box[3] = Math.max(box[3], y);
  }
  glyph.outline = { segs, box: Number.isFinite(box[0]) ? box : [0, 0, 0, 0] };
  return glyph.outline;
}

function emitText(attrs: Record<string, string>, frame: Frame, content: string, font: GlyphFont, musicFontSize: number,
  out: DrawOp[], missing: { count: number }) {
  if (!content) return;
  const style = styleMap(attrs.style);
  const color = parseColor(attrs.fill ?? style.fill ?? frame.fill, [0, 0, 0, 1]);
  if (!color) return;
  const x = Number(attrs.x ?? 0), y = Number(attrs.y ?? 0);
  const anchor = attrs['text-anchor'] ?? style['text-anchor'] ?? 'start';
  if (frame.music && !style.font) {
    // SMuFL symbols: outline them from Bravura.
    const percent = /([\d.]+)%/.exec(style['font-size'] ?? '');
    const size = musicFontSize * (percent ? Number(percent[1]) / 100 : 1);
    const k = size / font.unitsPerEm;
    const codes = [...content].map((ch) => ch.codePointAt(0)!);
    const total = codes.reduce((sum, code) => sum + (font.glyphs.get(code)?.advance ?? 0), 0) * k;
    let pen = x - (anchor === 'middle' ? total / 2 : anchor === 'end' ? total : 0);
    for (const code of codes) {
      const glyph = font.glyphs.get(code);
      if (!glyph) { if (!/\s/.test(String.fromCodePoint(code))) missing.count++; continue; }
      const outline = glyphOutline(glyph);
      if (outline.segs.length) out.push({ t: 'glyph', code, outline, matrix: multiply(frame.matrix, [k, 0, 0, k, pen, y]), color });
      pen += glyph.advance * k;
    }
    return;
  }
  const spec = /^(?:(italic|oblique)\s+)?(?:(bold|bolder|[5-9]00)\s+)?([\d.]+)px\s+(.*)$/.exec(style.font ?? '');
  const sizePx = spec ? Number(spec[3]) : Number(/([\d.]+)px/.exec(style['font-size'] ?? '')?.[1] ?? 12);
  const family = (spec?.[4] ?? style['font-family'] ?? '').toLowerCase();
  const m = frame.matrix;
  const [px, py] = apply(m, x, y);
  const baseline = /hanging/.test(style['dominant-baseline'] ?? '') ? 'hanging'
    : /middle|central/.test(style['dominant-baseline'] ?? '') ? 'middle'
      : /ideographic/.test(style['dominant-baseline'] ?? '') ? 'ideographic' : 'alphabetic';
  out.push({
    t: 'text', text: content, x: px, y: py,
    size: sizePx * Math.sqrt(Math.abs(m[0] * m[3] - m[1] * m[2])),
    serif: /serif/.test(family) && !/sans-serif/.test(family) || /georgia|times/.test(family),
    bold: !!spec?.[2], italic: !!spec?.[1],
    align: anchor === 'middle' ? 'center' : anchor === 'end' ? 'right' : 'left',
    baseline, color, angle: Math.atan2(m[1], m[0]) * 180 / Math.PI,
  });
}

/** SVG path data to absolute M/L/C/Z (quadratics and arcs become cubics). */
export function parsePath(d: string): Seg[] {
  const segs: Seg[] = [];
  const tokens = d.match(/[a-zA-Z]|[-+]?(?:\d*\.\d+|\d+\.?)(?:e[-+]?\d+)?/g) ?? [];
  let i = 0, cmd = '', x = 0, y = 0, sx = 0, sy = 0;
  let lastCtrl: [number, number] | null = null, lastQuad: [number, number] | null = null;
  const num = () => Number(tokens[i++]);
  const isNum = () => i < tokens.length && !/^[a-zA-Z]$/.test(tokens[i]);
  while (i < tokens.length) {
    if (/^[a-zA-Z]$/.test(tokens[i])) cmd = tokens[i++];
    else if (!cmd) { i++; continue; }
    const rel = cmd === cmd.toLowerCase();
    const ox = rel ? x : 0, oy = rel ? y : 0;
    const c = cmd.toUpperCase();
    let ctrl: [number, number] | null = null, quad: [number, number] | null = null;
    if (c === 'Z') {
      segs.push(['Z']);
      x = sx; y = sy;
    } else if (c === 'M') {
      x = ox + num(); y = oy + num();
      sx = x; sy = y;
      segs.push(['M', x, y]);
      cmd = rel ? 'l' : 'L';
    } else if (c === 'L') {
      x = ox + num(); y = oy + num();
      segs.push(['L', x, y]);
    } else if (c === 'H') {
      x = ox + num();
      segs.push(['L', x, y]);
    } else if (c === 'V') {
      y = oy + num();
      segs.push(['L', x, y]);
    } else if (c === 'C' || c === 'S') {
      let x1: number, y1: number;
      if (c === 'C') { x1 = ox + num(); y1 = oy + num(); } else if (lastCtrl) { x1 = 2 * x - lastCtrl[0]; y1 = 2 * y - lastCtrl[1]; } else { x1 = x; y1 = y; }
      const x2 = ox + num(), y2 = oy + num(), ex = ox + num(), ey = oy + num();
      segs.push(['C', x1, y1, x2, y2, ex, ey]);
      ctrl = [x2, y2];
      x = ex; y = ey;
    } else if (c === 'Q' || c === 'T') {
      let qx: number, qy: number;
      if (c === 'Q') { qx = ox + num(); qy = oy + num(); } else if (lastQuad) { qx = 2 * x - lastQuad[0]; qy = 2 * y - lastQuad[1]; } else { qx = x; qy = y; }
      const ex = ox + num(), ey = oy + num();
      segs.push(['C', x + 2 / 3 * (qx - x), y + 2 / 3 * (qy - y), ex + 2 / 3 * (qx - ex), ey + 2 / 3 * (qy - ey), ex, ey]);
      quad = [qx, qy];
      x = ex; y = ey;
    } else if (c === 'A') {
      const rx = num(), ry = num(), rot = num(), large = num(), sweep = num(), ex = ox + num(), ey = oy + num();
      for (const seg of arcToCubics(x, y, rx, ry, rot, !!large, !!sweep, ex, ey)) segs.push(seg);
      x = ex; y = ey;
    } else {
      i++;
    }
    lastCtrl = ctrl;
    lastQuad = quad;
    if (c === 'Z' && isNum()) cmd = '';
  }
  return segs;
}

function arcToCubics(x1: number, y1: number, rx: number, ry: number, rotDeg: number, large: boolean, sweep: boolean, x2: number, y2: number): Seg[] {
  if (rx === 0 || ry === 0 || (x1 === x2 && y1 === y2)) return [['L', x2, y2]];
  rx = Math.abs(rx); ry = Math.abs(ry);
  const phi = rotDeg * Math.PI / 180, cos = Math.cos(phi), sin = Math.sin(phi);
  const dx = (x1 - x2) / 2, dy = (y1 - y2) / 2;
  const xp = cos * dx + sin * dy, yp = -sin * dx + cos * dy;
  const lambda = xp * xp / (rx * rx) + yp * yp / (ry * ry);
  if (lambda > 1) { rx *= Math.sqrt(lambda); ry *= Math.sqrt(lambda); }
  const sign = large === sweep ? -1 : 1;
  const num = rx * rx * ry * ry - rx * rx * yp * yp - ry * ry * xp * xp;
  const coef = sign * Math.sqrt(Math.max(0, num / (rx * rx * yp * yp + ry * ry * xp * xp)));
  const cxp = coef * rx * yp / ry, cyp = -coef * ry * xp / rx;
  const cx = cos * cxp - sin * cyp + (x1 + x2) / 2, cy = sin * cxp + cos * cyp + (y1 + y2) / 2;
  const angle = (ux: number, uy: number, vx: number, vy: number) => {
    const a = Math.atan2(ux * vy - uy * vx, ux * vx + uy * vy);
    return a;
  };
  const t1 = angle(1, 0, (xp - cxp) / rx, (yp - cyp) / ry);
  let dt = angle((xp - cxp) / rx, (yp - cyp) / ry, (-xp - cxp) / rx, (-yp - cyp) / ry);
  if (!sweep && dt > 0) dt -= 2 * Math.PI;
  else if (sweep && dt < 0) dt += 2 * Math.PI;
  const parts = Math.ceil(Math.abs(dt) / (Math.PI / 2));
  const step = dt / parts, k = 4 / 3 * Math.tan(step / 4);
  const point = (t: number): [number, number] => [cx + rx * Math.cos(t) * cos - ry * Math.sin(t) * sin, cy + rx * Math.cos(t) * sin + ry * Math.sin(t) * cos];
  const deriv = (t: number): [number, number] => [-rx * Math.sin(t) * cos - ry * Math.cos(t) * sin, -rx * Math.sin(t) * sin + ry * Math.cos(t) * cos];
  const out: Seg[] = [];
  for (let n = 0; n < parts; n++) {
    const a = t1 + n * step, b = a + step;
    const [ax, ay] = point(a), [bx, by] = point(b), [dax, day] = deriv(a), [dbx, dby] = deriv(b);
    out.push(['C', ax + k * dax, ay + k * day, bx - k * dbx, by - k * dby, bx, by]);
  }
  return out;
}

// ---------- writers ----------

/** Draws text the PDF standard fonts cannot encode (CJK and other non-Latin text); returns a PNG data URL. */
export type TextImage = (op: Extract<DrawOp, { t: 'text' }>) => { data: string; x: number; y: number; width: number; height: number } | null;

// WinAnsi (cp1252) covers Latin-1 plus a few typographic marks; anything else needs a text image.
const WIN_ANSI = /^[\x20-\x7e\xa0-\xff–—‘’‚“”„†‡•…‰‹›€™ŒœŠšŸŽžƒˆ˜]*$/;

export type PdfResult = { bytes: Uint8Array; pages: number; imageTexts: number; droppedTexts: number };

export async function pagesToPdf(layout: ScorePages, textImage?: TextImage): Promise<PdfResult> {
  const { jsPDF } = await import('jspdf');
  const doc = new jsPDF({ unit: 'pt', format: 'a4', orientation: 'portrait', compress: true });
  doc.setProperties({ title: layout.title, creator: 'BandScribe', subject: layout.title });
  let imageTexts = 0, droppedTexts = 0;
  const forms = new Set<number>();
  const pathOps = (segs: Seg[]) => segs.map((seg) => seg[0] === 'Z' ? { op: 'h', c: [] as number[] }
    : { op: seg[0].toLowerCase(), c: seg.slice(1) as number[] });
  layout.pages.forEach((page, index) => {
    if (index > 0) doc.addPage('a4', 'portrait');
    // Advanced mode keeps the same top-left, y-down page space and adds form objects (PDF XObjects).
    doc.advancedAPI((pdf: any) => { for (const op of page.ops) {
      if (op.t === 'glyph') {
        if (!forms.has(op.code)) {
          const [x0, y0, x1, y1] = op.outline.box;
          pdf.beginFormObject(x0, y0, x1 - x0, y1 - y0, pdf.unitMatrix);
          pdf.path(pathOps(op.outline.segs));
          pdf.fill();
          pdf.endFormObject(`g${op.code}`);
          forms.add(op.code);
        }
        pdf.setFillColor(op.color[0], op.color[1], op.color[2]);
        pdf.doFormObject(`g${op.code}`, new pdf.Matrix(...op.matrix));
        continue;
      }
      if (op.t === 'text') {
        if (WIN_ANSI.test(op.text)) {
          doc.setFont(op.serif ? 'times' : 'helvetica', op.bold && op.italic ? 'bolditalic' : op.bold ? 'bold' : op.italic ? 'italic' : 'normal');
          doc.setFontSize(op.size);
          doc.setTextColor(op.color[0], op.color[1], op.color[2]);
          doc.text(op.text, op.x, op.y, { align: op.align, baseline: op.baseline, angle: op.angle ? -op.angle : undefined });
        } else {
          const image = textImage?.(op);
          if (image) {
            doc.addImage(image.data, 'PNG', image.x, image.y, image.width, image.height, undefined, 'FAST');
            imageTexts++;
          } else droppedTexts++;
        }
        continue;
      }
      const lines = pathOps(op.segs);
      if (op.t === 'fill') {
        doc.setFillColor(op.color[0], op.color[1], op.color[2]);
        doc.path(lines);
        doc.fill();
      } else {
        doc.setDrawColor(op.color[0], op.color[1], op.color[2]);
        doc.setLineWidth(op.width);
        doc.path(lines);
        doc.stroke();
      }
    } });
  });
  return { bytes: new Uint8Array(doc.output('arraybuffer')), pages: layout.pages.length, imageTexts, droppedTexts };
}

const fmt = (n: number) => Number.isInteger(n) ? String(n) : n.toFixed(2);
const css = (c: Rgba) => c[3] < 1 ? `rgba(${c[0]},${c[1]},${c[2]},${c[3]})` : `rgb(${c[0]},${c[1]},${c[2]})`;
const escapeXml = (text: string) => text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

/** One A4 page as standalone SVG (pt units); used by the print path and for previews. */
export function pageToSvg(page: PdfPage): string {
  const parts = [`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${fmt(A4.width)} ${fmt(A4.height)}" width="210mm" height="297mm">`,
    `<rect width="100%" height="100%" fill="#fff"/>`];
  const defined = new Set<number>();
  const pathData = (segs: Seg[]) => segs.map((seg) => seg[0] + seg.slice(1).map((n) => fmt(n as number)).join(' ')).join('');
  for (const op of page.ops) {
    if (op.t === 'glyph') {
      if (!defined.has(op.code)) { parts.push(`<defs><path id="g${op.code}" d="${pathData(op.outline.segs)}"/></defs>`); defined.add(op.code); }
      parts.push(`<use href="#g${op.code}" transform="matrix(${op.matrix.map((n) => +n.toFixed(4)).join(' ')})" fill="${css(op.color)}"/>`);
      continue;
    }
    if (op.t === 'text') {
      const anchor = op.align === 'center' ? 'middle' : op.align === 'right' ? 'end' : 'start';
      const family = op.serif ? 'Georgia, "Times New Roman", serif' : 'Arial, "Microsoft JhengHei", sans-serif';
      const rotate = op.angle ? ` transform="rotate(${fmt(op.angle)} ${fmt(op.x)} ${fmt(op.y)})"` : '';
      parts.push(`<text x="${fmt(op.x)}" y="${fmt(op.y)}" font-family='${family}' font-size="${fmt(op.size)}"`
        + `${op.bold ? ' font-weight="bold"' : ''}${op.italic ? ' font-style="italic"' : ''} text-anchor="${anchor}"`
        + ` dominant-baseline="${op.baseline === 'alphabetic' ? 'auto' : op.baseline}" fill="${css(op.color)}"${rotate} xml:space="preserve">${escapeXml(op.text)}</text>`);
      continue;
    }
    const d = pathData(op.segs);
    parts.push(op.t === 'fill' ? `<path d="${d}" fill="${css(op.color)}"/>`
      : `<path d="${d}" fill="none" stroke="${css(op.color)}" stroke-width="${fmt(op.width)}"/>`);
  }
  parts.push('</svg>');
  return parts.join('');
}

/** Print fallback: the browser's own print dialog (WebView2 offers "Save as PDF" there). */
export function printPages(layout: ScorePages): Promise<void> {
  return new Promise((resolve, reject) => {
    const frame = document.createElement('iframe');
    frame.setAttribute('aria-hidden', 'true');
    frame.style.cssText = 'position:fixed;right:0;bottom:0;width:0;height:0;border:0;visibility:hidden';
    const html = `<!doctype html><html><head><meta charset="utf-8"><title>${escapeXml(layout.title)}</title><style>
@page { size: A4 portrait; margin: 0; }
html, body { margin: 0; padding: 0; background: #fff; }
.page { width: 210mm; height: 297mm; overflow: hidden; break-after: page; page-break-after: always; }
.page:last-child { break-after: auto; page-break-after: auto; }
.page svg { display: block; width: 210mm; height: 297mm; }
</style></head><body>${layout.pages.map((page) => `<div class="page">${pageToSvg(page)}</div>`).join('')}</body></html>`;
    const cleanup = () => window.setTimeout(() => frame.remove(), 1000);
    frame.onload = () => {
      const view = frame.contentWindow;
      if (!view) { cleanup(); reject(new Error(t('export.pdfPrintOpenFailed'))); return; }
      view.addEventListener('afterprint', cleanup, { once: true });
      view.focus();
      view.print();
      resolve();
    };
    frame.srcdoc = html;
    document.body.appendChild(frame);
  });
}

/** Browser text image for non-Latin text (lyrics, Chinese titles): drawn at 4x on a canvas. */
export function canvasTextImage(op: Extract<DrawOp, { t: 'text' }>): ReturnType<TextImage> {
  if (op.angle) return null;
  const ratio = 4;
  const canvas = document.createElement('canvas');
  const ctx = canvas.getContext('2d');
  if (!ctx) return null;
  const family = op.serif ? 'Georgia, "Times New Roman", "PMingLiU", serif' : 'Arial, "Microsoft JhengHei", "Yu Gothic", sans-serif';
  const font = `${op.italic ? 'italic ' : ''}${op.bold ? 'bold ' : ''}${op.size * ratio}px ${family}`;
  ctx.font = font;
  const metrics = ctx.measureText(op.text);
  const ascent = Math.ceil(metrics.fontBoundingBoxAscent || op.size * ratio * 0.9);
  const descent = Math.ceil(metrics.fontBoundingBoxDescent || op.size * ratio * 0.25);
  const width = Math.ceil(metrics.width) + 2;
  canvas.width = Math.max(1, width);
  canvas.height = Math.max(1, ascent + descent);
  ctx.font = font;
  ctx.fillStyle = css(op.color);
  ctx.textBaseline = 'alphabetic';
  ctx.fillText(op.text, 1, ascent);
  const w = canvas.width / ratio, h = canvas.height / ratio;
  const left = op.align === 'center' ? op.x - w / 2 : op.align === 'right' ? op.x - w : op.x;
  const asc = ascent / ratio, desc = descent / ratio;
  const baselineY = op.baseline === 'hanging' ? op.y + asc * 0.8 : op.baseline === 'middle' ? op.y + (asc - desc) / 2
    : op.baseline === 'ideographic' ? op.y - desc : op.y;
  return { data: canvas.toDataURL('image/png'), x: left, y: baselineY - asc, width: w, height: h };
}

export function downloadPdf(bytes: Uint8Array, filename: string) {
  const url = URL.createObjectURL(new Blob([new Uint8Array(bytes).buffer], { type: 'application/pdf' }));
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 30_000);
}

export function pdfFilename(title: string, trackName?: string, trackIndex?: number) {
  const safe = (name: string) => name.replace(/[<>:"/\\|?*\u0000-\u001f]/g, '_').trim();
  const suffix = trackName != null && trackIndex != null ? ` - ${trackIndex + 1} ${safe(trackName) || 'Track'}` : '';
  return `${safe(title) || 'score'}${suffix}.pdf`;
}
