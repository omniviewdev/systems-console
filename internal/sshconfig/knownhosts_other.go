//go:build !windows

package sshconfig

func globalKnownHostsDefaults() ([]string, error) {
	return []string{"/etc/ssh/ssh_known_hosts", "/etc/ssh/ssh_known_hosts2"}, nil
}
