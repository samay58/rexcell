# build_icons.py  draw Rexcell's icons from the mark grid in mark.go (the one copy).
# Writes rexcell.svg (light tile), rexcell-dark.svg, rexcell-small.svg (32 px and below), rexcell-mark.svg (no tile,
# takes the text color), wordmark.svg, and 512 and 128 px PNGs of the light tile.
import pathlib, re, subprocess

here = pathlib.Path(__file__).resolve().parent
grid = re.findall(r'^\s*"([.#o]+)",$', (here.parent / "mark.go").read_text(), re.M)
assert grid and all(len(r) == len(grid[0]) for r in grid), "mark grid not found in mark.go"

# Same values as theme.go's fallback ink and accent; the paper tiles are warm off-white and near-black.
INK, INK_DARK = "#1d1c1a", "#e8e6e1"
ACC, ACC_DARK = "#b4532a", "#e39a72"
PAPER, NIGHT = "#f6f3ee", "#1b1a18"

def cells(ink, acc, x0, y0, cell, gap=0.14):
    g, out = cell * gap, []
    for y, row in enumerate(grid):
        for x, ch in enumerate(row):
            if ch != ".":
                out.append(f'<rect x="{x0+x*cell+g/2:.2f}" y="{y0+y*cell+g/2:.2f}" width="{cell-g:.2f}" '
                           f'height="{cell-g:.2f}" rx="{cell*0.12:.2f}" fill="{acc if ch == "o" else ink}"/>')
    return "".join(out)

def icon(bg, ink, acc, gap=0.14):
    # 100-unit tile, the mark centered with 16 units of padding on its long side.
    cell = 68 / max(len(grid), len(grid[0]))
    x0, y0 = (100 - len(grid[0]) * cell) / 2, (100 - len(grid) * cell) / 2
    tile = f'<rect width="100" height="100" rx="22" fill="{bg}"/>' if bg else ""
    return f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">{tile}{cells(ink, acc, x0, y0, cell, gap)}</svg>\n'

def wordmark():
    cell, h = 4, len(grid) * 4
    mark = cells(INK, ACC, 0, 0, cell)
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {len(grid[0])*cell+16+round(h*0.9*0.62*7)} {h}">{mark}'
            f'<text x="{len(grid[0])*cell+12}" y="{h*0.78:.1f}" font-family="SF Mono, Menlo, ui-monospace, monospace" '
            f'font-weight="600" font-size="{h*0.9:.1f}" fill="{INK}">rexcell</text></svg>\n')

(here / "rexcell.svg").write_text(icon(PAPER, INK, ACC))
(here / "rexcell-dark.svg").write_text(icon(NIGHT, INK_DARK, ACC_DARK))
# At 32 px and below the gaps blur into noise, so the small tile is solid pixels.
(here / "rexcell-small.svg").write_text(icon(PAPER, INK, ACC, gap=0))
(here / "rexcell-mark.svg").write_text(icon(None, "currentColor", ACC))
(here / "wordmark.svg").write_text(wordmark())

chrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
for size in (512, 128):
    page = here / f".png-{size}.html"
    page.write_text(f'<html><body style="margin:0;background:transparent">'
                    f'<img src="rexcell.svg" width="{size}" height="{size}"></body></html>')
    subprocess.run([chrome, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--default-background-color=00000000",
                    f"--window-size={size},{size}", f"--screenshot={here}/rexcell-{size}.png", page.as_uri()],
                   capture_output=True, check=True)
    page.unlink()
print("wrote", ", ".join(sorted(p.name for p in here.iterdir() if p.suffix in (".svg", ".png"))))
