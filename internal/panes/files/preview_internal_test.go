package files

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	v1 "github.com/omniviewdev/systems-broker/api/v1"

	"github.com/omniviewdev/systems-console/internal/ui"
)

func TestCloseWipesDeliveredAndUndeliveredPreviewPayloads(t *testing.T) {
	t.Parallel()
	for _, delivered := range []bool{false, true} {
		name := "pending-message"
		if delivered {
			name = "adopted-message"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			payload := []byte{0, 0xff, '\x1b', 's', 'e', 'c', 'r', 'e', 't'}
			result := &v1.FilesystemReadResult{Data: payload}
			owner := &previewOwner{}
			owner.store(result)
			model := New(ui.NewTheme(true, true))
			model.readOwner = owner
			if delivered {
				model.preview = owner.result()
			}
			model.Close()
			if !bytes.Equal(payload, make([]byte, len(payload))) || result.GetData() != nil || owner.result() != nil {
				t.Fatal("Close retained preview bytes outside the visible model")
			}
			latePayload := []byte("late native range")
			owner.store(&v1.FilesystemReadResult{Data: latePayload})
			if !bytes.Equal(latePayload, make([]byte, len(latePayload))) {
				t.Fatal("a post-close native result retained its bytes")
			}
		})
	}
}

func TestPreviewEpochsRejectSameNameAcrossSessionViewAndRequest(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		stamp epoch
	}{
		{name: "A-B-A-view", stamp: epoch{session: 7, view: 1, request: 11}},
		{name: "other-session", stamp: epoch{session: 6, view: 3, request: 11}},
		{name: "older-selected-request", stamp: epoch{session: 7, view: 3, request: 10}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			oldBytes, currentBytes := []byte("old range"), []byte("current range")
			oldOwner, currentOwner := &previewOwner{}, &previewOwner{}
			oldOwner.store(&v1.FilesystemReadResult{Data: oldBytes})
			currentOwner.store(&v1.FilesystemReadResult{Data: currentBytes})
			defer currentOwner.close()
			model := New(ui.NewTheme(true, true))
			model.active = true
			model.sessionEpoch, model.viewEpoch, model.readID = 7, 3, 11
			model.metadataKey = "same-native-row"
			model.readOwner, model.preview = currentOwner, currentOwner.result()
			model.acceptPreview(&previewMsg{
				epoch: test.stamp, key: "same-native-row", owner: oldOwner,
			})
			if !bytes.Equal(oldBytes, make([]byte, len(oldBytes))) {
				t.Fatal("stale preview payload was not wiped")
			}
			if !bytes.Equal(model.preview.GetData(), []byte("current range")) || model.readOwner != currentOwner {
				t.Fatal("stale preview replaced or cleared the current same-name payload")
			}
		})
	}
}

func TestVisiblePreviewSegmentsKeepNULAndControlsBounded(t *testing.T) {
	t.Parallel()
	payload := make([]byte, previewBytes)
	payload[7], payload[8] = '\x1b', '\x07'
	expected := bytes.Clone(payload)
	lines := textLines(payload, math.MaxInt64-previewBytes, 0, 80, 6)
	if len(lines) != 6 || !strings.Contains(lines[0], `\x00`) {
		t.Fatalf("visible NUL preview = %v", lines)
	}
	for _, line := range lines {
		if ansi.StringWidth(line) > 80 || strings.ContainsAny(line, "\x00\x1b\x07") {
			t.Fatalf("unsafe or unbounded visible line: %q", line)
		}
	}
	hex := hexLines(payload, math.MaxInt64-previewBytes, 1, 42, 4)
	if len(hex) != 4 {
		t.Fatalf("hex preview rendered %d rows; want four visible rows", len(hex))
	}
	for _, line := range hex {
		if ansi.StringWidth(line) > 42 {
			t.Fatalf("narrow hex line lost bytes through clipping: %q", line)
		}
	}
	if !bytes.Equal(payload, expected) {
		t.Fatal("rendering changed native file bytes")
	}
}

func TestPreviewEvidenceNeverClaimsImmutableContent(t *testing.T) {
	t.Parallel()
	before := &v1.FilesystemMetadata{Revision: []byte{1, 2, 3, 4}, Identity: []byte("same-object")}
	after := &v1.FilesystemMetadata{Revision: []byte{1, 2, 3, 5}, Identity: []byte("same-object")}
	result := &v1.FilesystemReadResult{
		Data: []byte{0, 1}, RequestedLength: 8, Eof: true, Before: before, After: after,
	}
	evidence := previewEvidence(result)
	if !strings.Contains(evidence, "CHANGED") || !strings.Contains(evidence, "PARTIAL") ||
		!strings.Contains(evidence, "not immutable") {
		t.Fatalf("missing changed/partial/weak evidence: %q", evidence)
	}
	result.After = before
	evidence = previewEvidence(result)
	if !strings.Contains(evidence, "no change detected") || !strings.Contains(evidence, "not immutable") {
		t.Fatalf("matching metadata falsely proved content stability: %q", evidence)
	}
}
