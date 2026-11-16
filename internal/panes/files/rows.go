package files

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/ui"
)

const (
	permissionMask = 0o7777
	permissionBase = 8
)

type fileRow struct {
	native     string
	display    string
	match      string
	key        string
	ordinal    uint64
	size       uint64
	kind       v1.FilesystemEntryType
	accessible bool
	hasSize    bool
	change     client.FilesystemDirectoryChangeKind
}

type directoryPage struct {
	rows   []fileRow
	number uint64
	bytes  int
}

type rowRef struct {
	page int
	row  int
}

type directoryRows struct {
	source   string
	pages    []directoryPage
	visible  []rowRef
	bytes    int
	loaded   int
	encoding v1.FilesystemNameEncoding
	evicted  bool
}

func (rows *directoryRows) Len() int { return len(rows.visible) }

func (rows *directoryRows) Key(index int) string { return rows.at(index).key }

func (rows *directoryRows) Cells(index int, cells []string) {
	row := rows.at(index)
	prefix := ""
	if rows.source != "" {
		switch row.change {
		case client.FilesystemDirectoryAdded:
			prefix = "+ "
		case client.FilesystemDirectoryUpdated:
			prefix = "~ "
		case client.FilesystemDirectoryUnchanged:
			prefix = "  "
		}
	}
	cells[0] = prefix + entryGlyph(row.kind) + " " + row.display
	cells[1] = "—"
	if row.hasSize {
		cells[1] = ui.Bytes(row.size)
	}
	if !row.accessible {
		cells[1] = "denied"
	}
}

func (rows *directoryRows) at(index int) *fileRow {
	reference := rows.visible[index]
	return &rows.pages[reference.page].rows[reference.row]
}

func (rows *directoryRows) add(entries []*v1.FilesystemEntry, number, firstOrdinal uint64, filter string) bool {
	if len(entries) > pageEntries {
		return false
	}
	if len(entries) == 0 {
		rows.filter(filter)
		return true
	}
	size := pageCost(entries, firstOrdinal)
	if size > retainedBytes {
		return false
	}
	for len(rows.pages) >= retainedPages || rows.loaded+len(entries) > retainedRows || rows.bytes+size > retainedBytes {
		rows.bytes -= rows.pages[0].bytes
		rows.loaded -= len(rows.pages[0].rows)
		rows.pages[0] = directoryPage{}
		rows.pages = rows.pages[1:]
		rows.evicted = true
	}
	page := directoryPage{number: number, rows: make([]fileRow, 0, len(entries)), bytes: size}
	for index, entry := range entries {
		page.rows = append(page.rows, makeFileRow(entry, firstOrdinal+uint64(index), "", rows.encoding))
	}
	rows.pages = append(rows.pages, page)
	rows.bytes += page.bytes
	rows.loaded += len(page.rows)
	rows.filter(filter)
	return true
}

func makeFileRow(entry *v1.FilesystemEntry, ordinal uint64, source string, encoding v1.FilesystemNameEncoding) fileRow {
	native := string(entry.GetName())
	prefix := source
	if prefix == "" {
		prefix = strconv.FormatUint(ordinal, 10)
	}
	display := nativeDisplayName(native, entry.GetDisplayName(), encoding)
	return fileRow{
		native: native, display: display, match: strings.ToLower(display), key: prefix + ":" + native,
		ordinal: ordinal, kind: entry.GetType(), accessible: entry.GetAccessibleName(),
		size: entry.GetMetadata().GetSize(), hasSize: entry.GetMetadata() != nil && entry.GetMetadata().Size != nil,
	}
}

// SDK pages may be short because their encoded-entry budget is independent of
// the display window. Keep only bounded rows, never protobuf pages or an index.
func (rows *directoryRows) appendReconciled(
	entries []*v1.FilesystemEntry, changes []client.FilesystemDirectoryChangeKind, total int,
) bool {
	start := rows.loaded
	if start < 0 || start > retainedRows || len(entries) > retainedRows-start || len(changes) != len(entries) ||
		total < 0 || total > retainedRows {
		return false
	}
	ordinal := uint64(start)
	size := pageCost(entries, ordinal) + len(entries)*(len(rows.source)+1)
	if rows.bytes+size > retainedBytes {
		return false
	}
	if len(rows.pages) == 0 {
		rows.pages = []directoryPage{{number: 1, rows: make([]fileRow, 0, total)}}
	}
	page := &rows.pages[0]
	for index, entry := range entries {
		row := makeFileRow(entry, ordinal, rows.source, rows.encoding)
		ordinal++
		row.change = changes[index]
		page.rows = append(page.rows, row)
	}
	page.bytes += size
	rows.bytes += size
	rows.loaded += len(entries)
	return true
}

func nativeDisplayName(native, escaped string, encoding v1.FilesystemNameEncoding) string {
	if encoding != v1.FilesystemNameEncoding_FILESYSTEM_NAME_ENCODING_POSIX_BYTES || native == "" {
		return escaped
	}
	for index, character := range native {
		if character == utf8.RuneError {
			if _, size := utf8.DecodeRuneInString(native[index:]); size == 1 {
				return escaped
			}
		}
		// Literal quotes and backslashes must not mimic broker-escaped names.
		if !unicode.IsGraphic(character) || character == '"' || character == '\\' {
			return escaped
		}
	}
	return native
}

func pageCost(entries []*v1.FilesystemEntry, firstOrdinal uint64) int {
	size := 0
	for index, entry := range entries {
		lowerBytes := 0
		for _, value := range entry.GetDisplayName() {
			lowerBytes += utf8.RuneLen(unicode.ToLower(value))
		}
		digits := 1
		for value := firstOrdinal + uint64(index); value >= 10; value /= 10 {
			digits++
		}
		size += rowOverheadBytes + 2*len(entry.GetName()) + len(entry.GetDisplayName()) + lowerBytes + digits + 1
	}
	return size
}

func (rows *directoryRows) filter(filter string) {
	rows.visible = rows.visible[:0]
	query := strings.ToLower(filter)
	for pageIndex := range rows.pages {
		for rowIndex := range rows.pages[pageIndex].rows {
			if query == "" || strings.Contains(rows.pages[pageIndex].rows[rowIndex].match, query) {
				rows.visible = append(rows.visible, rowRef{page: pageIndex, row: rowIndex})
			}
		}
	}
}

type rootRows struct {
	roots []*v1.FilesystemRoot
}

func (rows *rootRows) Len() int { return len(rows.roots) }

func (rows *rootRows) Key(index int) string {
	root := rows.roots[index].GetReference()
	return root.GetId() + ":" + root.GetGeneration()
}

func (rows *rootRows) Cells(index int, cells []string) {
	root := rows.roots[index]
	cells[0] = rootLabel(root, index)
	cells[1] = "read-only"
	cells[2] = contentPolicy(root)
}

func rootLabel(root *v1.FilesystemRoot, index int) string {
	switch id := root.GetReference().GetId(); id {
	case "home":
		return "Home"
	case "working-directory":
		return "Working directory"
	case "":
		if index < 0 {
			return "Root"
		}
		return "Root " + strconv.Itoa(index+1)
	default:
		return ui.Safe(id)
	}
}

const unknownValue = "unknown"

func entryGlyph(kind v1.FilesystemEntryType) string {
	switch kind {
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE:
		return "▤"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_DIRECTORY:
		return "▸"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_SYMLINK:
		return "↗"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REPARSE_POINT:
		return "↪"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_OTHER:
		return "◇"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_UNSPECIFIED:
		return "?"
	default:
		return "?"
	}
}

func entryType(kind v1.FilesystemEntryType) string {
	switch kind {
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE:
		return "file"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_DIRECTORY:
		return "directory"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_SYMLINK:
		return "symlink"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REPARSE_POINT:
		return "reparse"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_OTHER:
		return "special"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_UNSPECIFIED:
		return unknownValue
	default:
		return unknownValue
	}
}

func contentPolicy(root *v1.FilesystemRoot) string {
	if !root.GetContentReadAllowed() {
		return "disabled"
	}
	if !root.GetContentReadSupported() {
		return "n/a"
	}
	return "enabled"
}

func metadataSize(metadata *v1.FilesystemMetadata) string {
	if metadata == nil || metadata.Size == nil {
		return "—"
	}
	return ui.Bytes(metadata.GetSize())
}

func permissions(metadata *v1.FilesystemMetadata) string {
	if metadata == nil || metadata.UnixMode == nil {
		return "permissions unavailable (no ACL inference)"
	}
	mode := metadata.GetUnixMode()
	bits := [9]byte{'-', '-', '-', '-', '-', '-', '-', '-', '-'}
	const letters = "rwxrwxrwx"
	for index := range bits {
		if mode&(1<<(len(bits)-1-index)) != 0 {
			bits[index] = letters[index]
		}
	}
	if mode&0o4000 != 0 {
		bits[2] = specialPermission(bits[2], 's', 'S')
	}
	if mode&0o2000 != 0 {
		bits[5] = specialPermission(bits[5], 's', 'S')
	}
	if mode&0o1000 != 0 {
		bits[8] = specialPermission(bits[8], 't', 'T')
	}
	return string(bits[:]) + " (" + strconv.FormatUint(uint64(mode&permissionMask), permissionBase) + ")"
}

func specialPermission(execute, lower, upper byte) byte {
	if execute == 'x' {
		return lower
	}
	return upper
}
