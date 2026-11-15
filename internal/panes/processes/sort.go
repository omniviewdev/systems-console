package processes

import (
	"cmp"
	"math"
	"slices"
	"strings"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

// SortMetric selects an individual process value, never a subtree aggregate.
type SortMetric uint8

const (
	// SortPID orders native process IDs.
	SortPID SortMetric = iota
	// SortCPU orders supplied CPU cores; one logical core is 100% CPU.
	SortCPU
	// SortMemory orders optional native resident memory in bytes.
	SortMemory
	// SortName orders case-insensitive process names.
	SortName
)

// SortOrder controls process ordering and whether verified parent edges are shown.
// Its zero value preserves the native-identity/PID-ascending tree projection.
// Unknown resource values remain last in either direction. Equal values retain
// full native lifetime and record identity order, independently of direction.
type SortOrder struct {
	Metric     SortMetric
	Descending bool
	Flat       bool
}

type processSortKey struct {
	name        string
	cpu         float64
	memory      uint64
	pid         uint32
	cpuKnown    bool
	memoryKnown bool
}

func newProcessSortKey(process *v1.Process) processSortKey {
	cpu, known := processCPUCores(process)
	return processSortKey{
		name: strings.ToLower(process.GetName()), cpu: cpu, memory: process.GetRssBytes(),
		pid: process.GetRef().GetPid(), cpuKnown: known, memoryKnown: process.RssBytes != nil,
	}
}

func processCPUCores(process *v1.Process) (float64, bool) {
	if process == nil || process.CpuCores == nil {
		return 0, false
	}
	cores := process.GetCpuCores()
	percent := cores * percentPerCore
	return cores, !math.IsNaN(percent) && !math.IsInf(percent, 0) && percent >= 0
}

func (forest *Forest) compareNodes(leftIndex, rightIndex int, order SortOrder) int {
	left, right := &forest.nodes[leftIndex].sortKey, &forest.nodes[rightIndex].sortKey
	leftKnown, rightKnown := true, true
	var comparison int
	switch order.Metric {
	case SortPID:
		comparison = cmp.Compare(left.pid, right.pid)
	case SortCPU:
		leftKnown, rightKnown = left.cpuKnown, right.cpuKnown
		comparison = cmp.Compare(left.cpu, right.cpu)
	case SortMemory:
		leftKnown, rightKnown = left.memoryKnown, right.memoryKnown
		comparison = cmp.Compare(left.memory, right.memory)
	case SortName:
		comparison = strings.Compare(left.name, right.name)
	default:
		comparison = cmp.Compare(left.pid, right.pid)
	}
	if leftKnown != rightKnown {
		if leftKnown {
			return -1
		}
		return 1
	}
	if leftKnown && comparison != 0 {
		if order.Descending {
			return -comparison
		}
		return comparison
	}
	// BuildForest assigns indexes in full native lifetime/record identity order.
	return cmp.Compare(leftIndex, rightIndex)
}

func (forest *Forest) flatRows(query string, order SortOrder) []TreeRow {
	indexes := make([]int, 0, len(forest.nodes))
	for index := range forest.nodes {
		if query == "" || strings.Contains(forest.nodes[index].search, query) {
			indexes = append(indexes, index)
		}
	}
	slices.SortFunc(indexes, func(left, right int) int {
		return forest.compareNodes(left, right, order)
	})
	rows := make([]TreeRow, 0, len(indexes))
	for _, index := range indexes {
		row := forest.row(index, 0)
		row.Flat, row.HasChildren, row.ParentKey = true, false, ""
		rows = append(rows, row)
	}
	return rows
}

func (forest *Forest) treeOrder(order SortOrder) []treePosition {
	if order.Metric == SortPID && !order.Descending {
		return forest.order
	}
	// Sort only stack groups. The forest's adjacency and baseline traversal stay
	// immutable, and no comparison rebuilds ancestry or formats process values.
	positions := make([]treePosition, 0, len(forest.nodes))
	stack := make([]treePosition, 0, len(forest.nodes))
	for _, root := range forest.roots {
		stack = append(stack, treePosition{index: root})
	}
	compare := func(left, right treePosition) int {
		// Reverse each group because the stack visits its last entry first.
		return forest.compareNodes(right.index, left.index, order)
	}
	slices.SortFunc(stack, compare)
	for len(stack) != 0 {
		position := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		positions = append(positions, position)
		start := len(stack)
		for _, child := range forest.nodes[position.index].children {
			stack = append(stack, treePosition{index: child, depth: position.depth + 1})
		}
		slices.SortFunc(stack[start:], compare)
	}
	return positions
}
