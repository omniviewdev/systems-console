// Package ui contains terminal-safe presentation primitives shared by console panes.
package ui

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

const maxTextBytes = 64 << 10

// Safe turns remote text into one printable line without terminal control sequences.
// Printable text needs no allocation; invalid bytes and controls use Go escapes.
func Safe(value string) string {
	if len(value) > maxTextBytes {
		value = value[:maxTextBytes]
	}
	for index, character := range value {
		switch {
		case character == utf8.RuneError:
			if _, size := utf8.DecodeRuneInString(value[index:]); size > 1 {
				continue
			}
		case unicode.IsGraphic(character):
			continue
		}
		quoted := strconv.QuoteToGraphic(value)
		return quoted[1 : len(quoted)-1]
	}
	return value
}

// SafeLines preserves bounded line boundaries while escaping each remote line.
func SafeLines(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(value) > maxTextBytes {
		value = value[:maxTextBytes]
	}
	var out strings.Builder
	for index := range limit {
		line, remainder, found := strings.Cut(value, "\n")
		if index != 0 {
			out.WriteByte('\n')
		}
		out.WriteString(Safe(line))
		if !found {
			break
		}
		value = remainder
	}
	return out.String()
}

// Clip constrains locally styled text to a terminal-cell width.
// Remote text must pass through Safe before local styling.
func Clip(value string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(value, width, "…")
}

// ClipMiddle fits value in width cells, keeping its start and its end around an ellipsis.
func ClipMiddle(value string, width int) string {
	total := ansi.StringWidth(value)
	if total <= width {
		return value
	}
	const shortest = 3
	if width < shortest {
		return Clip(value, width)
	}
	const halves = 2
	tail := (width - 1) / halves
	head := width - 1 - tail
	return ansi.Truncate(value, head, "") + "…" + ansi.TruncateLeft(value, total-tail, "")
}

// Bytes formats a byte count with explicit binary units.
func Bytes(value uint64) string {
	const base = uint64(1024)
	units := [...]string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	unit := 0
	whole, fraction := value, uint64(0)
	for whole >= base && unit < len(units)-1 {
		fraction = whole % base
		whole /= base
		unit++
	}
	if unit == 0 {
		return strconv.FormatUint(whole, 10) + " " + units[unit]
	}
	const decimal = uint64(10)
	return strconv.FormatUint(whole, 10) + "." + strconv.FormatUint(fraction*decimal/base, 10) + " " + units[unit]
}
