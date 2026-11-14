package sshconfig

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const initialGlobCapacity = 16

// includeMatches bounds intermediate and final glob expansions before allocating an unbounded result.
func includeMatches(ctx context.Context, pattern string, limit int) ([]string, error) {
	if !strings.ContainsAny(pattern, "*?[\\") {
		return []string{pattern}, nil
	}
	volume := filepath.VolumeName(pattern)
	root := volume + string(filepath.Separator)
	parts := strings.Split(strings.TrimPrefix(pattern, root), string(filepath.Separator))
	paths := []string{root}
	for index, part := range parts {
		if _, err := filepath.Match(part, ""); err != nil {
			return nil, fmt.Errorf("invalid Include glob: %w", err)
		}
		next := make([]string, 0, min(limit, initialGlobCapacity))
		for _, base := range paths {
			matches, err := directoryMatches(ctx, base, part, index+1 < len(parts), limit-len(next))
			if err != nil {
				return nil, err
			}
			next = append(next, matches...)
		}
		paths = next
	}
	sort.Strings(paths)
	return paths, nil
}

func directoryMatches(ctx context.Context, base, pattern string, directories bool, limit int) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("expand SSH Include: %w", err)
	}
	if !strings.ContainsAny(pattern, "*?[\\") {
		return literalIncludeMatch(base, pattern, directories, limit)
	}
	file, err := os.Open(base)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open Include directory %s: %w", base, err)
	}
	matches, readErr := scanDirectory(ctx, file, base, pattern, directories, limit)
	closeErr := file.Close()
	if scanErr := errors.Join(readErr, closeErr); scanErr != nil {
		return nil, scanErr
	}
	return matches, nil
}

func scanDirectory(
	ctx context.Context,
	file *os.File,
	base, pattern string,
	directories bool,
	limit int,
) ([]string, error) {
	matches := make([]string, 0, min(limit, initialGlobCapacity))
	const directoryBatch = 32
	for {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("expand SSH Include: %w", err)
		}
		entries, readErr := file.ReadDir(directoryBatch)
		for _, entry := range entries {
			path, err := matchingIncludeEntry(base, pattern, entry, directories)
			if err != nil {
				return nil, err
			}
			if path == "" {
				continue
			}
			if len(matches) == limit {
				return nil, fmt.Errorf("SSH Include expansion exceeds remaining %d file limit", limit)
			}
			matches = append(matches, path)
		}
		if errors.Is(readErr, io.EOF) {
			return matches, nil
		}
		if readErr != nil {
			return nil, fmt.Errorf("read Include directory %s: %w", base, readErr)
		}
	}
}

func matchingIncludeEntry(base, pattern string, entry os.DirEntry, directories bool) (string, error) {
	if strings.HasPrefix(entry.Name(), ".") && !strings.HasPrefix(pattern, ".") {
		return "", nil
	}
	matched, err := filepath.Match(pattern, entry.Name())
	if err != nil {
		return "", fmt.Errorf("invalid Include glob: %w", err)
	}
	if !matched {
		return "", nil
	}
	path := filepath.Join(base, entry.Name())
	if !directories {
		return path, nil
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("inspect Include directory %s: %w", path, err)
	}
	if !info.IsDir() {
		return "", nil
	}
	return path, nil
}

func literalIncludeMatch(base, pattern string, directories bool, limit int) ([]string, error) {
	path := filepath.Join(base, pattern)
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspect Include path %s: %w", path, err)
	}
	if directories && !info.IsDir() {
		return nil, nil
	}
	if limit == 0 {
		return nil, fmt.Errorf("SSH Include expansion exceeds remaining %d file limit", limit)
	}
	return []string{path}, nil
}
