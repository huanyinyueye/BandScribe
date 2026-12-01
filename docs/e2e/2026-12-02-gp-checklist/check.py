"""Checks each notation mark in the alphaTab read-back of the GP, GP5 and MusicXML exports."""
import json
import sys

formats = ['gp', 'gp5', 'musicxml']
data = {f: json.load(open(f'rb_{f}.json', encoding='utf-8')) for f in formats}


def beats(fmt, track, bar):
    for t in data[fmt]['tracks']:
        if t['name'].startswith(track):
            return [b for b in t['beats'] if b['bar'] == bar]
    return None


def master(fmt, bar):
    return next((m for m in data[fmt]['masterBars'] if m['bar'] == bar), {})


def at(fmt, track, bar, start):
    found = beats(fmt, track, bar)
    if found is None:
        return None
    return [b for b in found if b['start'] == start and 'grace' not in b]


def first(items):
    return items[0] if items else {}


def same_value(a, b):
    return a == b or a - b in (12, -12)


checks = []


def check(name, fn):
    row = [name]
    for fmt in formats:
        try:
            ok, shown = fn(fmt)
        except Exception as error:  # a missing track reads as a failure, with the reason
            ok, shown = False, f'error {error}'
        row.append(('OK ' if ok else 'NO ') + shown)
    checks.append(row)


def dynamic(track, bar, start, expected):
    def fn(fmt):
        b = at(fmt, track, bar, start)
        if b is None:
            return False, 'track not in file'
        value = first(b).get('dynamic')
        return value == expected, str(value)
    return fn


def hairpin(track, bar, expected):
    def fn(fmt):
        found = beats(fmt, track, bar)
        if found is None:
            return False, 'track not in file'
        kinds = {b.get('hairpin') for b in found if 'grace' not in b}
        return kinds == {expected}, ','.join(sorted(str(k) for k in kinds))
    return fn


def grace(track, bar, value, kind):
    def fn(fmt):
        found = beats(fmt, track, bar)
        if found is None:
            return False, 'track not in file'
        g = [b for b in found if 'grace' in b]
        if not g:
            return False, 'none'
        ok = g[0]['grace'] == kind and any(same_value(v, value) for v in g[0]['graceValues'])
        return ok, f"{g[0]['grace']} {g[0]['graceValues']}"
    return fn


def note_mark(track, bar, start, value, key, expected):
    def fn(fmt):
        b = at(fmt, track, bar, start)
        if b is None:
            return False, 'track not in file'
        notes = [n for n in first(b).get('notes', []) if same_value(n['value'], value)]
        got = notes[0].get(key) if notes else None
        return got == expected, str(got)
    return fn


def text(track, bar, start, expected):
    def fn(fmt):
        b = at(fmt, track, bar, start)
        if b is None:
            return False, 'track not in file'
        got = first(b).get('text', '')
        return expected in got, repr(got)
    return fn


def direction(bar, expected):
    def fn(fmt):
        got = master(fmt, bar).get('directions', [])
        return expected in got, ','.join(got) or 'none'
    return fn


def fermata(bar, ticks, kind):
    def fn(fmt):
        got = master(fmt, bar).get('fermatas', [])
        return any(f['offsetTicks'] == ticks and f['type'] == kind for f in got), json.dumps(got)
    return fn


def tempo_text(bar, expected):
    def fn(fmt):
        got = [t['text'] + (' linear' if t['linear'] else '') for t in master(fmt, bar).get('tempoText', [])]
        if not got:  # MusicXML words become beat text on the first part
            got = [b.get('text', '') for b in (beats(fmt, 'Vocals', bar) or []) if b.get('text')]
        return any(expected in g for g in got), ','.join(got) or 'none'
    return fn


check('力度 吉他 m31 pp', dynamic('Guitar', 30, 0, 'PP'))
check('力度 吉他 m33 fff', dynamic('Guitar', 32, 0, 'FFF'))
check('力度 貝斯 m31 mf', dynamic('Bass', 30, 360, 'MF'))
check('力度 鼓 m31 ff', dynamic('Drums', 30, 0, 'FF'))
check('力度 鋼琴 m31 p', dynamic('Piano', 30, 0, 'P'))
check('漸強 吉他 m32', hairpin('Guitar', 31, 'Crescendo'))
check('漸弱 鼓 m34', hairpin('Drums', 33, 'Decrescendo'))
check('延長記號 m34 第2拍 長', fermata(33, 960, 'Long'))
check('倚音 吉他 m33（4弦空弦）', grace('Guitar', 32, 50, 'BeforeBeat'))
check('倚音 貝斯 m32 正拍', grace('Bass', 31, 41, 'OnBeat'))
check('倚音 鼓 m33（flam）', grace('Drums', 32, 38, 'BeforeBeat'))
check('倚音 鋼琴 m32', grace('Piano', 31, 62, 'BeforeBeat'))
check('保持音 吉他 m34', note_mark('Guitar', 33, 0, 67, 'tenuto', True))
check('保持音 鋼琴 m31', note_mark('Piano', 30, 720, 60, 'tenuto', True))
check('文字 吉他 m32', text('Guitar', 31, 0, '輕刷 light strum'))
check('文字 貝斯 m34', text('Bass', 33, 360, 'slap'))
check('文字 鼓 m33', text('Drums', 32, 0, 'crash choke'))
check('Segno m33', direction(32, 'Segno'))
check('To Coda m41', direction(40, 'DaCoda'))
check('D.S. al Coda m61', direction(60, 'DaSegnoAlCoda'))
check('Coda m62', direction(61, 'Coda'))
check('Fine m219', direction(218, 'Fine'))
check('rit. m34', tempo_text(33, 'rit.'))
check('accel. m36', tempo_text(35, 'accel.'))
check('左手指法 吉他 食指', note_mark('Guitar', 30, 0, 41, 'left', 'index'))
check('右手指法 吉他 p', note_mark('Guitar', 30, 0, 41, 'right', 'thumb'))
check('左手指法 吉他 無名指', note_mark('Guitar', 30, 0, 48, 'left', 'ring'))
check('左手指法 鋼琴 1（拇指）', note_mark('Piano', 30, 720, 60, 'left', 'thumb'))
check('左手指法 貝斯 中指', note_mark('Bass', 30, 360, 29, 'left', 'middle'))
check('右手指法 貝斯 i', note_mark('Bass', 30, 360, 29, 'right', 'index'))

print('| 項目 | GP | GP5 | MusicXML |')
print('| --- | --- | --- | --- |')
for row in checks:
    print('| ' + ' | '.join(cell.replace('|', '/') for cell in row) + ' |')
totals = {fmt: sum(row[i + 1].startswith('OK') for row in checks) for i, fmt in enumerate(formats)}
print(f'\n通過：' + '、'.join(f'{fmt} {totals[fmt]}/{len(checks)}' for fmt in formats), file=sys.stderr)
