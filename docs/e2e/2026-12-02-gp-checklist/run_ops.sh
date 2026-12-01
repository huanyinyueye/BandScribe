#!/bin/sh
# Applies every notation operation to the copied project through `bandscribe-cli score edit`.
S=/c/Users/kidney/AppData/Local/Temp/claude/078108baafa97a27/a38db788-d5a8-4cc3-9946-239d57311068/scratchpad/gp-checklist
run() {
  printf '%s %s\n' "$1" "$2"
  sh "$S/apply.sh" "$1" "$2" | python -c "import json,sys; d=json.load(sys.stdin); print('  -> revision', d.get('revision'), 'tracks', d.get('changes',{}).get('tracks'), 'bars', d.get('changes',{}).get('bars'))" || echo "  -> FAILED"
}
run set-dynamic '{"track_id":"guitar","bar":30,"pos_q":"0/1","dynamic":"pp"}'
run set-dynamic '{"track_id":"bass","bar":30,"pos_q":"3/8","dynamic":"mf"}'
run set-dynamic '{"track_id":"drums","bar":30,"pos_q":"0/1","dynamic":"ff"}'
run set-dynamic '{"track_id":"piano","bar":30,"pos_q":"0/1","dynamic":"p"}'
run set-dynamic '{"track_id":"guitar","bar":32,"pos_q":"0/1","dynamic":"fff"}'
run set-hairpin '{"track_id":"guitar","first_bar":31,"last_bar":31,"hairpin":"crescendo"}'
run set-hairpin '{"track_id":"drums","first_bar":33,"last_bar":33,"hairpin":"decrescendo"}'
run set-fermata '{"bar":33,"pos_q":"1/1","kind":"long"}'
run set-grace '{"track_id":"guitar","bar":32,"pos_q":"1/2","pitch":52,"grace":{"fret":0}}'
run set-grace '{"track_id":"bass","bar":31,"pos_q":"1/1","grace":{"fret":5,"on_beat":true}}'
run set-grace '{"track_id":"drums","bar":32,"pos_q":"1/1","pitch":38,"grace":{"pitch":38}}'
run set-grace '{"track_id":"piano","bar":31,"pos_q":"5/8","grace":{"pitch":62}}'
run set-articulations '{"track_id":"guitar","bar":33,"pos_q":"0/1","tenuto":true}'
run set-articulations '{"track_id":"piano","bar":30,"pos_q":"3/4","tenuto":true}'
run set-note-text '{"track_id":"guitar","bar":31,"pos_q":"0/1","pitch":43,"text":"輕刷 light strum"}'
run set-directions '{"bar":32,"directions":["segno"]}'
run set-directions '{"bar":40,"directions":["to_coda"]}'
run set-directions '{"bar":60,"directions":["dal_segno_al_coda"]}'
run set-directions '{"bar":61,"directions":["coda"]}'
run set-directions '{"bar":218,"directions":["fine"]}'
run set-tempo-change '{"bar":33,"change":"ritardando"}'
run set-tempo-change '{"bar":35,"change":"accelerando"}'
run set-fingering '{"track_id":"guitar","bar":30,"pos_q":"0/1","pitch":41,"left_finger":"index","right_finger":"thumb"}'
run set-fingering '{"track_id":"guitar","bar":30,"pos_q":"0/1","pitch":48,"left_finger":"ring"}'
run set-fingering '{"track_id":"piano","bar":30,"pos_q":"3/4","pitch":60,"left_finger":"thumb"}'
run set-fingering '{"track_id":"bass","bar":30,"pos_q":"3/8","left_finger":"middle","right_finger":"index"}'
echo "--- expected failures"
run set-fingering '{"track_id":"drums","bar":30,"pos_q":"0/1","left_finger":"index"}'
run set-dynamic '{"track_id":"guitar","bar":30,"pos_q":"1/3","dynamic":"mf"}'
run set-directions '{"bar":50,"directions":["segno"]}'
run set-grace '{"track_id":"bass","bar":31,"pos_q":"3/8","grace":{"pitch":10}}'
sh "$S/apply.sh" set-note-text '{"track_id":"bass","bar":33,"pos_q":"3/8","text":"slap 重一點"}'
sh "$S/apply.sh" set-note-text '{"track_id":"drums","bar":32,"pos_q":"0/1","text":"crash choke"}'
