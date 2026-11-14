package sshconfig

import (
	"fmt"
	"strings"
)

func incompatible(node *directive, reason string) error {
	return &IncompatibilityError{Source: node.source, Line: node.line, Directive: node.key, Reason: reason}
}

func single(node *directive) (string, error) {
	if len(node.args) != 1 || node.args[0] == "" {
		return "", fmt.Errorf("%s:%d: %s requires exactly one nonempty value", node.source, node.line, node.key)
	}
	return node.args[0], nil
}

func (s *resolution) apply(node *directive) error {
	switch node.key {
	case "identityfile":
		s.identities = append(s.identities, node)
		return nil
	case "certificatefile":
		s.certificates = append(s.certificates, node)
		return nil
	}
	key := node.key
	if key == "proxycommand" || key == proxyJumpKeyword {
		key = proxyOption
	}
	if _, exists := s.options[key]; exists {
		return nil
	}
	s.options[key] = node
	switch node.key {
	case "hostname", userKeyword, "port", "identityagent", "identitiesonly", "userknownhostsfile",
		"globalknownhostsfile", "hostkeyalias", proxyJumpKeyword, "stricthostkeychecking":
		return nil
	case "proxycommand", "knownhostscommand":
		value, err := single(node)
		if err != nil {
			return err
		}
		if strings.EqualFold(value, noneValue) {
			return nil
		}
		return incompatible(node, "command execution is not supported or attempted")
	default:
		return passiveSetting(node)
	}
}

func passiveSetting(node *directive) error {
	switch node.key {
	case "loglevel", "logverbose", "visualhostkey", "fingerprinthash", "escapechar":
		return nil
	case "forwardagent", "forwardx11", "forwardx11trusted", "permitlocalcommand", "forkafterauthentication",
		"addkeystoagent", "usekeychain", "controlmaster", "controlpersist", "canonicalizehostname",
		"verifyhostkeydns", "checkhostip", "updatehostkeys", "proxyusefdpass", "enablesshkeysign",
		"enableescapecommandline", "gssapiauthentication", "gssapidelegatecredentials", "hostbasedauthentication",
		"tunnel":
		value, err := single(node)
		if err != nil {
			return err
		}
		if strings.EqualFold(value, "no") {
			return nil
		}
		return incompatible(node, "only the disabled value 'no' is supported")
	default:
		return incompatible(
			node,
			"unsupported setting may change authentication, trust, transport, or command semantics",
		)
	}
}
