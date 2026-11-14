package files

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"math/bits"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

// previewOwner also covers the interval after a command returns but before Tea
// delivers its message. Closing the pane wipes those undelivered bytes as well.
type previewOwner struct {
	api        readAPI
	sessionCtx context.Context
	work       *rpcGate
	value      *v1.FilesystemReadResult
	mu         sync.Mutex
	closed     bool
}

func newPreviewOwner(sessionCtx context.Context, api readAPI, work *rpcGate) *previewOwner {
	return &previewOwner{api: api, sessionCtx: sessionCtx, work: work}
}

func (owner *previewOwner) fetch(ctx context.Context, request *v1.FilesystemReadRequest) error {
	if err := owner.work.acquire(ctx, owner.sessionCtx); err != nil {
		owner.close()
		return err
	}
	defer owner.work.release()
	owner.mu.Lock()
	closed := owner.closed
	owner.mu.Unlock()
	if closed || ctx.Err() != nil {
		owner.close()
		return context.Canceled
	}
	result, err := owner.api.FilesystemRead(owner.sessionCtx, request)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		clearReadResult(result)
		owner.close()
	} else {
		owner.store(result)
	}
	return err
}

func (owner *previewOwner) store(result *v1.FilesystemReadResult) {
	owner.mu.Lock()
	defer owner.mu.Unlock()
	if owner.closed {
		clearReadResult(result)
		return
	}
	clearReadResult(owner.value)
	owner.value = result
}

func (owner *previewOwner) result() *v1.FilesystemReadResult {
	owner.mu.Lock()
	defer owner.mu.Unlock()
	return owner.value
}

func (owner *previewOwner) close() {
	owner.mu.Lock()
	defer owner.mu.Unlock()
	owner.closed = true
	clearReadResult(owner.value)
	owner.value = nil
}

func clearReadResult(result *v1.FilesystemReadResult) {
	if result != nil {
		clear(result.GetData())
		result.Data = nil
	}
}

func textLike(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	for _, value := range data {
		if value < ' ' && value != '\n' && value != '\r' && value != '\t' || value == 0x7f {
			return false
		}
	}
	return true
}

func (model *Model) previewLines(width, height int) []string {
	if height <= 0 {
		return nil
	}
	if model.previewBusy {
		return []string{"Reading…"}
	}
	if model.previewErr != nil {
		return []string{describeError(model.previewErr)}
	}
	result := model.preview
	if result == nil {
		return nil
	}
	mode := "text"
	if model.previewHex {
		mode = "hex"
	}
	badges := make([]string, 0, previewBadgeCapacity)
	if result.GetSourceChanged() ||
		!bytes.Equal(result.GetBefore().GetRevision(), result.GetAfter().GetRevision()) ||
		!bytes.Equal(result.GetBefore().GetIdentity(), result.GetAfter().GetIdentity()) {
		badges = append(badges, "CHANGED")
	}
	if len(result.GetData()) < int(result.GetRequestedLength()) {
		badges = append(badges, "PARTIAL")
	}
	if result.GetEof() {
		badges = append(badges, "EOF")
	}
	badges = append(badges, "@"+strconv.FormatUint(result.GetOffset(), 10))
	lines := make([]string, 0, height)
	if previewHeaderHeight(height) == 1 {
		lines = append(lines, mode+" · "+strings.Join(badges, " · "))
	} else {
		lines = append(lines, mode+" · "+ui.Bytes(uint64(len(result.GetData()))), strings.Join(badges, " · "))
	}
	if height <= len(lines) {
		return lines[:height]
	}
	if len(result.GetData()) == 0 {
		return append(lines, "(empty range)")
	}
	contentHeight := height - len(lines)
	if model.previewHex {
		content := hexLines(result.GetData(), result.GetOffset(), model.previewLine, width, contentHeight)
		if len(content) == 0 {
			return append(lines, "Widen for hex")
		}
		return append(lines, content...)
	}
	return append(lines, textLines(result.GetData(), model.previewLine, width, contentHeight)...)
}

func previewEvidence(result *v1.FilesystemReadResult) string {
	changed := result.GetSourceChanged() ||
		!bytes.Equal(result.GetBefore().GetRevision(), result.GetAfter().GetRevision()) ||
		!bytes.Equal(result.GetBefore().GetIdentity(), result.GetAfter().GetIdentity())
	change := "no change detected"
	if changed {
		change = "CHANGED"
	}
	coverage := "full range"
	if len(result.GetData()) < int(result.GetRequestedLength()) {
		coverage = "PARTIAL"
	}
	return "Weak rev " + shortEvidence(result.GetBefore().GetRevision()) + "→" +
		shortEvidence(result.GetAfter().GetRevision()) + "; " + change + "; " + coverage + "; not immutable"
}

func shortEvidence(value []byte) string {
	if len(value) == 0 {
		return "unavailable"
	}
	const evidenceBytes = 4
	prefix := hex.EncodeToString(value[:min(len(value), evidenceBytes)])
	if len(value) > evidenceBytes {
		prefix += "…"
	}
	return prefix
}

func hexLines(data []byte, offset uint64, skip, width, count int) []string {
	lines := make([]string, 0, max(0, count))
	lastOffset := max(offset, offset+uint64(len(data)))
	offsetWidth := hexOffsetWidth(lastOffset)
	lineBytes := hexLineBytes(width, lastOffset)
	if lineBytes <= 0 || skip < 0 || skip > len(data)/lineBytes {
		return lines
	}
	consumed := uint64(skip) * uint64(lineBytes)
	data = data[consumed:]
	offset += consumed
	for len(lines) < count && len(data) > 0 {
		chunk := data[:min(len(data), lineBytes)]
		var out strings.Builder
		fmt.Fprintf(&out, "%0*x  ", offsetWidth, offset)
		for _, value := range chunk {
			fmt.Fprintf(&out, "%02x ", value)
		}
		out.WriteString(strings.Repeat("   ", lineBytes-len(chunk)))
		out.WriteString(" |")
		for _, value := range chunk {
			if value >= ' ' && value <= '~' {
				out.WriteByte(value)
			} else {
				out.WriteByte('.')
			}
		}
		out.WriteByte('|')
		lines = append(lines, out.String())
		offset += uint64(len(chunk))
		data = data[len(chunk):]
	}
	return lines
}

func textLines(data []byte, skip, width, count int) []string {
	lines := make([]string, 0, max(0, count))
	start := 0
	for index := 0; index < skip && start < len(data); index++ {
		start = textSegment(data, start, width).next
	}
	for len(lines) < count && start < len(data) {
		segment := textSegment(data, start, width)
		lines = append(lines, ui.Safe(string(data[start:segment.end])))
		start = segment.next
	}
	return lines
}

func hexLineBytes(width int, offset uint64) int {
	offsetWidth := hexOffsetWidth(offset)
	return min(hexMaximumLineBytes, max(0, (width-offsetWidth-hexFixedCells)/hexCellsPerByte))
}

func hexOffsetWidth(offset uint64) int {
	return max(minimumHexOffsetDigits, (bits.Len64(offset)+hexDigitBits-1)/hexDigitBits)
}

type textRange struct {
	end  int
	next int
}

func textSegment(data []byte, start, width int) textRange {
	end, cells := start, 0
	for end < len(data) {
		if data[end] == '\n' {
			return textRange{end: end, next: end + 1}
		}
		character, size := utf8.DecodeRune(data[end:])
		var cellWidth int
		switch {
		case character == utf8.RuneError && size == 1:
			cellWidth = 4
		case character == '\\' || character == '"':
			// Safe quotes these characters when the segment also has controls.
			cellWidth = 2
		case character >= ' ' && character <= '~':
			cellWidth = 1
		case unicode.IsGraphic(character):
			// Reserve two cells so emoji presentation cannot widen a segment.
			cellWidth = 2
		default:
			var scratch [16]byte
			quoted := strconv.AppendQuoteToGraphic(scratch[:0], string(data[end:end+size]))
			cellWidth = len(quoted) - quoteDelimiterBytes
		}
		if cells+cellWidth > width && end > start {
			break
		}
		end += size
		cells += cellWidth
		if cells >= max(1, width) {
			break
		}
	}
	return textRange{end: end, next: end}
}

func (model *Model) previewLineCount() int {
	if model.preview == nil {
		return 0
	}
	data := model.preview.GetData()
	width := max(0, model.dimensions().detailWidth-paneBorderLines)
	if width == 0 {
		return 0
	}
	if model.previewHex {
		offset := model.preview.GetOffset()
		lineBytes := hexLineBytes(width, max(offset, offset+uint64(len(data))))
		if lineBytes == 0 {
			return 0
		}
		return (len(data) + lineBytes - 1) / lineBytes
	}
	count, start := 0, 0
	for start < len(data) {
		start = textSegment(data, start, width).next
		count++
	}
	return count
}
