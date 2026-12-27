package session_test

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/omniviewdev/systems-console/internal/config"
	"github.com/omniviewdev/systems-console/internal/session"
)

func kebab(name string) string {
	var out strings.Builder
	for index, character := range strings.TrimPrefix(name, "Allow") {
		if index > 0 && character >= 'A' && character <= 'Z' {
			out.WriteByte('-')
		}
		out.WriteRune(character)
	}
	return "allow-" + strings.ToLower(out.String())
}

func snake(name string) string {
	return strings.ReplaceAll(strings.TrimPrefix(kebab(name), "allow-"), "-", "_")
}

// grantServer sets one profile field: a boolean grant by its name, or a text field given as name=value.
func grantServer(t *testing.T, server *config.Server, profile string) {
	t.Helper()
	name, value, text := strings.Cut(profile, "=")
	for field := range reflect.TypeFor[config.Server]().Fields() {
		if field.Tag.Get("json") != name {
			continue
		}
		if text {
			reflect.ValueOf(server).Elem().FieldByName(field.Name).SetString(value)
		} else {
			reflect.ValueOf(server).Elem().FieldByName(field.Name).SetBool(true)
		}
		return
	}
	t.Fatalf("no profile field %q", profile)
}

const launchAttempts = 5

func localArguments(t *testing.T, profiles ...string) string {
	t.Helper()
	directory := t.TempDir()
	recorded := filepath.Join(directory, "argv")
	broker := filepath.Join(directory, "broker")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + recorded + "\n"
	if err := os.WriteFile(broker, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	server := config.Server{ID: "local", Name: "Local", Local: true, Broker: broker}
	for _, profile := range profiles {
		grantServer(t, &server, profile)
	}
	// A script written while another test forks can fail to start with "text file busy", because
	// the child inherits the still-open write descriptor. That is a test-harness race, so retry.
	for range launchAttempts {
		opened, _ := session.Open(t.Context(), &config.Settings{}, &server, nil) // the fake broker does not negotiate
		if opened != nil {
			_ = opened.Close()
		}
		if data, err := os.ReadFile(recorded); err == nil && len(data) > 0 {
			return string(data)
		}
	}
	t.Fatal("the recording broker was never launched")
	return ""
}

// requiredGrants holds the profile fields a grant needs and the broker permissions they name.
type requiredGrants struct{ profiles, brokers []string }

// withRequired returns a grant's own profile field and the one it requires, in launch order.
func withRequired(t *testing.T, grant *config.LaunchGrant) requiredGrants {
	t.Helper()
	own := requiredGrants{profiles: []string{grant.Profile}, brokers: []string{grant.Broker}}
	if grant.Requires == "" {
		return own
	}
	for _, other := range config.LaunchGrants() {
		if other.Profile == grant.Requires {
			return requiredGrants{
				profiles: append([]string{other.Profile}, own.profiles...),
				brokers:  append([]string{other.Broker}, own.brokers...),
			}
		}
	}
	t.Fatalf("%s requires the unknown grant %q", grant.Profile, grant.Requires)
	return requiredGrants{}
}

// A local launch must give the broker exactly the --allow-* arguments of the profile fields set:
// the grant's own, and the one it requires.
func TestLocalLaunchPassesEachGrantAsExactlyItsOwnArgument(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the recording broker is a POSIX script")
	}
	for _, grant := range config.LaunchGrants() {
		if grant.Flag == "" {
			continue
		}
		t.Run(grant.Profile, func(t *testing.T) {
			t.Parallel()
			required := withRequired(t, &grant)
			data := localArguments(t, required.profiles...)
			var allowed []string
			for argument := range strings.FieldsSeq(data) {
				if strings.HasPrefix(argument, "--allow-") {
					allowed = append(allowed, argument)
				}
			}
			want := make([]string, 0, len(required.brokers))
			for _, broker := range required.brokers {
				want = append(want, "--"+kebab(broker))
			}
			if !slices.Equal(allowed, want) {
				t.Fatalf("profile %s reached the broker as %v, want %v (argv %q)", grant.Profile, allowed, want, data)
			}
		})
	}
}

func remoteCommand(t *testing.T, profiles ...string) string {
	t.Helper()
	credentials := makeSSHCredentials(t, nil)
	fixture := startSSHFixture(t, credentials, false)
	server := fixtureServer(t, fixture, credentials)
	for _, profile := range profiles {
		grantServer(t, &server, profile)
	}
	directory := privateTempDir(t)
	writeRelease(t, directory, []byte("not executed by the capture fixture"))
	settings := config.Settings{ArtifactDir: directory}
	go func() {
		if opened, _ := session.Open(t.Context(), &settings, &server, nil); opened != nil {
			_ = opened.Close()
		}
	}()
	select {
	case command := <-fixture.commands:
		return strings.ReplaceAll(command, `'"'"'`, `'`) // undo the exec wrapper's shell quoting
	case <-time.After(transportTimeout(t)):
		t.Fatal("no launch command reached the SSH target")
	}
	return ""
}

func enabledVariables(command string) []string {
	assignment := regexp.MustCompile(`(?m)^([a-z_]+)='?true'?$`)
	var enabled []string
	for _, match := range assignment.FindAllStringSubmatch(command, -1) {
		if match[1] != "cache_enabled" {
			enabled = append(enabled, match[1])
		}
	}
	return enabled
}

// An SSH launch must set exactly one deployment variable, and the script must map that variable to
// exactly the flag of the same name.
func TestRemoteLaunchPassesEachGrantAsExactlyItsOwnArgument(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX bootstrap command capture")
	}
	for _, grant := range config.LaunchGrants() {
		t.Run(grant.Profile, func(t *testing.T) {
			t.Parallel()
			required := withRequired(t, &grant)
			command := remoteCommand(t, required.profiles...)
			want := make([]string, 0, len(required.brokers))
			for _, broker := range required.brokers {
				want = append(want, snake(broker))
			}
			if enabled := enabledVariables(command); !slices.Equal(slices.Sorted(slices.Values(enabled)),
				slices.Sorted(slices.Values(want))) {
				t.Fatalf(
					"profile %s enabled deployment variables %v, want %v",
					grant.Profile,
					enabledVariables(command),
					want,
				)
			}
			mapping := `if \[ "\$` + snake(
				grant.Broker,
			) + `" = true \]; then\n\s+set -- "\$@" --` + kebab(
				grant.Broker,
			) + `\n`
			if !regexp.MustCompile(mapping).MatchString(command) {
				t.Fatalf("launch script does not map %s to --%s", snake(grant.Broker), kebab(grant.Broker))
			}
		})
	}
}

// A console-only grant gates a console read; it must never reach the broker as a launch argument.
func TestConsoleOnlyGrantsAddNoBrokerArgument(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the recording broker is a POSIX script")
	}
	for _, grant := range config.ConsoleGrants() {
		t.Run(grant.Profile, func(t *testing.T) {
			t.Parallel()
			data := localArguments(t, grant.Profile)
			if strings.Contains(data, "--allow-") {
				t.Fatalf("console grant %s reached the broker: %q", grant.Profile, data)
			}
			remote := remoteCommand(t, grant.Profile)
			if enabled := enabledVariables(remote); len(enabled) != 0 {
				t.Fatalf("console grant %s enabled deployment variables %v", grant.Profile, enabled)
			}
		})
	}
}
