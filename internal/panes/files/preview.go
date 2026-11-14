package files

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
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

func (model *Model) previewLines() []string {
	height := model.previewHeight()
	if height == 0 {
		return nil
	}
	if model.previewBusy {
		return []string{"Preview: reading one bounded regular-file range…"}
	}
	if model.previewErr != nil {
		return []string{
			"Preview: " + ui.Safe(describeError(model.previewErr)),
			"No retry or fallback read. Enter inspects fresh metadata and requests a new range.",
		}
	}
	result := model.preview
	if result == nil {
		return nil
	}
	mode := "text"
	if model.previewHex {
		mode = "hex"
	}
	lines := make([]string, 0, height)
	lines = append(lines,
		fmt.Sprintf("Preview %s · offset %d · count %d/%d · EOF %t", mode,
			result.GetOffset(), len(result.GetData()), result.GetRequestedLength(), result.GetEof()),
		previewEvidence(result),
	)
	if len(result.GetData()) == 0 {
		return append(lines, "(empty range; no file bytes retained)")
	}
	if model.previewHex {
		return append(lines, hexLines(result.GetData(), result.GetOffset(), model.previewLine,
			model.width, height-previewHeaderLines)...)
	}
	return append(lines, textLines(result.GetData(), result.GetOffset(), model.previewLine,
		model.width, height-previewHeaderLines)...)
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
	lineBytes := hexLineBytes(width)
	if lineBytes <= 0 || skip < 0 || skip > len(data)/lineBytes {
		return lines
	}
	consumed := uint64(skip) * uint64(lineBytes)
	data = data[consumed:]
	offset += consumed
	for len(lines) < count && len(data) > 0 {
		chunk := data[:min(len(data), lineBytes)]
		var out strings.Builder
		fmt.Fprintf(&out, "%016x  ", offset)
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

func textLines(data []byte, offset uint64, skip, width, count int) []string {
	lines := make([]string, 0, max(0, count))
	limit := textSegmentBytes(width)
	start := 0
	for index := 0; index < skip && start < len(data); index++ {
		start = textSegment(data, start, limit).next
	}
	for len(lines) < count && start < len(data) {
		segment := textSegment(data, start, limit)
		line := fmt.Sprintf("%016x  %s", offset+uint64(start), ui.Safe(string(data[start:segment.end])))
		lines = append(lines, line)
		start = segment.next
	}
	return lines
}

func textSegmentBytes(width int) int {
	// Each raw byte may expand to four terminal-safe characters. Names and file
	// bytes stay untouched; only this bounded visible segment becomes a string.
	return max(utf8.UTFMax, (width-previewOffsetMargin)/maximumEscapedByteCells)
}

func hexLineBytes(width int) int {
	return min(hexMaximumLineBytes, max(1, (width-hexFixedCells)/hexCellsPerByte))
}

type textRange struct {
	end  int
	next int
}

func textSegment(data []byte, start, limit int) textRange {
	end := min(len(data), start+limit)
	if newline := bytes.IndexByte(data[start:end], '\n'); newline >= 0 {
		end = start + newline
		return textRange{end: end, next: end + 1}
	}
	if end < len(data) {
		for end > start && !utf8.RuneStart(data[end]) {
			end--
		}
		if end == start {
			end = min(len(data), start+limit)
		}
	}
	return textRange{end: end, next: end}
}

func (model *Model) previewLineCount() int {
	if model.preview == nil {
		return 0
	}
	data := model.preview.GetData()
	if model.previewHex {
		lineBytes := hexLineBytes(model.width)
		return (len(data) + lineBytes - 1) / lineBytes
	}
	count, start := 0, 0
	for start < len(data) {
		start = textSegment(data, start, textSegmentBytes(model.width)).next
		count++
	}
	return count
}
