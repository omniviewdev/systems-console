package sshconfig

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

func validText(value string) error {
	if !utf8.ValidString(value) {
		return errors.New("invalid UTF-8")
	}
	for _, char := range value {
		if unicode.IsControl(char) || unicode.Is(unicode.Cf, char) {
			return errors.New("control or formatting character is not allowed")
		}
	}
	return nil
}

func validLine(line string) error {
	if len(line) > maxLineBytes {
		return fmt.Errorf("line exceeds %d bytes", maxLineBytes)
	}
	if !utf8.ValidString(line) {
		return errors.New("invalid UTF-8")
	}
	for _, char := range line {
		if char != '\t' && (unicode.IsControl(char) || unicode.Is(unicode.Cf, char)) {
			return errors.New("control or formatting character is not allowed")
		}
	}
	return nil
}

func validAlias(alias string) error {
	if alias == "" || len(alias) > maxTokenBytes {
		return errors.New("alias is empty or too long")
	}
	if err := validText(alias); err != nil {
		return err
	}
	if strings.HasPrefix(alias, "-") || strings.ContainsAny(alias, "!*?,/@\\\"'`;$|&<>(){}%#=") {
		return errors.New("alias contains unsupported hostname characters")
	}
	for _, char := range alias {
		if unicode.IsSpace(char) {
			return errors.New("whitespace is not allowed in an alias")
		}
	}
	return nil
}

const initialArgumentCapacity = 4

type parsedLine struct {
	key  string
	args []string
}

type lexedToken struct {
	value string
	next  int
}

func lexLine(line string) (parsedLine, error) {
	line = strings.TrimSuffix(line, "\r")
	if err := validLine(line); err != nil {
		return parsedLine{}, err
	}
	line = strings.TrimLeft(line, " \t")
	if line == "" || line[0] == '#' {
		return parsedLine{}, nil
	}
	end := strings.IndexAny(line, " \t=")
	if end < 0 {
		return parsedLine{}, errors.New("directive has no value")
	}
	key := strings.ToLower(line[:end])
	if !validKeyword(key) {
		return parsedLine{}, errors.New("invalid directive keyword")
	}
	rest := strings.TrimLeft(line[end:], " \t")
	if strings.HasPrefix(rest, "=") {
		rest = strings.TrimLeft(rest[1:], " \t")
		if strings.HasPrefix(rest, "=") {
			return parsedLine{}, errors.New("directive accepts exactly one separating equals sign")
		}
	}
	args, err := lexValues(rest)
	if err != nil {
		return parsedLine{}, err
	}
	if len(args) == 0 {
		return parsedLine{}, errors.New("directive has no value")
	}
	return parsedLine{key: key, args: args}, nil
}

func validKeyword(key string) bool {
	if key == "" || len(key) > maxTokenBytes {
		return false
	}
	for _, char := range key {
		if char < 'a' || char > 'z' {
			return false
		}
	}
	return true
}

func lexValues(line string) ([]string, error) {
	args := make([]string, 0, initialArgumentCapacity)
	for index := 0; index < len(line); {
		if line[index] == ' ' || line[index] == '\t' {
			index++
			continue
		}
		if line[index] == '#' {
			break
		}
		if len(args) == maxTokens {
			return nil, fmt.Errorf("directive exceeds %d tokens", maxTokens)
		}
		token, err := lexToken(line, index)
		if err != nil {
			return nil, err
		}
		if textErr := validText(token.value); textErr != nil {
			return nil, textErr
		}
		args = append(args, token.value)
		index = token.next
	}
	return args, nil
}

func lexToken(line string, start int) (lexedToken, error) {
	index := start
	for index < len(line) {
		char := line[index]
		if char == ' ' || char == '\t' || char == '#' {
			break
		}
		if index-start >= maxTokenBytes {
			return lexedToken{}, fmt.Errorf("token exceeds %d bytes", maxTokenBytes)
		}
		if char == '"' || char == '\\' {
			return lexQuotedToken(line, start, index)
		}
		index++
	}
	return lexedToken{value: line[start:index], next: index}, nil
}

func lexQuotedToken(line string, start, index int) (lexedToken, error) {
	var value strings.Builder
	value.Grow(min(len(line)-start, maxTokenBytes))
	value.WriteString(line[start:index])
	quoted := false
	for index < len(line) {
		char := line[index]
		if !quoted && (char == ' ' || char == '\t' || char == '#') {
			break
		}
		if index-start >= maxTokenBytes {
			return lexedToken{}, fmt.Errorf("token exceeds %d bytes", maxTokenBytes)
		}
		if char == '"' {
			quoted = !quoted
			index++
			continue
		}
		if char == '\\' && index+1 == len(line) {
			return lexedToken{}, errors.New("unterminated escape")
		}
		if char == '\\' && strings.ContainsRune("\\\" \t#", rune(line[index+1])) {
			value.WriteByte(line[index+1])
			index += 2
			continue
		}
		value.WriteByte(char)
		index++
	}
	if index-start > maxTokenBytes {
		return lexedToken{}, fmt.Errorf("token exceeds %d bytes", maxTokenBytes)
	}
	if quoted {
		return lexedToken{}, errors.New("unterminated double quote")
	}
	return lexedToken{value: value.String(), next: index}, nil
}
