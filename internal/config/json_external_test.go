package config_test

import (
	"strings"
	"testing"

	"github.com/omniviewdev/systems-console/internal/config"
)

func TestLoadRejectsDuplicateMembersBeforeAuthorityCanBeRetained(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		doc  string
	}{
		{
			name: "reviewed array reuse attack",
			doc:  `{"version":1,"servers":[{"id":"a","name":"A","local":true,"process_control":true}],"servers":[{"id":"b","name":"B","host":"example","port":22}]}`,
		},
		{
			name: "escaped duplicate member",
			doc:  `{"version":1,"servers":[{"id":"a","name":"A","local":true,"process_control":true}],"ser\u0076ers":[{"id":"b","name":"B","host":"example","port":22}]}`,
		},
		{
			name: "nested server authority",
			doc:  `{"version":1,"servers":[{"id":"a","name":"A","local":true,"process_control":true,"process_control":false}]}`,
		},
		{
			name: "nested root authority",
			doc:  `{"version":1,"servers":[{"id":"a","name":"A","local":true,"filesystem_roots":[{"id":"data","path":"/data","read_content":true,"read_content":false}]}]}`,
		},
		{
			name: "nested observation authority",
			doc: `{"version":1,"servers":[{"id":"a","name":"A","local":true,` +
				`"filesystem_roots":[{"id":"data","path":"/data","observe_metadata":true,"observe_metadata":false}]}]}`,
		},
		{
			name: "nested service units",
			doc:  `{"version":1,"servers":[{"id":"a","name":"A","local":true,"service_grants":[{"manager":"systemd","scope":"system","units":["sshd.service"],"units":[]}]}]}`,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := config.Load(configurationFixture(t, test.doc))
			if err == nil || !strings.Contains(err.Error(), "duplicate JSON object member") {
				t.Fatalf("load must reject duplicate members before typed decoding: %v", err)
			}
		})
	}
}

func TestLoadRejectsCaseFoldAliasesAndExcessiveNesting(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		doc  string
		want string
	}{
		{
			name: "casefold array reuse attack",
			doc:  `{"version":1,"servers":[{"id":"a","name":"A","local":true,"process_control":true}],"Servers":[{"id":"b","name":"B","host":"example","port":22}]}`,
			want: "lowercase ASCII snake_case",
		},
		{
			name: "casefold permission alias",
			doc:  `{"version":1,"servers":[{"id":"a","name":"A","local":true,"PROCESS_CONTROL":true}]}`,
			want: "lowercase ASCII snake_case",
		},
		{
			name: "casefold observation permission alias",
			doc: `{"version":1,"servers":[{"id":"a","name":"A","local":true,` +
				`"filesystem_roots":[{"id":"data","path":"/data","Observe_Metadata":true}]}]}`,
			want: "lowercase ASCII snake_case",
		},
		{
			name: "bounded nesting before typed decode",
			doc:  `{"version":1,"servers":` + strings.Repeat("[", 17) + `null` + strings.Repeat("]", 17) + `}`,
			want: "JSON nesting exceeds",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := config.Load(configurationFixture(t, test.doc))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("load accepted ambiguous or unbounded JSON structure: %v", err)
			}
		})
	}
}

func TestLoadAllowsSameCanonicalMembersInIndependentObjects(t *testing.T) {
	t.Parallel()

	path := configurationFixture(
		t,
		`{"version":1,"servers":[{"id":"a","name":"A","local":true},{"id":"b","name":"B","local":true}]}`,
	)
	if _, err := config.Load(path); err != nil {
		t.Fatalf("duplicate detection crossed independent object boundaries: %v", err)
	}
}
