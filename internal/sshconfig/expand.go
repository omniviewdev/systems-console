package sshconfig

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

const pathExpansionCodes = "%dhijkLlnpru"

type expansion struct {
	local localIdentity
	host  string
	alias string
	user  string
	key   string
	jump  string
	port  uint16
}

func expandHome(value, home string) (string, error) {
	if !strings.HasPrefix(value, "~") {
		return value, nil
	}
	if value == "~" {
		return home, nil
	}
	if !strings.HasPrefix(value, "~/") {
		return "", errors.New("other-user home expansion is unsupported")
	}
	return filepath.Join(home, value[2:]), nil
}

func expandInclude(value string, local localIdentity) (string, error) {
	if value == "" {
		return "", errors.New("empty Include path")
	}
	values := expansion{local: local}
	return expandValue(value, &values, "%diLlu", true)
}

func expandValue(value string, values *expansion, allowed string, home bool) (string, error) {
	expanded, err := expandEnvironment(value, values.local)
	if err != nil {
		return "", err
	}
	if home {
		expanded, err = expandHome(expanded, values.local.home)
		if err != nil {
			return "", err
		}
	}
	if strings.ContainsRune(expanded, '%') {
		expanded, err = expandTokens(expanded, values, allowed)
		if err != nil {
			return "", err
		}
	}
	if len(expanded) > maxTokenBytes {
		return "", fmt.Errorf("expanded value exceeds %d bytes", maxTokenBytes)
	}
	if textErr := validText(expanded); textErr != nil {
		return "", textErr
	}
	return expanded, nil
}

// Only selected local account data is available, never the process's arbitrary environment.
func expandEnvironment(value string, local localIdentity) (string, error) {
	if !strings.Contains(value, "${") {
		return value, nil
	}
	var result strings.Builder
	result.Grow(len(value))
	for {
		start := strings.Index(value, "${")
		if start < 0 {
			result.WriteString(value)
			return result.String(), nil
		}
		result.WriteString(value[:start])
		end := strings.IndexByte(value[start+2:], '}')
		if end < 0 {
			return "", errors.New("unterminated environment expansion")
		}
		name := value[start+2 : start+2+end]
		switch name {
		case "HOME":
			result.WriteString(local.home)
		case "USER", "LOGNAME":
			result.WriteString(local.username)
		default:
			return "", errors.New("arbitrary environment expansion is unsupported; use a literal path")
		}
		value = value[start+3+end:]
		if result.Len() > maxTokenBytes {
			return "", fmt.Errorf("expanded value exceeds %d bytes", maxTokenBytes)
		}
	}
}

func expandTokens(value string, values *expansion, allowed string) (string, error) {
	var result strings.Builder
	result.Grow(len(value))
	for index := 0; index < len(value); index++ {
		if value[index] != '%' {
			result.WriteByte(value[index])
			continue
		}
		index++
		if index == len(value) {
			return "", errors.New("unterminated percent token")
		}
		token := value[index]
		if token == 'C' {
			return "", errors.New("%C connection-hash expansion is unsupported")
		}
		if !strings.ContainsRune(allowed, rune(token)) {
			return "", fmt.Errorf("%%%c expansion is unavailable for this directive", token)
		}
		result.WriteString(tokenValue(token, values))
		if result.Len() > maxTokenBytes {
			return "", fmt.Errorf("expanded value exceeds %d bytes", maxTokenBytes)
		}
	}
	return result.String(), nil
}

func tokenValue(token byte, values *expansion) string {
	switch token {
	case '%':
		return "%"
	case 'd':
		return values.local.home
	case 'h':
		return values.host
	case 'i':
		return values.local.uid
	case 'j':
		return values.jump
	case 'k':
		if values.key != "" {
			return values.key
		}
		return values.alias
	case 'L':
		host, _, _ := strings.Cut(values.local.hostname, ".")
		return host
	case 'l':
		return values.local.hostname
	case 'n':
		return values.alias
	case 'p':
		return strconv.FormatUint(uint64(values.port), 10)
	case 'r':
		return values.user
	case 'u':
		return values.local.username
	default:
		return ""
	}
}
