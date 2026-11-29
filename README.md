<img src="design/rexcell-128.png" width="96" alt="Rexie, Rex's mascot, drawn in cells">

# Rexcell

Rexcell is a CSV and TSV viewer that runs in a Rex pane. It's the first app in the Rex line: small tools that live inside Rex and look like they belong there. It opens instantly, follows the Rex theme in light and dark, and redraws cleanly at any size or split.

![Rexcell open on a 400-row orders file, row 200 selected](design/screenshot.png)

It shows a file the way I want to read one. Numbers line up on the right and never get cut off, because a clipped number is a wrong number; when one doesn't fit you see `###`, like a spreadsheet. Big numbers get commas on screen, while `y` copies the digits the file has. Years, zip codes and ID columns stay plain, since "2,025" reads wrong. Empty cells get a faint dot.

The row numbers on the left belong to the file, so row 212 is still row 212 after a sort or a filter, and the bottom line names that row and the column you're on. Once you scroll past the first few columns, the first one stays pinned at the left, so every row keeps its name. A web address opens whole with cmd-click, even when a cell shows only its start or a record wraps it.

## Opening a file

In any Rex pane, ctrl+cmd+t opens a picker over the tables under that pane's folder. Type to narrow it and press enter. While a file is open, the tab takes its name.

From a shell:

```
./install.sh && rexcell examples/orders.csv   # try it right away
rexcell data.csv                              # open a file
rexcell ~/some/folder                         # pick one under a folder (no argument means this folder)
rexcell +120 -c price data.csv                # open on row 120, in the price column
rexcell -d ';' export.csv                     # split on semicolons instead of guessing
cat data.csv | rexcell -                      # read from a pipe
```

`rexcell --help` has the rest. Options go before or after the file, and a mistyped one is an error instead of a confusing "file not found".

From an agent or script, `rex do csv path=data.csv row=120 col=price` opens the file in a split beside the focused pane, on that cell (see the `init.lua` snippet below).

A file that won't open drops you into the picker for its folder, with the reason at the bottom and the list already narrowed to the name you typed. A typo is one keystroke from the right table.

Rexcell guesses the separator (comma, tab, semicolon or pipe) from the first few lines. Files ending in `.tsv`, `.tab` or `.psv` skip the guess, and `-d` overrides it. That matters for European exports, where semicolons split the fields and commas sit inside the numbers. A byte-order mark and `#` note lines at the top are skipped.

The picker looks five folders deep and leaves out hidden folders and build folders like `node_modules`. In a huge folder it stops at 3,000 files or 0.4 seconds, whichever comes first, so it still opens at once. Point it at a subfolder to see past that.

## Keys

`?` inside the app shows the whole card.

| Key | Does |
|---|---|
| arrows or `h j k l` | Move a cell |
| `g` and `G` | First and last row |
| `0` and `$` | First and last column |
| ctrl+d and ctrl+u | Half a page down or up |
| `:` | Jump to a row number or a column name. The cursor moves as you type and the prompt names the column it landed on. When several names match, tab steps through them. Enter keeps it, esc goes back. |
| enter | Open the row as a record, then left and right to step through rows |
| `i` | Inspect the column: how full it is, distinct values, the most common ones, and a histogram for numbers. When the numbers run across a wide range and bunch at the bottom, the histogram goes to a log scale and says so. |
| `s` | Sort by the column: biggest first for numbers, newest first for dates, A to Z for text. Again to flip it, a third time to go back to file order. |
| `/` | Filter rows as you type. Each word can match a different column, and a row has to hold all of them. Esc clears. |
| `y` and `Y` | Copy the cell, or the whole row tab-separated |
| `o` | Open another file |
| `q` | Quit |

## Using it well

- After `:`, read the bottom line. It names the column you landed on and says "1 of 3" when other names match too. In the chip file, `:h100e` starts on the 5th percentile, and two tabs get the median.
- After a sort or a filter, the bottom line reads "row 144 · 3 of 176": row 144 of the file, third in the list you're looking at.
- Give the filter every word that narrows it. "nvidia q3 2025" gives Nvidia's four rows for that quarter.
- A long name loses its middle, not its end, so twins stay apart: "Number…(5th percentile)" and "Number…(95th percentile)". The bottom line shows the whole name of the column you're on.
- The column card counts only the rows a filter leaves, and says so at the bottom. When nearly every value is different, it skips the most common list and says how often the top one shows up.
- `:` with a number goes to that row of the file, even after a sort.

## Rexie

The mark is Rexie, Rex's own mascot, redrawn in cells. I traced it from the Rex app icon and cleaned it up by hand: four round nubs of crest, the domed snout, the mouth and one tall terracotta eye. Terracotta is the only color Rexcell owns, and it's also the color of the selected cell. Everything else is mixed from the terminal's own text and background, so it sits inside any theme and stays readable.

Rexie shows up on the `?` card, in `rexcell --version`, and anywhere there's nothing to read. Open an empty folder or a file with a header and no rows and you'll find it asleep.

`mark.go` holds the grid and is the only copy. `design/build_icons.py` redraws every icon from it.

## Building it

It needs Go 1.26.

```
./install.sh          build and install to ~/.local/bin
```

The script deletes the old binary before copying the new one. Copying over it in place leaves macOS holding a stale signature, and the next launch gets killed.

Run `gofmt -l .`, `go vet ./...` and `go test ./...` to verify changes. For speed, `RX_BIG=big.csv go test -run x -bench BigFile` times the heavy paths. On a 500,000-row, 42 MB file it loads in about a quarter of a second, sorts in a tenth, and narrows a filter in about 30 ms a keystroke.

| File | Job |
|---|---|
| `main.go` | Starts the app, reads options and keys, sorts, filters and jumps |
| `data.go` | Loads the file, guesses the separator and column types, works out column stats |
| `render.go` | Draws the table, the record, the column inspector and the help card |
| `picker.go` | The file picker |
| `theme.go` | Reads the terminal's colors and builds the palette |
| `mark.go` | Rexie |
| `design/` | The icons and the script that draws them |
| `dev/` | `snap.sh` renders a Rex pane to a PNG without a screen capture; `sweep.sh` does it at a list of sizes |

## Wiring it into Rex (`init.lua`)

Add this to `~/.config/rex/init.lua` and run `rex config reload` to bind `ctrl+cmd+t` in any Rex pane:

```lua
rex.action{
  name = "csv",
  title = "Open Table (Rexcell)…",
  category = "Apps",
  args = { path = "string?", row = "string?", col = "string?" },
  run = function(ctx, args)
    local bin = os.getenv("HOME") .. "/.local/bin/rexcell"
    local cmd = { bin }
    if args.row then table.insert(cmd, "+" .. args.row) end
    if args.col then table.insert(cmd, "-c"); table.insert(cmd, args.col) end
    table.insert(cmd, args.path or ".")
    return rex.session.split{
      session_id = ctx.session_id,
      block_id = ctx.block_id,
      direction = "right",
      command = cmd,
    }
  end,
}
rex.bind("ctrl+cmd+t", "csv")
```

## More in the Rex line

| Tool | What it does |
|---|---|
| [rex-tour](https://github.com/samay58/rex-tour) | Interactive 8-chapter tour that teaches Rex from inside Rex |
| [rexcell](https://github.com/samay58/rexcell) | Fast CSV/TSV viewer built for Rex splits, with histograms and Rexie |
| [rex-voice](https://github.com/samay58/rex-voice) | Native macOS Liquid Glass voice navigator for Rex |

## License

MIT
