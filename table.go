package dstask

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/mattn/go-runewidth"
)

type Table struct {
	Header    []string
	Rows      [][]string
	RowStyles []RowStyle
	Width     int
}

type RowStyle struct {
	// ansi mode
	Mode int
	// xterm 256-colour palette
	Fg int
	Bg int
}

// header may  havetruncated words.
func NewTable(w int, header ...string) *Table {
	if w > TABLE_MAX_WIDTH {
		w = TABLE_MAX_WIDTH
	}

	return &Table{
		Header: header,
		Width:  w,
		RowStyles: []RowStyle{
			{
				Mode: MODE_HEADER,
			},
		},
	}
}

func FixStr(text string, width int) string {
	// remove after newline
	text = strings.Split(text, "\n")[0]
	length := width - runewidth.StringWidth(text)

	if length >= 0 {
		return text + strings.Repeat(" ", length)
	}

	return runewidth.Truncate(text, width, " ")
}

func (t *Table) AddRow(row []string, style RowStyle) {
	if len(row) != len(t.Header) {
		panic("Row is incorrect length")
	}

	t.Rows = append(t.Rows, row)
	t.RowStyles = append(t.RowStyles, style)
}

func ansiStyle(mode, fg, bg int) string {
	codes := []string{strconv.Itoa(mode)}
	if fg != 0 {
		codes = append(codes, fmt.Sprintf("38;5;%d", fg))
	}
	if bg != 0 {
		codes = append(codes, fmt.Sprintf("48;5;%d", bg))
	}

	return "\033[" + strings.Join(codes, ";") + "m"
}

// render table, returning count of rows rendered
// gap of zero means fit terminal exactly by truncating table -- you will want
// a larger gap to account for prompt or other text. A gap of -1 means the row
// count is not limited -- useful for reports or inspecting tasks.
func (t *Table) Render() {
	t.render(os.Stdout)
}

func (t *Table) render(w io.Writer) {
	originalWidths := make([]int, len(t.Header))

	// account for data rows using display width
	for _, row := range t.Rows {
		for j, cell := range row {
			if originalWidths[j] < runewidth.StringWidth(cell) {
				originalWidths[j] = runewidth.StringWidth(cell)
			}
		}
	}
	// account for header cells too
	for j, cell := range t.Header {
		if originalWidths[j] < runewidth.StringWidth(cell) {
			originalWidths[j] = runewidth.StringWidth(cell)
		}
	}

	// initialise with original size and reduce iteratively
	widths := append([]int(nil), originalWidths...)

	// account for gaps of 2 chrs
	widthBudget := t.Width - TABLE_COL_GAP*(len(t.Header)-1)

	for SumInts(widths...) > widthBudget {
		// find max col width index
		var maxWidth, maxWidthIndex int

		for i, w := range widths {
			if w > maxWidth {
				maxWidth = w
				maxWidthIndex = i
			}
		}

		// decrement, if 0 abort
		if widths[maxWidthIndex] == 0 {
			break
		}

		widths[maxWidthIndex] = widths[maxWidthIndex] - 1
	}

	rows := append([][]string{t.Header}, t.Rows...)

	for i, row := range rows {
		mode := t.RowStyles[i].Mode
		fg := t.RowStyles[i].Fg
		bg := t.RowStyles[i].Bg

		// default mode; leave zero fg/bg unset so the terminal defaults are used
		if mode == 0 {
			mode = MODE_DEFAULT
		}

		resetFg := "\033[39m"
		if fg != 0 {
			resetFg = fmt.Sprintf("\033[38;5;%dm", fg)
		}

		cells := row
		for i, w := range widths {
			trimmed := FixStr(cells[i], w)

			// support ' / ' markup -- show notes faded. Insert ANSI escape
			// formatting, ensuring reset to original colour for given row.
			if strings.Contains(trimmed, " "+NOTE_MODE_KEYWORD+" ") {
				trimmed = strings.Replace(
					FixStr(cells[i], w+2),
					" "+NOTE_MODE_KEYWORD+" ",
					fmt.Sprintf("\033[38;5;%dm ", FG_NOTE),
					1,
				) + resetFg
			}

			cells[i] = trimmed
		}

		line := strings.Join(cells, strings.Repeat(" ", TABLE_COL_GAP))

		// print style, line then reset
		_, _ = fmt.Fprintf(w, "%s%s\033[0m\n", ansiStyle(mode, fg, bg), line)
	}
}
