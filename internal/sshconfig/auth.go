package sshconfig

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/omniviewdev/systems-console/internal/config"
)

func parsePort(value string) (uint16, error) {
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil || port == 0 {
		return 0, errors.New("port must be an integer between 1 and 65535")
	}
	return uint16(port), nil
}

func validUser(value string) error {
	if value == "" || strings.HasPrefix(value, "-") || strings.ContainsAny(value, "@/\"'`;$|&<>(){}%#=:") {
		return errors.New("user contains unsupported username characters")
	}
	if err := validText(value); err != nil {
		return err
	}
	if strings.ContainsFunc(value, unicode.IsSpace) {
		return errors.New("user cannot contain whitespace")
	}
	return nil
}

func yesNo(node *directive) (bool, error) {
	value, err := single(node)
	if err != nil {
		return false, err
	}
	switch strings.ToLower(value) {
	case "yes":
		return true, nil
	case "no":
		return false, nil
	default:
		return false, incompatible(node, "expected yes or no")
	}
}

func (s *resolution) authentication(server *config.Server, values *expansion) error {
	if err := s.authenticationOptions(server, values); err != nil {
		return err
	}
	identities, err := identityPaths(s.identities, values)
	if err != nil {
		return err
	}
	certificates, err := identityPaths(s.certificates, values)
	if err != nil {
		return err
	}
	server.IdentityFiles = identities
	server.CertificateFiles = certificates
	return s.proxyJump(server, values)
}

func (s *resolution) authenticationOptions(server *config.Server, values *expansion) error {
	if node := s.options["identitiesonly"]; node != nil {
		only, err := yesNo(node)
		if err != nil {
			return err
		}
		server.IdentitiesOnly = only
	}
	node := s.options["identityagent"]
	if node == nil {
		return nil
	}
	value, err := expandedSingle(node, values, pathExpansionCodes, true)
	if err != nil {
		return err
	}
	if value == "SSH_AUTH_SOCK" || strings.HasPrefix(value, "$") {
		return incompatible(node, "environment-selected agents are unsupported; use an explicit socket or none")
	}
	if strings.EqualFold(value, noneValue) {
		value = noneValue
	}
	server.AgentSocket = value
	return nil
}

func (s *resolution) proxyJump(server *config.Server, values *expansion) error {
	node := s.options[proxyOption]
	if node == nil || node.key != proxyJumpKeyword {
		return nil
	}
	jump, err := expandedSingle(node, values, "%hnpr", false)
	if err != nil {
		return err
	}
	if strings.EqualFold(jump, noneValue) {
		return nil
	}
	server.ProxyJump = strings.Split(jump, ",")
	for _, hop := range server.ProxyJump {
		if _, jumpErr := parseJump(hop); jumpErr != nil {
			return incompatible(node, "invalid ProxyJump: "+jumpErr.Error())
		}
	}
	return nil
}

func identityPaths(nodes []*directive, values *expansion) ([]string, error) {
	if len(nodes) == 0 {
		return nil, nil
	}
	paths := make([]string, 0, len(nodes))
	for _, node := range nodes {
		path, err := expandedSingle(node, values, pathExpansionCodes, true)
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(path, noneValue) {
			path = noneValue
		}
		paths = append(paths, path)
	}
	return paths, nil
}

func (s *resolution) trust(server *config.Server, values *expansion) error {
	if node := s.options["stricthostkeychecking"]; node != nil {
		value, err := single(node)
		if err != nil {
			return err
		}
		if !strings.EqualFold(value, "yes") && !strings.EqualFold(value, "ask") {
			return incompatible(node, "host-key checking cannot be disabled or weakened; only yes or ask is supported")
		}
	}
	files, err := s.knownHostsArguments()
	if err != nil {
		return err
	}
	userNode, globalNode := s.options["userknownhostsfile"], s.options["globalknownhostsfile"]
	paths := make([]string, 0, len(files.User)+len(files.Global))
	paths, err = appendKnownHostsPaths(paths, userNode, values, files.User)
	if err != nil {
		return err
	}
	paths, err = appendKnownHostsPaths(paths, globalNode, values, files.Global)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return incompatible(userNode, "both user and global known-hosts databases are disabled")
	}
	server.KnownHostsFiles = paths
	return nil
}

func (s *resolution) knownHostsArguments() (KnownHostsFiles, error) {
	userNode, globalNode := s.options["userknownhostsfile"], s.options["globalknownhostsfile"]
	if globalNode == nil {
		defaults, defaultsErr := KnownHostsDefaults(s.local.home)
		if defaultsErr != nil {
			return KnownHostsFiles{}, s.nativeTrustError("globalknownhostsfile", defaultsErr)
		}
		if userNode != nil {
			defaults.User = userNode.args
		}
		return defaults, nil
	}
	files := KnownHostsFiles{Global: globalNode.args}
	if userNode != nil {
		files.User = userNode.args
		return files, nil
	}
	userFiles, userDefaultsErr := userKnownHostsDefaults(s.local.home)
	if userDefaultsErr != nil {
		return KnownHostsFiles{}, s.nativeTrustError("userknownhostsfile", userDefaultsErr)
	}
	files.User = userFiles
	return files, nil
}

func (s *resolution) nativeTrustError(key string, err error) error {
	return &IncompatibilityError{
		Source: s.origin.Source, Line: s.origin.Line, Directive: key,
		Reason: "cannot resolve native known-hosts defaults: " + err.Error(),
	}
}

func appendKnownHostsPaths(paths []string, node *directive, values *expansion, args []string) ([]string, error) {
	if len(args) == 1 && strings.EqualFold(args[0], noneValue) {
		return paths, nil
	}
	for _, argument := range args {
		path, err := expandValue(argument, values, pathExpansionCodes, true)
		if err != nil {
			return nil, optionError(node, err.Error())
		}
		if path == "" || strings.EqualFold(path, noneValue) || path == "/dev/null" || strings.EqualFold(path, "NUL") {
			return nil, optionError(node, "empty, mixed none, or null-device known-hosts paths are unsafe")
		}
		paths = append(paths, path)
	}
	return paths, nil
}

func optionError(node *directive, reason string) error {
	if node == nil {
		return fmt.Errorf("local SSH defaults: %s", reason)
	}
	return incompatible(node, reason)
}
