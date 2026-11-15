package files

import (
	"bytes"
	"context"
	"math"
	"strings"
	"testing"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

func testPreviewMetadata() *v1.FilesystemMetadata {
	return &v1.FilesystemMetadata{
		Identity: []byte("native-test-object"), Revision: bytes.Repeat([]byte{1}, 32),
	}
}

func testPreviewRequest(length uint32) *v1.FilesystemReadRequest {
	target := location{root: testRoot(), components: []component{{native: "selected"}}}
	return &v1.FilesystemReadRequest{Target: target.wire(), Length: length}
}

func testPreviewResult(request *v1.FilesystemReadRequest, payload []byte) *v1.FilesystemReadResult {
	return &v1.FilesystemReadResult{
		Offset: request.GetOffset(), RequestedLength: request.GetLength(), Data: payload,
		Eof: len(payload) < int(request.GetLength()), Before: testPreviewMetadata(), After: testPreviewMetadata(),
	}
}

func testFilesystemPreview(
	sessionCtx context.Context, t *testing.T, api client.FilesystemPreviewClient, request *v1.FilesystemReadRequest,
) *client.FilesystemPreview {
	t.Helper()
	owner, err := client.NewFilesystemPreview(sessionCtx, api, request)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Abandon)
	return owner
}

func testPendingPreview(t *testing.T, result *v1.FilesystemReadResult) *client.FilesystemPreview {
	t.Helper()
	if result.GetBefore() == nil {
		result.Before = testPreviewMetadata()
	}
	if result.GetAfter() == nil {
		result.After = testPreviewMetadata()
	}
	request := testPreviewRequest(result.GetRequestedLength())
	request.Offset = result.GetOffset()
	owner := testFilesystemPreview(t.Context(), t, &rangeScript{
		read: func(context.Context, *v1.FilesystemReadRequest) (*v1.FilesystemReadResult, error) {
			return result, nil
		},
	}, request)
	if err := owner.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	return owner
}

func testPreviewContent(t *testing.T, result *v1.FilesystemReadResult) *client.FilesystemPreviewContent {
	t.Helper()
	owner := testPendingPreview(t, result)
	content := owner.Take()
	if content == nil {
		t.Fatal("test preview did not transfer content")
	}
	t.Cleanup(content.Close)
	return content
}

func TestPreviewTransferAcceptsOnceAndRenderingKeepsOwnedResult(t *testing.T) {
	t.Parallel()
	model, api := selectionReadModel(t, true)
	model.Update(model.inspectSelection()())
	command := model.startPreview(0)
	if command == nil {
		t.Fatal("explicit preview did not schedule its SDK owner")
	}
	message, ok := command().(previewMsg)
	if !ok {
		t.Fatal("preview command returned a different message")
	}
	model.acceptPreview(&message)
	content := model.preview
	if content == nil || content.Result() != api.lastResult || model.readOwner != nil {
		t.Fatal("consumer did not take the pending result exactly once")
	}
	for range 3 {
		model.View()
		model.previewLines(40, 5)
		if model.preview != content || model.preview.Result() != api.lastResult {
			t.Fatal("rendering replaced or cloned the native preview result")
		}
	}
	model.acceptPreview(&message)
	if model.preview != content || model.previewErr != nil || len(content.Result().GetData()) == 0 {
		t.Fatal("duplicate completion replaced or wiped transferred content")
	}
	payload := content.Result().GetData()
	model.clearPreview()
	if content.Result() != nil || api.lastResult.GetData() != nil || !bytes.Equal(payload, make([]byte, len(payload))) {
		t.Fatal("clearing delivered preview did not close consumer-owned content")
	}
}

func TestSelectionRebindWipesUndeliveredResultBeforeNewPreview(t *testing.T) {
	t.Parallel()
	model, api := selectionReadModel(t, true)
	model.Update(model.inspectSelection()())
	first := model.startPreview(0)
	if first == nil {
		t.Fatal("first selection did not schedule preview")
	}
	oldMessage, ok := first().(previewMsg)
	if !ok {
		t.Fatal("first preview command returned a different message")
	}
	oldResult := api.lastResult
	oldPayload := oldResult.GetData()
	model.table.SetIndex(1, &model.rows)
	inspect := model.inspectSelection()
	if inspect == nil {
		t.Fatal("new selection did not inspect its own native target")
	}
	if oldResult.GetData() != nil || !bytes.Equal(oldPayload, make([]byte, len(oldPayload))) {
		t.Fatal("selection rebound while retaining its undelivered range")
	}
	model.Update(inspect())
	second := model.startPreview(0)
	if second == nil {
		t.Fatal("new selection did not schedule its own preview")
	}
	currentMessage, ok := second().(previewMsg)
	if !ok {
		t.Fatal("second preview command returned a different message")
	}
	model.acceptPreview(&oldMessage)
	if model.readOwner != currentMessage.owner || !model.previewBusy || model.preview != nil {
		t.Fatal("late completion escaped its old selection")
	}
	model.acceptPreview(&currentMessage)
	if model.preview == nil || model.preview.Result() != api.lastResult || api.reads != 2 {
		t.Fatal("new exact native selection did not receive its own result")
	}
	assertSelectedNativeTarget(t, api.lastRead.GetTarget())
}

func TestPaneUnbindWipesUndeliveredSDKPreview(t *testing.T) {
	t.Parallel()
	model, api := selectionReadModel(t, true)
	model.Update(model.inspectSelection()())
	command := model.startPreview(0)
	if command == nil {
		t.Fatal("selection did not schedule preview")
	}
	message, ok := command().(previewMsg)
	if !ok {
		t.Fatal("preview command returned a different message")
	}
	result := api.lastResult
	payload := result.GetData()
	if cleanup := model.Bind(nil); cleanup != nil {
		cleanup()
	}
	model.acceptPreview(&message)
	if model.preview != nil || result.GetData() != nil || !bytes.Equal(payload, make([]byte, len(payload))) {
		t.Fatal("unbound session accepted or retained late preview content")
	}
}

func TestSelectedPreviewSnapshotsRevisionAndExactNativeTargetBeforeCommand(t *testing.T) {
	t.Parallel()
	model, api := selectionReadModel(t, true)
	model.Update(model.inspectSelection()())
	command := model.startPreview(0)
	if command == nil {
		t.Fatal("selection did not schedule preview")
	}
	model.metadata.Metadata.Revision[0]++
	model.target.root.Reference.Generation = "presentation-mutated"
	model.selectedRow().native = "different-native-name"
	model.Update(command())
	if model.previewErr != nil || model.preview == nil || api.lastRead.GetExpectedRevision()[0] != 1 ||
		api.lastRead.GetTarget().GetRoot().GetGeneration() != "broker-session" ||
		string(api.lastRead.GetTarget().GetPath().GetComponents()[0]) != "first.txt" {
		t.Fatal("deferred command read a mutable presentation target or revision")
	}
}

func TestSelectedPreviewNegotiatedRangeAndOffsetBounds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		offset uint64
		bound  uint32
		want   uint32
	}{
		{name: "lower negotiated limit", bound: 7, want: 7},
		{name: "pane hard limit", bound: previewBytes * 2, want: previewBytes},
		{name: "last signed range", bound: 7, offset: math.MaxInt64 - 7, want: 7},
		{name: "zero negotiated limit"},
		{name: "signed range overflow", bound: 7, offset: math.MaxInt64 - 6},
		{name: "unsigned offset", bound: 7, offset: math.MaxUint64},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model, api := selectionReadModel(t, true)
			model.Update(model.inspectSelection()())
			model.readBound = test.bound
			command := model.startPreview(test.offset)
			if test.want == 0 {
				if command != nil || api.reads != 0 || model.readOwner != nil || model.status == "" {
					t.Fatal("invalid range created an SDK owner or native work")
				}
				return
			}
			if command == nil {
				t.Fatal("bounded native range was rejected")
			}
			model.Update(command())
			if model.preview == nil || model.previewErr != nil || api.reads != 1 ||
				api.lastRead.GetLength() != test.want || api.lastRead.GetOffset() != test.offset {
				t.Fatal("consumer lost the negotiated byte or signed native offset bound")
			}
		})
	}
}

func TestSelectedPreviewRefusesUnsupportedGrantAndNativePathBounds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		change func(*Model)
		name   string
		status string
	}{
		{
			name: "unsupported native read", status: "Read unsupported",
			change: func(model *Model) { model.target.root.ContentReadSupported = false },
		},
		{
			name: "component count", status: "Native path bound exceeded",
			change: func(model *Model) {
				model.target.components = make([]component, maxComponents)
				for index := range model.target.components {
					model.target.components[index].native = "x"
				}
			},
		},
		{
			name: "native path bytes", status: "Native path bound exceeded",
			change: func(model *Model) {
				model.target.components = []component{{native: strings.Repeat("x", maxNativePathBytes)}}
			},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			model, api := selectionReadModel(t, true)
			model.Update(model.inspectSelection()())
			test.change(model)
			if command := model.startPreview(0); command != nil || api.reads != 0 || model.readOwner != nil ||
				!strings.HasPrefix(model.status, test.status) {
				t.Fatal("unsupported selection created preview ownership or native work")
			}
		})
	}
}
