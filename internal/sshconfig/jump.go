package sshconfig

import (
	"errors"
	"net/url"
	"strings"
)

type jumpTarget struct {
	host string
	user string
	port uint16
}

func parseJump(reference string) (jumpTarget, error) {
	if strings.HasPrefix(reference, "ssh://") {
		return parseJumpURI(reference)
	}
	target := jumpTarget{host: reference}
	if user, remainder, found := strings.Cut(reference, "@"); found {
		if err := validUser(user); err != nil {
			return jumpTarget{}, err
		}
		target.user, target.host = user, remainder
	}
	if strings.HasPrefix(target.host, "[") {
		if err := parseBracketedJump(&target); err != nil {
			return jumpTarget{}, err
		}
	} else if strings.Count(target.host, ":") > 1 {
		return jumpTarget{}, errors.New("IPv6 jump addresses require brackets")
	} else if name, portText, found := strings.Cut(target.host, ":"); found {
		port, err := parsePort(portText)
		if err != nil {
			return jumpTarget{}, err
		}
		target.host, target.port = name, port
	}
	if err := validAlias(target.host); err != nil {
		return jumpTarget{}, err
	}
	return target, nil
}

func parseBracketedJump(target *jumpTarget) error {
	end := strings.IndexByte(target.host, ']')
	if end < 0 {
		return errors.New("IPv6 address has no closing bracket")
	}
	suffix := target.host[end+1:]
	if suffix == "" {
		target.host = target.host[1:end]
		return nil
	}
	if !strings.HasPrefix(suffix, ":") {
		return errors.New("unexpected text after IPv6 address")
	}
	port, err := parsePort(suffix[1:])
	if err != nil {
		return err
	}
	target.host, target.port = target.host[1:end], port
	return nil
}

func parseJumpURI(reference string) (jumpTarget, error) {
	parsed, err := url.Parse(reference)
	if err != nil {
		return jumpTarget{}, errors.New("invalid SSH URI")
	}
	if parsed.Scheme != "ssh" || parsed.RawQuery != "" || parsed.ForceQuery ||
		strings.ContainsRune(reference, '#') || parsed.Path != "" {
		return jumpTarget{}, errors.New("SSH jump URI cannot contain a path, query, or fragment")
	}
	target := jumpTarget{host: parsed.Hostname()}
	if parsed.User != nil {
		if _, password := parsed.User.Password(); password {
			return jumpTarget{}, errors.New("passwords cannot be imported from SSH jump URIs")
		}
		if userErr := validUser(parsed.User.Username()); userErr != nil {
			return jumpTarget{}, userErr
		}
		target.user = parsed.User.Username()
	}
	if aliasErr := validAlias(target.host); aliasErr != nil {
		return jumpTarget{}, aliasErr
	}
	if strings.HasSuffix(parsed.Host, ":") {
		return jumpTarget{}, errors.New("SSH jump URI has an empty port")
	}
	if port := parsed.Port(); port != "" {
		target.port, err = parsePort(port)
	}
	return target, err
}
