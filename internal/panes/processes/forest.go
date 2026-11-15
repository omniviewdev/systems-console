// Package processes presents native, lifetime-qualified process observations.
package processes

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	v1 "github.com/omniviewdev/systems-broker/api/v1"
)

// TreeRow is a read-only process projection. Record belongs to the forest's input snapshot.
// Depth describes verified parent edges, never a relationship inferred from a PID.
// Flat rows omit parent edges, indentation, ancestor context, and fold affordances.
type TreeRow struct {
	Record      *v1.Record
	Key         string
	ParentKey   string
	Depth       int
	Flat        bool
	HasChildren bool
	Orphan      bool
	Cycle       bool
	Context     bool
	Qualified   bool
}

type forestNode struct {
	record   *v1.Record
	key      string
	refKey   string
	search   string
	children []int
	sortKey  processSortKey
	parent   int
	orphan   bool
	cycle    bool
}

type treePosition struct {
	index int
	depth int
}

type forestMatches struct {
	included []bool
	matched  []bool
}

// Forest owns explicit adjacency and a deterministic, cycle-free traversal.
// Input records must remain immutable until the forest is discarded.
type Forest struct {
	byKey       map[string]int
	nodes       []forestNode
	order       []treePosition
	roots       []int
	ignored     int
	orphans     int
	cycles      int
	unqualified int
}

// BuildForest builds the whole committed process view, including unverified roots.
// Missing or ambiguous parent lifetimes remain roots. Each cycle loses the edge
// from its first process in native identity order; every cycle member is marked.
func BuildForest(records []*v1.Record) *Forest {
	ordered := make([]*v1.Record, 0, len(records))
	for _, record := range records {
		if record.GetProcess() != nil && record.GetId() != "" {
			ordered = append(ordered, record)
		}
	}
	slices.SortFunc(ordered, compareRecords)
	forest := &Forest{
		nodes:   make([]forestNode, len(ordered)),
		byKey:   make(map[string]int, len(ordered)),
		ignored: len(records) - len(ordered),
	}
	references := forest.indexRecords(ordered)
	forest.linkParents(references)
	forest.cutCycles()
	forest.buildOrder()
	return forest
}

// Len returns all process lifetimes, including collapsed and filtered processes.
func (forest *Forest) Len() int { return len(forest.nodes) }

// Rows returns an unformatted projection in the requested order. Tree search
// keeps verified ancestry and temporarily reveals collapsed matching paths.
// Flat search includes matches only and ignores collapse state.
// Collapse keys qualify both the broker record ID and the full process lifetime.
func (forest *Forest) Rows(query string, collapsed map[string]bool, order SortOrder) []TreeRow {
	query = strings.ToLower(strings.TrimSpace(query))
	if order.Flat {
		return forest.flatRows(query, order)
	}
	matches := forest.matches(query)
	rows := make([]TreeRow, 0, len(forest.nodes))
	hiddenBelow := -1
	for _, position := range forest.treeOrder(order) {
		node := &forest.nodes[position.index]
		if query != "" && !matches.included[position.index] {
			continue
		}
		if hiddenBelow >= 0 && position.depth > hiddenBelow {
			continue
		}
		hiddenBelow = -1
		row := forest.row(position.index, position.depth)
		row.Context = query != "" && !matches.matched[position.index]
		rows = append(rows, row)
		if query == "" && collapsed[node.key] {
			hiddenBelow = position.depth
		}
	}
	return rows
}

func compareRecords(left, right *v1.Record) int {
	first, second := left.GetProcess().GetRef(), right.GetProcess().GetRef()
	if order := strings.Compare(first.GetHostId(), second.GetHostId()); order != 0 {
		return order
	}
	if order := strings.Compare(first.GetBootId(), second.GetBootId()); order != 0 {
		return order
	}
	if order := strings.Compare(first.GetNamespace(), second.GetNamespace()); order != 0 {
		return order
	}
	if order := cmp.Compare(first.GetPid(), second.GetPid()); order != 0 {
		return order
	}
	if order := cmp.Compare(first.GetStartToken(), second.GetStartToken()); order != 0 {
		return order
	}
	return strings.Compare(left.GetId(), right.GetId())
}

func referenceKey(reference *v1.ProcessRef) string {
	if reference.GetHostId() == "" || reference.GetBootId() == "" || reference.GetNamespace() == "" ||
		reference.GetPid() == 0 {
		return ""
	}
	var key strings.Builder
	for _, part := range [...]string{reference.GetHostId(), reference.GetBootId(), reference.GetNamespace()} {
		key.WriteString(strconv.Itoa(len(part)))
		key.WriteByte(':')
		key.WriteString(part)
	}
	key.WriteByte('/')
	key.WriteString(strconv.FormatUint(uint64(reference.GetPid()), 10))
	key.WriteByte('/')
	key.WriteString(strconv.FormatUint(reference.GetStartToken(), 10))
	return key.String()
}

func (forest *Forest) indexRecords(records []*v1.Record) map[string]int {
	references := make(map[string]int, len(records))
	for index, record := range records {
		process := record.GetProcess()
		refKey := referenceKey(process.GetRef())
		key := refKey + "/record:" + strconv.Itoa(len(record.GetId())) + ":" + record.GetId()
		forest.nodes[index] = forestNode{
			record: record, key: key, refKey: refKey, parent: -1, sortKey: newProcessSortKey(process),
			search: strings.ToLower(process.GetName() + "\x00" + process.GetUserId() + "\x00" +
				process.GetState() + "\x00" + strconv.FormatUint(uint64(process.GetRef().GetPid()), 10)),
		}
		forest.byKey[key] = index
		if refKey == "" {
			forest.unqualified++
			continue
		}
		if _, duplicate := references[refKey]; duplicate {
			references[refKey] = -1
		} else {
			references[refKey] = index
		}
	}
	return references
}

func (forest *Forest) linkParents(references map[string]int) {
	for index := range forest.nodes {
		node := &forest.nodes[index]
		process := node.record.GetProcess()
		parentKey := referenceKey(process.GetParent())
		parent, exists := references[parentKey]
		if node.refKey != "" && parentKey != "" && exists && parent >= 0 {
			node.parent = parent
			continue
		}
		if process.GetParent() != nil || process.GetParentPid() != 0 {
			node.orphan = true
			forest.orphans++
		}
	}
}

func (forest *Forest) cutCycles() {
	states := make([]uint8, len(forest.nodes))
	positions := make([]int, len(forest.nodes))
	path := make([]int, 0, len(forest.nodes))
	for start := range forest.nodes {
		if states[start] != 0 {
			continue
		}
		path = path[:0]
		current := start
		for current >= 0 && states[current] == 0 {
			states[current] = 1
			positions[current] = len(path)
			path = append(path, current)
			current = forest.nodes[current].parent
		}
		if current >= 0 && states[current] == 1 {
			forest.cutCycle(path[positions[current]:])
		}
		for _, index := range path {
			states[index] = 2
		}
	}
}

func (forest *Forest) cutCycle(members []int) {
	root := members[0]
	for _, index := range members {
		root = min(root, index)
		forest.nodes[index].cycle = true
	}
	forest.nodes[root].parent = -1
	forest.cycles++
}

func (forest *Forest) buildOrder() {
	roots := make([]int, 0, len(forest.nodes))
	for index := range forest.nodes {
		parent := forest.nodes[index].parent
		if parent < 0 {
			roots = append(roots, index)
		} else {
			forest.nodes[parent].children = append(forest.nodes[parent].children, index)
		}
	}
	forest.roots = roots
	stack := make([]treePosition, 0, len(roots))
	for _, root := range slices.Backward(roots) {
		stack = append(stack, treePosition{index: root})
	}
	forest.order = make([]treePosition, 0, len(forest.nodes))
	for len(stack) != 0 {
		position := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		forest.order = append(forest.order, position)
		children := forest.nodes[position.index].children
		for _, child := range slices.Backward(children) {
			stack = append(stack, treePosition{index: child, depth: position.depth + 1})
		}
	}
}

func (forest *Forest) matches(query string) forestMatches {
	if query == "" {
		return forestMatches{}
	}
	matches := forestMatches{
		included: make([]bool, len(forest.nodes)),
		matched:  make([]bool, len(forest.nodes)),
	}
	for index := range forest.nodes {
		if !strings.Contains(forest.nodes[index].search, query) {
			continue
		}
		matches.matched[index] = true
		for parent := index; parent >= 0 && !matches.included[parent]; parent = forest.nodes[parent].parent {
			matches.included[parent] = true
		}
	}
	return matches
}

func (forest *Forest) row(index, depth int) TreeRow {
	node := &forest.nodes[index]
	row := TreeRow{
		Record: node.record, Key: node.key, Depth: depth, HasChildren: len(node.children) != 0,
		Orphan: node.orphan, Cycle: node.cycle, Qualified: node.refKey != "",
	}
	if node.parent >= 0 {
		row.ParentKey = forest.nodes[node.parent].key
	}
	return row
}

func (forest *Forest) parentKey(key string) string {
	if index, exists := forest.byKey[key]; exists && forest.nodes[index].parent >= 0 {
		return forest.nodes[forest.nodes[index].parent].key
	}
	return ""
}
