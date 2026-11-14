package sshconfig

import (
	"context"
	"fmt"
	"strings"

	"github.com/omniviewdev/systems-console/internal/config"
)

type resolution struct {
	options      map[string]*directive
	local        localIdentity
	alias        string
	userOverride string
	origin       Host
	identities   []*directive
	certificates []*directive
	portOverride uint16
}

const (
	initialOptionCapacity      = 16
	initialIdentityCapacity    = 4
	initialCertificateCapacity = 2
)

func (c *configuration) resolve(
	ctx context.Context,
	local localIdentity,
	target jumpTarget,
	requireLiteral bool,
) (config.Server, error) {
	state := resolution{
		options: make(map[string]*directive, initialOptionCapacity), local: local, alias: target.host,
		userOverride: target.user, portOverride: target.port,
		identities:   make([]*directive, 0, initialIdentityCapacity),
		certificates: make([]*directive, 0, initialCertificateCapacity),
	}
	if err := state.walk(ctx, c.nodes); err != nil {
		return config.Server{}, err
	}
	if state.origin.Alias == "" {
		if requireLiteral {
			return config.Server{}, fmt.Errorf("SSH alias %q has no active literal Host declaration", target.host)
		}
		state.origin = Host{Alias: target.host, Source: c.source}
	}
	server, err := state.connection()
	if err != nil {
		return config.Server{}, err
	}
	values := state.expansion(&server)
	if authenticationErr := state.authentication(&server, &values); authenticationErr != nil {
		return config.Server{}, authenticationErr
	}
	if trustErr := state.trust(&server, &values); trustErr != nil {
		return config.Server{}, trustErr
	}
	return server, nil
}

func (s *resolution) walk(ctx context.Context, nodes []directive) error {
	active := true
	for index := range nodes {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("resolve SSH configuration: %w", err)
		}
		next, err := s.walkDirective(ctx, &nodes[index], active)
		if err != nil {
			return err
		}
		active = next
	}
	return nil
}

func (s *resolution) walkDirective(ctx context.Context, node *directive, active bool) (bool, error) {
	switch node.key {
	case hostKeyword:
		return s.hostBlock(node), nil
	case "match":
		return s.matchConditions(node)
	case "include":
		if !active {
			return false, nil
		}
		return true, s.walkIncludes(ctx, node.children)
	default:
		if !active {
			return false, nil
		}
		return true, s.apply(node)
	}
}

func (s *resolution) hostBlock(node *directive) bool {
	active := matchesPatterns(node.args, s.alias, false)
	if active && s.origin.Alias == "" && declaresAlias(node.args, s.alias) {
		s.origin = Host{Alias: s.alias, Source: node.source, Line: node.line}
	}
	return active
}

func (s *resolution) walkIncludes(ctx context.Context, files [][]directive) error {
	for _, included := range files {
		if err := s.walk(ctx, included); err != nil {
			return err
		}
	}
	return nil
}

func declaresAlias(patterns []string, alias string) bool {
	for _, pattern := range patterns {
		if literalAlias(pattern) && pattern == alias {
			return true
		}
	}
	return false
}

func (s *resolution) connection() (config.Server, error) {
	port, err := s.connectionPort()
	if err != nil {
		return config.Server{}, err
	}
	server := config.Server{
		ID: stableID(s.origin.Source, s.alias), Name: s.alias,
		Host: s.alias, User: s.local.username, Port: port,
		Source: s.origin.Source, SourceLine: s.origin.Line,
	}
	if s.userOverride != "" {
		server.User = s.userOverride
	}
	values := s.expansion(&server)
	host, err := s.connectionHost(&values)
	if err != nil {
		return config.Server{}, err
	}
	server.Host, values.host = host, host
	key, err := s.connectionHostKeyAlias()
	if err != nil {
		return config.Server{}, err
	}
	server.HostKeyAlias, values.key = key, key
	user, err := s.connectionUser(&values)
	if err != nil {
		return config.Server{}, err
	}
	server.User = user
	return server, nil
}

func (s *resolution) connectionPort() (uint16, error) {
	if s.portOverride != 0 {
		return s.portOverride, nil
	}
	node := s.options["port"]
	if node == nil {
		return defaultSSHPort, nil
	}
	value, err := single(node)
	if err != nil {
		return 0, err
	}
	port, err := parsePort(value)
	if err != nil {
		return 0, incompatible(node, err.Error())
	}
	return port, nil
}

func (s *resolution) connectionHost(values *expansion) (string, error) {
	node := s.options["hostname"]
	if node == nil {
		return values.host, nil
	}
	value, err := expandedSingle(node, values, "%h", false)
	if err != nil {
		return "", err
	}
	if aliasErr := validAlias(value); aliasErr != nil {
		return "", incompatible(node, "invalid HostName: "+aliasErr.Error())
	}
	return value, nil
}

func (s *resolution) connectionHostKeyAlias() (string, error) {
	node := s.options["hostkeyalias"]
	if node == nil {
		return "", nil
	}
	value, err := single(node)
	if err != nil {
		return "", err
	}
	if aliasErr := validAlias(value); aliasErr != nil {
		return "", incompatible(node, "invalid HostKeyAlias: "+aliasErr.Error())
	}
	return value, nil
}

func (s *resolution) connectionUser(values *expansion) (string, error) {
	node := s.options[userKeyword]
	if node == nil || s.userOverride != "" {
		return values.user, nil
	}
	value, err := expandedSingle(node, values, "%dhijkLlnpu", false)
	if err != nil {
		return "", err
	}
	if userErr := validUser(value); userErr != nil {
		return "", incompatible(node, userErr.Error())
	}
	return value, nil
}

func (s *resolution) expansion(server *config.Server) expansion {
	values := expansion{
		local: s.local, host: server.Host, alias: s.alias, user: server.User,
		key: server.HostKeyAlias, port: server.Port,
	}
	if proxy := s.options[proxyOption]; proxy != nil && proxy.key == proxyJumpKeyword && len(proxy.args) == 1 {
		if !strings.EqualFold(proxy.args[0], noneValue) {
			values.jump = proxy.args[0]
		}
	}
	return values
}

func expandedSingle(node *directive, values *expansion, allowed string, home bool) (string, error) {
	value, err := single(node)
	if err != nil {
		return "", err
	}
	expanded, err := expandValue(value, values, allowed, home)
	if err != nil {
		return "", incompatible(node, err.Error())
	}
	return expanded, nil
}
