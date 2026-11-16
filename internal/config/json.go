package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

const (
	maxJSONDepth    = 16
	maxJSONTokens   = maxConfigBytes
	maxJSONKeyBytes = 64
)

type jsonStructure struct {
	decoder *json.Decoder
	tokens  int
}

// validateJSONStructure runs before decoding into structs: encoding/json otherwise
// reuses array elements across duplicate members, retaining omitted authority.
func validateJSONStructure(data []byte) error {
	scan := jsonStructure{decoder: json.NewDecoder(bytes.NewReader(data))}
	scan.decoder.UseNumber()
	first, err := scan.token()
	if err != nil {
		return fmt.Errorf("config: inspect JSON structure: %w", err)
	}
	if first != json.Delim('{') {
		return errors.New("config: configuration must be a JSON object")
	}
	if structureErr := scan.object(1, false); structureErr != nil {
		return fmt.Errorf("config: inspect JSON structure: %w", structureErr)
	}
	for _, character := range data[scan.decoder.InputOffset():] {
		switch character {
		case ' ', '\t', '\r', '\n':
		default:
			return errors.New("config: only JSON whitespace may follow the configuration document")
		}
	}

	return nil
}

func (s *jsonStructure) token() (json.Token, error) {
	if s.tokens >= maxJSONTokens {
		return nil, fmt.Errorf("JSON token count exceeds %d", maxJSONTokens)
	}
	s.tokens++

	return s.decoder.Token()
}

func (s *jsonStructure) object(depth int, packagePolicy bool) error {
	if depth > maxJSONDepth {
		return fmt.Errorf("JSON nesting exceeds %d levels", maxJSONDepth)
	}
	members := make(map[string]struct{})
	for s.decoder.More() {
		token, err := s.token()
		if err != nil {
			return err
		}
		key, ok := token.(string)
		if !ok || !canonicalJSONKey(key) {
			return errors.New("JSON object keys must use lowercase ASCII snake_case, at most 64 bytes")
		}
		if _, duplicate := members[key]; duplicate {
			return errors.New("duplicate JSON object member is not allowed")
		}
		members[key] = struct{}{}
		if valueErr := s.value(depth, key, packagePolicy); valueErr != nil {
			return valueErr
		}
	}

	return s.closeContainer('}')
}

func (s *jsonStructure) array(depth int) error {
	if depth > maxJSONDepth {
		return fmt.Errorf("JSON nesting exceeds %d levels", maxJSONDepth)
	}
	for s.decoder.More() {
		if err := s.value(depth, "", false); err != nil {
			return err
		}
	}

	return s.closeContainer(']')
}

func (s *jsonStructure) value(depth int, key string, packagePolicy bool) error {
	token, err := s.token()
	if err != nil {
		return err
	}
	if packagePolicy {
		return validatePackagePolicyField(key, token)
	}
	if key == "package_management" {
		if token != json.Delim('{') {
			return errors.New("package_management must be a JSON object")
		}
		return s.object(depth+1, true)
	}
	if delimiter, ok := token.(json.Delim); ok {
		switch delimiter {
		case '{':
			return s.object(depth+1, false)
		case '[':
			return s.array(depth + 1)
		default:
			return errors.New("unexpected JSON container delimiter")
		}
	}

	return nil
}

func validatePackagePolicyField(key string, token json.Token) error {
	switch key {
	case "owner_socket":
		if _, ok := token.(string); ok {
			return nil
		}
	case "allow_catalogue", "allow_queries", "allow_upgrades":
		if _, ok := token.(bool); ok {
			return nil
		}
	}
	return errors.New(
		"package_management requires owner_socket as a string " +
			"and allow_catalogue, allow_queries, allow_upgrades as booleans with exact field names",
	)
}

func (s *jsonStructure) closeContainer(expected json.Delim) error {
	token, err := s.token()
	if err != nil {
		return err
	}
	if token != expected {
		return errors.New("unexpected JSON container terminator")
	}

	return nil
}

func canonicalJSONKey(key string) bool {
	if key == "" || len(key) > maxJSONKeyBytes {
		return false
	}
	for index := range len(key) {
		character := key[index]
		if character >= 'a' && character <= 'z' {
			continue
		}
		if index == 0 || character != '_' && (character < '0' || character > '9') {
			return false
		}
	}

	return true
}
