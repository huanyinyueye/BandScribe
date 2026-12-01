#!/bin/sh
# usage: apply.sh <operation> '<options json>'  — applies one score edit to the copied project
S=/c/Users/kidney/AppData/Local/Temp/claude/078108baafa97a27/a38db788-d5a8-4cc3-9946-239d57311068/scratchpad/gp-checklist
P=$S/projects/a18b002092e397f0
version=$("$S/bin/bandscribe-cli.exe" score query "$P" --first 0 --last 0 | python -c "import json,sys; d=json.load(sys.stdin); print(d['score_hash'], d['revision'])")
set -- "$1" "$2" $version
echo "{\"score_hash\":\"$3\",\"revision\":$4,\"operation\":\"$1\",\"options\":$2}" | "$S/bin/bandscribe-cli.exe" score edit "$P" --input -
