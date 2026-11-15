// Package files browses explicitly granted broker-native filesystem names.
package files

import (
	"context"
	"slices"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
	"github.com/omniviewdev/systems-broker/pkg/client"
)

const (
	pageEntries        = 128
	retainedPages      = 4
	retainedRows       = pageEntries * retainedPages
	retainedBytes      = 1 << 20
	historyTargets     = 64
	previewBytes       = 32 << 10
	maxComponents      = 64
	maxNativePathBytes = 16 << 10
	maxFilterBytes     = 128
	maxPaneWidth       = 512
	maxPaneHeight      = 96
	rowOverheadBytes   = 160
)

type filesystemAPI interface {
	client.FilesystemDirectoryClient
	client.FilesystemPreviewClient
	FilesystemRoots(context.Context) (*v1.FilesystemRootsResult, error)
	FilesystemStat(context.Context, *v1.FilesystemTarget) (*v1.FilesystemEntry, error)
}

// Native names stay opaque. Display strings never participate in SDK lookups.
type component struct {
	native  string
	display string
}

type location struct {
	root       *v1.FilesystemRoot
	components []component
}

func (target *location) wire() *v1.FilesystemTarget {
	parts := make([][]byte, len(target.components))
	for index := range target.components {
		parts[index] = []byte(target.components[index].native)
	}
	return &v1.FilesystemTarget{
		Root: copyRoot(target.root.GetReference()),
		Path: &v1.FilesystemPath{Encoding: target.root.GetNameEncoding(), Components: parts},
	}
}

func (target *location) clone() location {
	return location{root: target.root, components: slices.Clone(target.components)}
}

func (target *location) child(row *fileRow) (location, bool) {
	length := len(row.native)
	for index := range target.components {
		length += len(target.components[index].native)
	}
	if len(target.components) >= maxComponents || length > maxNativePathBytes {
		return location{}, false
	}
	child := target.clone()
	child.components = append(child.components, component{native: row.native, display: row.display})
	return child, true
}

func copyRoot(root *v1.FilesystemRootRef) *v1.FilesystemRootRef {
	return &v1.FilesystemRootRef{Id: root.GetId(), Generation: root.GetGeneration()}
}

type anchor struct {
	native  string
	ordinal uint64
}

// History deliberately cannot retain a cursor, page, entry metadata, or file payload.
type historyEntry struct {
	target    location
	selection anchor
}

type epoch struct {
	session   uint64
	view      uint64
	request   uint64
	source    uint64
	directory uint64
}

type rootsMsg struct {
	err    error
	result *v1.FilesystemRootsResult
	epoch  epoch
}

type pageData struct {
	entries    []*v1.FilesystemEntry
	total      int
	indexBytes int
	eof        bool
}

type pageMsg struct {
	err   error
	owner *cursorOwner
	page  pageData
	epoch epoch
}

type metadataMsg struct {
	err   error
	entry *v1.FilesystemEntry
	key   string
	epoch epoch
}

type previewMsg struct {
	err   error
	owner *client.FilesystemPreview
	key   string
	epoch epoch
}

type cleanupMsg struct {
	err     error
	session uint64
}

type observationMsg struct {
	err     error
	batch   *v1.Batch
	owner   *observationOwner
	session uint64
	epoch   uint64
}

type observationRefresh struct {
	owner      *observationOwner
	checkpoint client.FilesystemObservationCheckpoint
	valid      bool
}
