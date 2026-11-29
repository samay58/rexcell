#!/bin/zsh
# sweep.sh BLOCK OUTDIR SIZE...  resize a pane through each COLSxROWS and save a PNG of each.
# BG and FG pass through to snap.sh.
b=$1; out=$2; shift 2
mkdir -p $out
for sz in "$@"; do
  rex block call -s "$REX_SESSION" -b $b resize "{\"columns\":${sz%x*},\"rows\":${sz#*x}}" >/dev/null
  sleep 0.5
  ${0:A:h}/snap.sh $b $out/$sz.png "$BG" "$FG" >/dev/null && echo $out/$sz.png
done
