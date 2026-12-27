package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/omniviewdev/systems-broker/pkg/bootstrap"
	"github.com/omniviewdev/systems-broker/pkg/client"

	"github.com/omniviewdev/systems-console/internal/config"
)

// ignoredGrants lists broker launch permissions the console deliberately never grants.
func ignoredGrants() map[string]string {
	return map[string]string{
		"AllowProcessIcons": "the console draws no process icons; granting it would transfer image data nothing displays",
	}
}

// policyFields lists every launch-authority field: boolean Allow... permissions and the structured
// grants, roots and policies that carry authority.
func policyFields() map[string]bool {
	return map[string]bool{"FilesystemRoots": true, "ServiceGrants": true, "PackageManagement": true}
}

func authorityFields(value any) []string {
	var names []string
	for field := range reflect.TypeOf(value).Fields() {
		structured := policyFields()[field.Name]
		if strings.HasPrefix(field.Name, "Allow") || structured ||
			strings.HasSuffix(field.Name, "Grants") || strings.HasSuffix(field.Name, "Roots") ||
			strings.HasSuffix(field.Name, "Policy") {
			names = append(names, field.Name)
		}
	}
	return names
}

func allowFields(t *testing.T, value any) []string {
	t.Helper()
	return authorityFields(value)
}

func jsonField(t *testing.T, tag string) (reflect.StructField, bool) {
	t.Helper()
	for field := range reflect.TypeFor[config.Server]().Fields() {
		if field.Tag.Get("json") == tag {
			return field, true
		}
	}
	return reflect.StructField{}, false
}

// TestEveryBrokerLaunchPermissionHasAGrantOrAReasonToIgnoreIt fails when the pinned SDK gains an
// Allow... option the console neither maps to a profile field and flag nor explains.
func TestEveryBrokerLaunchPermissionHasAGrantOrAReasonToIgnoreIt(t *testing.T) {
	t.Parallel()
	grants, ignored := config.LaunchGrants(), ignoredGrants()
	byBroker := make(map[string]config.LaunchGrant, len(grants))
	for _, grant := range grants {
		byBroker[grant.Broker] = grant
	}
	remote, local := allowFields(t, bootstrap.Options{}), allowFields(t, client.LocalOptions{})
	for _, name := range allowFields(t, bootstrap.ExecOptions{}) {
		if !slices.Contains(remote, name) {
			remote = append(remote, name)
		}
	}
	for _, name := range remote {
		if policyFields()[name] {
			continue
		}
		_, granted := byBroker[name]
		reason, skipped := ignored[name]
		switch {
		case granted && skipped:
			t.Errorf("%s is both granted and ignored", name)
		case !granted && !skipped:
			t.Errorf("%s has no console grant and no ignore-list reason", name)
		case skipped && reason == "":
			t.Errorf("%s is ignored without a reason", name)
		}
	}
	for _, grant := range grants {
		if !slices.Contains(remote, grant.Broker) {
			t.Errorf("grant %s names no bootstrap.Options field", grant.Broker)
		}
		if got := slices.Contains(local, grant.Broker); got != (grant.Flag != "") {
			t.Errorf("%s: local launcher support is %v but the flag is %q", grant.Broker, got, grant.Flag)
		}
	}
}

type grantCase struct{ name, profile, flag string }

func allGrantCases() []grantCase {
	cases := make([]grantCase, 0, len(config.LaunchGrants())+len(config.ConsoleGrants()))
	for _, grant := range config.LaunchGrants() {
		cases = append(cases, grantCase{grant.Broker, grant.Profile, grant.Flag})
	}
	for _, grant := range config.ConsoleGrants() {
		cases = append(cases, grantCase{"console:" + grant.Profile, grant.Profile, grant.Flag})
	}
	return cases
}

// TestGrantsAreOffByDefaultAndSetOnlyByTheirOwnFlag checks the profile field and flag of each grant,
// broker launch permissions and console-only grants alike.
func TestGrantsAreOffByDefaultAndSetOnlyByTheirOwnFlag(t *testing.T) {
	t.Parallel()
	cases := allGrantCases()
	for _, grant := range cases {
		field, found := jsonField(t, grant.profile)
		if !found || field.Type.Kind() != reflect.Bool {
			t.Errorf("%s: profile field %q is missing or not a boolean", grant.name, grant.profile)
			continue
		}
		var zero config.Server
		if reflect.ValueOf(zero).FieldByName(field.Name).Bool() {
			t.Errorf("%s: default profile grants it", grant.name)
		}
		if grant.flag == "" {
			continue
		}
		options, err := parseArguments([]string{"--local", "--" + grant.flag})
		if err != nil {
			t.Errorf("%s: flag --%s rejected: %v", grant.name, grant.flag, err)
			continue
		}
		server, err := localServer(options)
		if err != nil {
			t.Fatalf("%s: local server: %v", grant.name, err)
		}
		value := reflect.ValueOf(*server)
		for _, other := range cases {
			otherField, _ := jsonField(t, other.profile)
			if got := value.FieldByName(otherField.Name).Bool(); got != (other.name == grant.name) {
				t.Errorf("--%s sets %s to %v", grant.flag, other.profile, got)
			}
		}
	}
}
