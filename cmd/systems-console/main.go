// Command systems-console explores native local or SSH broker observations.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-broker/pkg/filesystem"
	"github.com/omniviewdev/systems-broker/pkg/packagecontrol"

	"github.com/omniviewdev/systems-console/internal/app"
	"github.com/omniviewdev/systems-console/internal/config"
)

type rootFlags []filesystem.RootGrant

func (roots *rootFlags) String() string { return "ID=PATH" }

func (roots *rootFlags) Set(value string) error {
	id, path, found := strings.Cut(value, "=")
	if !found {
		return errors.New("root must use ID=PATH")
	}
	candidate := append(*roots, filesystem.RootGrant{ID: id, Path: path})
	if err := filesystem.ValidateGrants(candidate); err != nil {
		return fmt.Errorf("root grant: %w", err)
	}
	*roots = candidate
	return nil
}

type arguments struct {
	configPath        string
	sshConfig         string
	artifacts         string
	manifest          string
	broker            string
	connect           string
	collectionGrants  string
	roots             rootFlags
	packageManagement packagecontrol.Policy
	local             bool
	noFilesystem      bool
	readContent       bool
	observeMetadata   bool
	process           bool
	processDetail     bool
	processInventory  bool
	serviceProcesses  bool
	logs              bool
	resourceGroups    bool
	deviceDetails     bool
	driveTopology     bool
	enclosureQueries  bool
	noMouse           bool
	version           bool
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "systems-console: %q\n", err.Error())
		os.Exit(1)
	}
}

func parseArguments(args []string) (*arguments, error) {
	directory, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("find user configuration directory: %w", err)
	}
	options := &arguments{}
	flags := flag.NewFlagSet("systems-console", flag.ContinueOnError)
	flags.StringVar(
		&options.configPath,
		"config",
		filepath.Join(directory, "systems-console", "config.json"),
		"private profile JSON path",
	)
	flags.StringVar(&options.sshConfig, "ssh-config", "", "OpenSSH configuration path (safe supported subset)")
	flags.StringVar(&options.artifacts, "artifacts", "", "trusted local broker artifact directory")
	flags.StringVar(&options.manifest, "manifest", "", "trusted local broker manifest path")
	flags.StringVar(&options.broker, "broker", "", "explicit native local broker executable")
	flags.StringVar(&options.connect, "connect", "", "connect to a saved profile ID/name or literal SSH alias")
	flags.BoolVar(&options.local, "local", false, "explicitly connect to a local broker")
	flags.BoolVar(&options.noFilesystem, "no-filesystem", false, "disable default --local filesystem browsing")
	flags.Var(&options.roots, "root", "explicit --local filesystem grant, repeat ID=PATH")
	flags.BoolVar(
		&options.readContent,
		"read-content",
		false,
		"allow bounded content reads within explicit --local roots",
	)
	flags.BoolVar(
		&options.observeMetadata,
		"observe-metadata",
		false,
		"allow metadata observation within explicit --local roots",
	)
	flags.BoolVar(&options.process, "process-control", false, "allow lifetime-qualified --local process actions")
	flags.BoolVar(&options.processDetail, "process-detail", false,
		"allow --local reads of one verified process lifetime's detail (executable, memory, cgroup limits)")
	flags.BoolVar(&options.processInventory, "process-inventory", false,
		"allow --local open files, connections and threads for one verified process lifetime")
	flags.BoolVar(&options.serviceProcesses, "service-processes", false,
		"allow --local process membership for one selected native service")
	flags.BoolVar(&options.logs, "logs", false,
		"allow --local native log discovery, history and live messages (messages may contain secrets)")
	flags.BoolVar(&options.resourceGroups, "resource-groups", false,
		"allow --local reads of Linux cgroup v2 resource groups below a root you choose")
	flags.BoolVar(&options.deviceDetails, "device-details", false,
		"allow --local disk location and medium, verified mount points and interface kind")
	flags.BoolVar(&options.driveTopology, "drive-topology", false,
		"allow --local physical drives (serial numbers, WWNs), enclosures and slots from sysfs; no device commands")
	flags.BoolVar(&options.enclosureQueries, "enclosure-queries", false,
		"allow --local read-only SES commands to enclosure processors (needs --drive-topology; "+
			"some enclosures are reported to reset on them)")
	flags.StringVar(&options.collectionGrants, "collection-grants", "",
		"allow --local collection policies to read the sources this grants file lists (broker format)")
	addPackageFlags(flags, &options.packageManagement)
	flags.BoolVar(&options.noMouse, "no-mouse", false, "disable terminal mouse reporting")
	flags.BoolVar(&options.version, "version", false, "print build information without starting a terminal")
	if parseErr := flags.Parse(args); parseErr != nil {
		return nil, parseErr
	}
	if flags.NArg() != 0 {
		return nil, errors.New("unexpected positional arguments; use --connect or --local")
	}
	if authorityErr := validateLocalAuthority(options); authorityErr != nil {
		return nil, authorityErr
	}
	return options, nil
}

func run(args []string) error {
	options, err := parseArguments(args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	if options.version {
		info, ok := debug.ReadBuildInfo()
		if !ok {
			return errors.New("build information unavailable")
		}
		fmt.Fprintln(os.Stdout, "systems-console", info.Main.Version, info.GoVersion)
		return nil
	}
	settings, err := config.Load(options.configPath)
	if err != nil {
		return fmt.Errorf("load profiles: %w", err)
	}
	applyOptions(&settings, options)
	var local *config.Server
	if options.local {
		local, err = localServer(options)
		if err != nil {
			return fmt.Errorf("configure local browsing: %w", err)
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	model := app.New(
		&app.Options{
			Context:    ctx,
			Settings:   &settings,
			ConfigPath: options.configPath,
			Connect:    options.connect,
			Local:      local,
		},
	)
	_, runErr := tea.NewProgram(model, tea.WithContext(ctx)).Run()
	return errors.Join(runErr, model.Close())
}

func applyOptions(settings *config.Settings, options *arguments) {
	if options.sshConfig != "" {
		settings.SSHConfig = options.sshConfig
	}
	if options.artifacts != "" {
		settings.ArtifactDir = options.artifacts
	}
	if options.manifest != "" {
		settings.Manifest = options.manifest
	}
	if options.broker != "" {
		settings.LocalBroker = options.broker
	}
	if options.noMouse {
		settings.Mouse = false
	}
}

func localServer(options *arguments) (*config.Server, error) {
	roots, err := localRoots(options)
	if err != nil {
		return nil, err
	}
	grantsPath := options.collectionGrants
	if grantsPath != "" {
		if grantsPath, err = filepath.Abs(grantsPath); err != nil {
			return nil, fmt.Errorf("resolve --collection-grants: %w", err)
		}
	}
	return &config.Server{
		ID:                "command-line-local",
		Name:              "Local host",
		Local:             true,
		Broker:            options.broker,
		FilesystemRoots:   roots,
		ProcessControl:    options.process,
		ProcessDetail:     options.processDetail,
		ProcessInventory:  options.processInventory,
		ServiceProcesses:  options.serviceProcesses,
		Logs:              options.logs,
		ResourceGroups:    options.resourceGroups,
		DeviceDetails:     options.deviceDetails,
		DriveTopology:     options.driveTopology,
		EnclosureQueries:  options.enclosureQueries,
		CollectionGrants:  grantsPath,
		PackageManagement: options.packageManagement,
	}, nil
}
