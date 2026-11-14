package sshconfig

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func matchesPatterns(patterns []string, value string, fold bool) bool {
	positive := false
	for _, pattern := range patterns {
		negative := strings.HasPrefix(pattern, "!")
		if negative {
			pattern = pattern[1:]
		}
		if matchPattern(pattern, value, fold) {
			if negative {
				return false
			}
			positive = true
		}
	}
	return positive
}

// matchPattern implements only OpenSSH's '*' and '?' operators, not shell character classes.
// A question mark consumes exactly one character, never an empty string.
func matchPattern(pattern, value string, fold bool) bool {
	patternIndex, valueIndex := 0, 0
	starPattern, starValue := -1, 0
	for valueIndex < len(value) {
		if patternIndex < len(pattern) && pattern[patternIndex] == '*' {
			starPattern = patternIndex + 1
			starValue = valueIndex
			patternIndex++
			continue
		}
		if patternIndex < len(pattern) {
			patternChar, patternWidth := utf8.DecodeRuneInString(pattern[patternIndex:])
			valueChar, valueWidth := utf8.DecodeRuneInString(value[valueIndex:])
			equal := patternChar == valueChar || (fold && unicode.ToLower(patternChar) == unicode.ToLower(valueChar))
			if patternChar == '?' || equal {
				patternIndex += patternWidth
				valueIndex += valueWidth
				continue
			}
		}
		if starPattern < 0 {
			return false
		}
		_, width := utf8.DecodeRuneInString(value[starValue:])
		starValue += width
		valueIndex = starValue
		patternIndex = starPattern
	}
	for patternIndex < len(pattern) && pattern[patternIndex] == '*' {
		patternIndex++
	}
	return patternIndex == len(pattern)
}

func literalAlias(pattern string) bool {
	return !strings.HasPrefix(pattern, "!") && !strings.ContainsAny(pattern, "*?")
}
