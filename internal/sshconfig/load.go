package sshconfig

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

type directive struct {
	key      string
	source   string
	args     []string
	children [][]directive
	line     int
}

type configuration struct {
	source string
	nodes  []directive
	hosts  []Host
}

type loader struct {
	seen        map[string]struct{}
	local       localIdentity
	includeBase string
	stack       []os.FileInfo
	hosts       []Host
	files       int
	bytes       int
}

func load(ctx context.Context, path string) (*configuration, localIdentity, error) {
	if err := ctx.Err(); err != nil {
		return nil, localIdentity{}, fmt.Errorf("read SSH configuration: %w", err)
	}
	local, err := selectedLocalIdentity()
	if err != nil {
		return nil, localIdentity{}, err
	}
	source, err := configPath(path, local)
	if err != nil {
		return nil, local, err
	}
	if _, err = os.Stat(source); err != nil {
		return nil, local, fmt.Errorf("read SSH configuration %s: %w", source, err)
	}
	reader := loader{
		seen: make(map[string]struct{}), local: local,
		includeBase: filepath.Join(local.home, ".ssh"),
	}
	if source == filepath.Join(string(filepath.Separator), "etc", "ssh", "ssh_config") {
		reader.includeBase = filepath.Dir(source)
	}
	nodes, err := reader.file(ctx, source, 0)
	tree := &configuration{source: source, nodes: nodes, hosts: reader.hosts}
	return tree, local, err
}

func (l *loader) file(ctx context.Context, path string, depth int) ([]directive, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read SSH configuration: %w", err)
	}
	if depth > maxDepth {
		return nil, fmt.Errorf("SSH Include depth exceeds %d at %s", maxDepth, path)
	}
	if l.files == maxFiles {
		return nil, fmt.Errorf("SSH configuration exceeds %d files at %s", maxFiles, path)
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, fmt.Errorf("read SSH configuration %s: %w", path, err)
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return nil, fmt.Errorf("inspect SSH configuration %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("SSH configuration %s is not a regular file", path)
	}
	for _, ancestor := range l.stack {
		if os.SameFile(ancestor, info) {
			return nil, fmt.Errorf("SSH Include cycle at %s", path)
		}
	}
	l.files++
	data, err := readConfigFile(canonical, maxBytes-l.bytes)
	if err != nil {
		return nil, fmt.Errorf("read SSH configuration %s: %w", path, err)
	}
	l.bytes += len(data)
	l.stack = append(l.stack, info)
	nodes, err := l.lines(ctx, path, data, depth)
	l.stack = l.stack[:len(l.stack)-1]
	return nodes, err
}

func readConfigFile(path string, remaining int) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, statErr := file.Stat()
	if statErr != nil || !info.Mode().IsRegular() {
		closeErr := file.Close()
		return nil, errors.Join(errors.New("configuration is not a readable regular file"), statErr, closeErr)
	}
	data, readErr := io.ReadAll(io.LimitReader(file, int64(remaining)+1))
	closeErr := file.Close()
	if readCloseErr := errors.Join(readErr, closeErr); readCloseErr != nil {
		return nil, readCloseErr
	}
	if len(data) > remaining {
		return nil, fmt.Errorf("SSH configuration exceeds %d total bytes", maxBytes)
	}
	return data, nil
}

const (
	initialDirectiveCapacity = 8
	initialIncludeCapacity   = 4
	scannerLineEndingBytes   = 2
)

func (l *loader) lines(ctx context.Context, path string, data []byte, depth int) ([]directive, error) {
	nodes := make([]directive, 0, initialDirectiveCapacity)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, min(scannerBuffer, len(data)+1)), maxLineBytes+scannerLineEndingBytes)
	line := 0
	for scanner.Scan() {
		line++
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("read SSH configuration: %w", err)
		}
		parsed, err := lexLine(scanner.Text())
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		if parsed.key == "" {
			continue
		}
		node := directive{key: parsed.key, args: parsed.args, source: path, line: line}
		if parsed.key == hostKeyword {
			if aliasErr := l.aliases(&node); aliasErr != nil {
				return nil, aliasErr
			}
		}
		if parsed.key == "include" {
			node.children, err = l.includes(ctx, &node, depth)
			if err != nil {
				return nil, err
			}
		}
		nodes = append(nodes, node)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("%s:%d: line exceeds %d bytes or cannot be read: %w",
			path, line+1, maxLineBytes, err)
	}
	return nodes, nil
}

func (l *loader) aliases(node *directive) error {
	for _, pattern := range node.args {
		if pattern == "" || pattern == "!" || strings.ContainsFunc(pattern, unicode.IsSpace) {
			return fmt.Errorf("%s:%d: invalid Host pattern", node.source, node.line)
		}
		if !literalAlias(pattern) || !matchesPatterns(node.args, pattern, false) {
			continue
		}
		if err := validAlias(pattern); err != nil {
			return fmt.Errorf("%s:%d: invalid Host alias: %w", node.source, node.line, err)
		}
		if _, exists := l.seen[pattern]; exists {
			continue
		}
		if len(l.hosts) == maxAliases {
			return fmt.Errorf("SSH configuration exceeds %d aliases", maxAliases)
		}
		l.seen[pattern] = struct{}{}
		l.hosts = append(l.hosts, Host{Alias: pattern, Source: node.source, Line: node.line})
	}
	return nil
}

func (l *loader) includes(ctx context.Context, node *directive, depth int) ([][]directive, error) {
	children := make([][]directive, 0, initialIncludeCapacity)
	for _, argument := range node.args {
		pattern, err := expandInclude(argument, l.local)
		if err != nil {
			return nil, incompatible(node, err.Error())
		}
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(l.includeBase, pattern)
		}
		matches, err := includeMatches(ctx, pattern, maxFiles-l.files)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: Include: %w", node.source, node.line, err)
		}
		for _, match := range matches {
			included, includeErr := l.file(ctx, match, depth+1)
			if includeErr != nil {
				return nil, fmt.Errorf("%s:%d: Include: %w", node.source, node.line, includeErr)
			}
			children = append(children, included)
		}
	}
	return children, nil
}
