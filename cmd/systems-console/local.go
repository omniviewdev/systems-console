package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/omniviewdev/systems-broker/pkg/filesystem"
	"github.com/omniviewdev/systems-broker/pkg/packagecontrol"
)

func addPackageFlags(flags *flag.FlagSet, policy *packagecontrol.Policy) {
	flags.BoolVar(&policy.AllowCatalogue, "package-catalogue", false, "allow --local public catalogue refresh")
	flags.StringVar(&policy.OwnerSocket, "package-owner", "", "--local package owner socket (absolute POSIX path)")
	flags.BoolVar(&policy.AllowQueries, "package-queries", false, "allow --local native package queries (runs code)")
	flags.BoolVar(
		&policy.AllowUpgrades,
		"package-upgrades",
		false,
		"allow --local formula upgrades after explicit approval",
	)
}

func validateLocalAuthority(options *arguments) error {
	if !options.local &&
		(len(options.roots) != 0 || options.readContent || options.observeMetadata ||
			options.process || options.noFilesystem || options.observationGrants()) {
		return errors.New(
			"--root, --read-content, --observe-metadata, --process-control, --process-detail, " +
				"--process-inventory, --service-processes, --logs, --resource-groups, --device-details, " +
				"--drive-topology, --enclosure-queries, --collection-grants, and --no-filesystem require explicit --local",
		)
	}
	if options.enclosureQueries && !options.driveTopology {
		return errors.New("--enclosure-queries requires --drive-topology")
	}
	if !options.local && options.packageManagement != (packagecontrol.Policy{}) {
		return errors.New(
			"--package-catalogue, --package-owner, --package-queries, and --package-upgrades require explicit --local",
		)
	}
	if options.noFilesystem && (len(options.roots) != 0 || options.readContent || options.observeMetadata) {
		return errors.New("--no-filesystem cannot be combined with --root, --read-content, or --observe-metadata")
	}
	if options.observeMetadata && len(options.roots) == 0 {
		return errors.New("--observe-metadata requires explicit --root grants")
	}
	if options.local && options.connect != "" {
		return errors.New("choose --local or --connect, not both")
	}
	if err := packagecontrol.ValidatePolicy(options.packageManagement); err != nil {
		return fmt.Errorf("invalid package management authority: %w", err)
	}
	return nil
}

// observationGrants reports whether any read-only observation that needs its own
// broker launch grant was requested.
func (options *arguments) observationGrants() bool {
	return options.processDetail || options.processInventory || options.serviceProcesses || options.logs ||
		options.resourceGroups || options.deviceDetails || options.driveTopology || options.enclosureQueries ||
		options.collectionGrants != ""
}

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
