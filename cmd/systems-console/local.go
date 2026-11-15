package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/omniviewdev/systems-broker/pkg/filesystem"
)

func localRoots(options *arguments) (rootFlags, error) {
	if options.noFilesystem {
		return nil, nil
	}
	if len(options.roots) != 0 {
		for index := range options.roots {
			options.roots[index].ReadContent = options.readContent
			options.roots[index].ObserveMetadata = options.observeMetadata
		}
		return options.roots, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find local home directory: %w", err)
	}
	working, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("find local working directory: %w", err)
	}
	return defaultLocalRoots(home, working)
}

func defaultLocalRoots(home, working string) (rootFlags, error) {
	home, err := filepath.Abs(home)
	if err != nil {
		return nil, fmt.Errorf("resolve local home directory: %w", err)
	}
	working, err = filepath.Abs(working)
	if err != nil {
		return nil, fmt.Errorf("resolve local working directory: %w", err)
	}
	const maximumDefaultRoots = 2
	roots := make(rootFlags, 1, maximumDefaultRoots)
	roots[0] = filesystem.RootGrant{ID: "home", Path: home, ReadContent: true}
	relative, err := filepath.Rel(home, working)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		roots = append(roots, filesystem.RootGrant{ID: "working-directory", Path: working, ReadContent: true})
	}
	return roots, nil
}
