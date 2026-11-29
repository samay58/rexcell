#!/bin/zsh
# snap.sh BLOCK OUT.png [BG] [FG]  render a Rex pane's screen to a PNG for review, without
# a screen capture (so no other app can show up in it).
# BG and FG stand in for the theme's default colors, which the HTML leaves out.
# Block characters (█ ▀ ▄) are drawn as exact cell halves, the way Rex draws them,
# so half-block art like the mark stays solid at the normal line height.
b=$1; out=$2; bg=${3:-#1d1f21}; fgc=${4:-#c5c8c6}; lh=1.35
html=$(rex block call -s "$REX_SESSION" -b "$b" format '{"format":"html"}' | jq -r .content |
  perl -CSD -pe 's/█|&#9608;/<i class=f><\/i>/g; s/▀|&#9600;/<i class=u><\/i>/g; s/▄|&#9604;/<i class=d><\/i>/g')
size=$(rex block call -s "$REX_SESSION" -b "$b" size)
cols=$(echo $size | jq -r '.columns'); rows=$(echo $size | jq -r '.rows')
page=${out%.png}.html
cat > $page <<H
<html><head><style>
i{display:inline-block;width:1ch;height:${lh}em;vertical-align:top;background-color:inherit}
i.f{background-image:linear-gradient(currentColor,currentColor)}
i.u{background-image:linear-gradient(currentColor 50%,transparent 50%)}
i.d{background-image:linear-gradient(transparent 50%,currentColor 50%)}
</style></head><body style="margin:0;background:$bg;padding:18px"><div style="font: 14px/$lh 'SF Mono','JetBrains Mono',Menlo,monospace;color:$fgc">$html</div></body></html>
H
w=$(( cols * 9 + 40 )); h=$(( rows * 14 * lh + 40 )); h=${h%.*}
"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new --disable-gpu --hide-scrollbars --window-size=$w,$h --screenshot=$out "file://$page" >/dev/null 2>&1
rm -f $page
echo "$out ${cols}x${rows}"
