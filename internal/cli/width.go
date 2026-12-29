package cli

import (
	"os"
	"strconv"
)

// defaultWidth is the line width when stdout is not a terminal and COLUMNS
// is unset.
const defaultWidth = 100

// termWidth is stdout's width in columns.
func termWidth() int { return widthOf(os.Stdout.Fd(), os.Getenv) }

// widthOf is the terminal width of fd, else COLUMNS, else defaultWidth.
func widthOf(fd uintptr, getenv func(string) string) int {
	if w, _ := ttySize(fd); w > 0 {
		return w
	}
	if n, err := strconv.Atoi(getenv("COLUMNS")); err == nil && n > 0 {
		return n
	}
	return defaultWidth
}

// termSize is stdout's width and height in cells, else termWidth and LINES,
// else 24 rows.
func termSize() (width, height int) {
	if w, h := ttySize(os.Stdout.Fd()); w > 0 && h > 0 {
		return w, h
	}
	height = 24
	if n, err := strconv.Atoi(os.Getenv("LINES")); err == nil && n > 0 {
		height = n
	}
	return termWidth(), height
}
