package sshconfig_test

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-console/internal/sshconfig"
)

func TestIncludeCycles(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	first := filepath.Join(directory, "first")
	second := filepath.Join(directory, "second")
	writeConfig(t, first, fmt.Sprintf("Host target\nInclude %q\n", second))
	writeConfig(t, second, fmt.Sprintf("Include %q\n", first))
	if _, err := sshconfig.Discover(t.Context(), first); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("include cycle = %v", err)
	}
}

func TestIncludeDepth(t *testing.T) {
	t.Parallel()
	for _, depth := range []int{8, 9} {
		t.Run(strconv.Itoa(depth), func(t *testing.T) {
			t.Parallel()
			directory := t.TempDir()
			for index := range depth {
				writeConfig(t, filepath.Join(directory, strconv.Itoa(index)),
					fmt.Sprintf("Include %q\n", filepath.Join(directory, strconv.Itoa(index+1))))
			}
			writeConfig(t, filepath.Join(directory, strconv.Itoa(depth)), "Host target\n")
			_, err := sshconfig.Discover(t.Context(), filepath.Join(directory, "0"))
			if depth == 8 && err != nil {
				t.Fatalf("supported depth failed: %v", err)
			}
			if depth == 9 && (err == nil || !strings.Contains(err.Error(), "depth")) {
				t.Fatalf("excessive depth = %v", err)
			}
		})
	}
}

func TestIncludeFileCount(t *testing.T) {
	t.Parallel()
	for _, count := range []int{127, 128} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			t.Parallel()
			directory := t.TempDir()
			path := filepath.Join(directory, "config")
			for index := range count {
				writeConfig(t, filepath.Join(directory, "parts", fmt.Sprintf("%03d.conf", index)), "# included\n")
			}
			writeConfig(t, path, fmt.Sprintf("Host target\n Include %q\n", filepath.Join(directory, "parts", "*.conf")))
			_, err := sshconfig.Discover(t.Context(), path)
			if count == 127 && err != nil {
				t.Fatalf("128 total files must work: %v", err)
			}
			if count == 128 && (err == nil || !strings.Contains(err.Error(), "file limit")) {
				t.Fatalf("excessive files = %v", err)
			}
		})
	}
}

func TestAggregateByteBound(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	first, second := filepath.Join(directory, "first"), filepath.Join(directory, "second")
	comment := "#" + strings.Repeat("a", 1022) + "\n"
	megabyte := strings.Repeat(comment, 1024)
	writeConfig(t, first, megabyte)
	writeConfig(t, second, megabyte)
	path := filepath.Join(directory, "config")
	writeConfig(t, path, fmt.Sprintf("Host target\n Include %q %q\n", first, second))
	if _, err := sshconfig.Discover(t.Context(), path); err == nil || !strings.Contains(err.Error(), "total bytes") {
		t.Fatalf("aggregate bytes = %v", err)
	}
}

func TestAliasCountBound(t *testing.T) {
	t.Parallel()
	for _, count := range []int{256, 257} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			t.Parallel()
			var content strings.Builder
			for index := range count {
				fmt.Fprintf(&content, "Host server-%d\n", index)
			}
			path := filepath.Join(t.TempDir(), "config")
			writeConfig(t, path, content.String())
			hosts, err := sshconfig.Discover(t.Context(), path)
			if count == 256 && (err != nil || len(hosts) != count) {
				t.Fatalf("256 aliases = %d, %v", len(hosts), err)
			}
			if count == 257 && (err == nil || !strings.Contains(err.Error(), "256 aliases")) {
				t.Fatalf("excessive aliases = %v", err)
			}
		})
	}
}

func TestLineAndTokenBounds(t *testing.T) {
	t.Parallel()
	for _, example := range []struct {
		name string
		text string
		want string
	}{
		{"line", "#" + strings.Repeat("a", 16*1024) + "\n", "line exceeds"},
		{"token", "Host target\n IdentityFile " + strings.Repeat("a", 4097) + "\n", "token exceeds"},
		{"token-count", "Host " + strings.Repeat("target ", 129) + "\n", "128 tokens"},
	} {
		t.Run(example.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "config")
			writeConfig(t, path, example.text)
			if _, err := sshconfig.Discover(
				t.Context(),
				path,
			); err == nil ||
				!strings.Contains(err.Error(), example.want) {
				t.Fatalf("%s bound = %v", example.name, err)
			}
		})
	}
}

func TestRelativeIncludeUsesOpenSSHUserBase(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	included := filepath.Join(directory, "elsewhere", "host.conf")
	writeConfig(t, included, "Host imported\n HostName imported.example\n")
	relative, err := filepath.Rel(filepath.Join(localUser(t).HomeDir, ".ssh"), included)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "custom", "config")
	writeConfig(t, path, fmt.Sprintf("Include %q\n", relative))
	server, err := sshconfig.Resolve(t.Context(), path, "imported")
	if err != nil || server.Source != included || server.SourceLine != 1 {
		t.Fatalf("relative user Include = %+v, %v", server, err)
	}
}

func TestUnmatchedIncludeGlob(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config")
	writeConfig(
		t,
		path,
		fmt.Sprintf("Include %q\nHost target\n", filepath.Join(filepath.Dir(path), "missing", "*.conf")),
	)
	hosts, err := sshconfig.Discover(t.Context(), path)
	if err != nil || len(hosts) != 1 {
		t.Fatalf("optional unmatched glob = %+v, %v", hosts, err)
	}
}
