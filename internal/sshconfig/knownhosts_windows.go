package sshconfig

import (
	"errors"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func globalKnownHostsDefaults() ([]string, error) {
	programData, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(programData) {
		return nil, errors.New("native ProgramData directory is not absolute")
	}
	return []string{
		filepath.Join(programData, "ssh", "ssh_known_hosts"),
		filepath.Join(programData, "ssh", "ssh_known_hosts2"),
	}, nil
}
