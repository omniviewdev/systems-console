package files

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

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
	kind       v1.FilesystemEntryType
	accessible bool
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
	pages   []directoryPage
	visible []rowRef
	bytes   int
	loaded  int
	evicted bool
}

func (rows *directoryRows) Len() int { return len(rows.visible) }

func (rows *directoryRows) Key(index int) string { return rows.at(index).key }

func (rows *directoryRows) Cells(index int, cells []string) {
	row := rows.at(index)
	cells[0] = row.display
	cells[1] = entryType(row.kind)
	cells[2] = "select to inspect"
	if !row.accessible {
		cells[2] = "native name cannot be opened"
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
		native := string(entry.GetName())
		ordinal := firstOrdinal + uint64(index)
		key := strconv.FormatUint(ordinal, 10) + ":" + native
		match := strings.ToLower(entry.GetDisplayName())
		page.rows = append(page.rows, fileRow{
			native: native, display: entry.GetDisplayName(), match: match, key: key,
			ordinal: ordinal, kind: entry.GetType(), accessible: entry.GetAccessibleName(),
		})
	}
	rows.pages = append(rows.pages, page)
	rows.bytes += page.bytes
	rows.loaded += len(page.rows)
	rows.filter(filter)
	return true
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
	cells[0] = root.GetReference().GetId()
	cells[1] = contentPolicy(root)
	cells[2] = root.GetSource()
}

func entryType(kind v1.FilesystemEntryType) string {
	switch kind {
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REGULAR_FILE:
		return "file"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_DIRECTORY:
		return "directory"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_SYMLINK:
		return "symlink (not followed)"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_REPARSE_POINT:
		return "reparse (not followed)"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_OTHER:
		return "special object"
	case v1.FilesystemEntryType_FILESYSTEM_ENTRY_TYPE_UNSPECIFIED:
		return "type unknown"
	default:
		return "unsupported type"
	}
}

func contentPolicy(root *v1.FilesystemRoot) string {
	if !root.GetContentReadAllowed() {
		return "content denied by grant"
	}
	if !root.GetContentReadSupported() {
		return "content unsupported"
	}
	return "content granted"
}

func metadataSize(metadata *v1.FilesystemMetadata) string {
	if metadata == nil || metadata.Size == nil {
		return "size unavailable"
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
