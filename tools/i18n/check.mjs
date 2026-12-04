// Checks internal/i18n/locales: both languages have the same keys and placeholders,
// and English has no CJK. Run: node tools/i18n/check.mjs
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

const root = new URL('../../internal/i18n/locales/', import.meta.url).pathname.replace(/^\/(\w:)/, '$1');
const cjk = /[　-〿぀-ヿ㐀-鿿＀-￯]/;
const allowedCjk = new Set(['common.languageZh']);
const load = (lang) => Object.fromEntries(readdirSync(join(root, lang)).filter((f) => f.endsWith('.json')).flatMap((f) =>
  Object.entries(JSON.parse(readFileSync(join(root, lang, f), 'utf8'))).map(([k, v]) => [`${f.slice(0, -5)}.${k}`, v])));
const zh = load('zh-TW');
const en = load('en');
const holes = (text) => [...text.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort().join();
const problems = [];
for (const key of Object.keys(zh)) {
  if (!(key in en) && !(key.endsWith('_one'))) problems.push(`missing in en: ${key}`);
}
for (const [key, text] of Object.entries(en)) {
  const base = key.replace(/_one$/, '');
  if (!(base in zh)) problems.push(`not in zh-TW: ${key}`);
  else if (holes(text) !== holes(zh[base]) && !key.endsWith('_one')) problems.push(`placeholders differ: ${key}`);
  if (cjk.test(text) && !allowedCjk.has(key)) problems.push(`CJK in en: ${key} = ${text}`);
}
console.log(`${Object.keys(zh).length} keys zh-TW, ${Object.keys(en).length} en`);
for (const problem of problems) console.log(problem);
process.exit(problems.length ? 1 : 0);
