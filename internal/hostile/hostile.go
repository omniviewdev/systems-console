// Package hostile builds terminal-hostile fixtures for presentation tests. It is test support:
// production code must not import it.
package hostile

import (
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const (
	// BulkBytes is the size of the long hostile string.
	BulkBytes = 10 << 10
	// Marker begins every hostile string so a test can tell fixture text from local text.
	Marker = "HX"
)

// Text returns one hostile string per variant: terminal escapes, C1 controls, CR/LF, bidi marks,
// invalid UTF-8, and a 10 kB value.
func Text() []string {
	return []string{
		Marker + "\x1b]0;PWN\x07\x1b[2J\x1b[31m\u009b31m\u0085\r\n\u202e\u2066\u200f\u061c\x7f\xff\xfe\x00tail",
		Marker + strings.Repeat("\x1b[1;31m\u202e", BulkBytes/len("\x1b[1;31m\u202e")),
	}
}

// Fill sets every string and bytes field, at any depth, in lists, and in every oneof alternative
// that is currently set, to value. Every message field is created so that nested strings exist.
func Fill(message proto.Message, value string) {
	fill(message.ProtoReflect(), value, 0)
}

const (
	maxDepth     = 6
	contextBytes = 20
	firstPrint   = 0x20
	c1Start      = 0x7f
	c1End        = 0x9f
	bidiStart    = 0x202a
	bidiEnd      = 0x202e
	isolateStart = 0x2066
	isolateEnd   = 0x2069
	leftMark     = 0x200e
	rightMark    = 0x200f
	arabicMark   = 0x061c
)

func fill(message protoreflect.Message, value string, depth int) {
	if depth > maxDepth {
		return
	}
	fields := message.Descriptor().Fields()
	for index := range fields.Len() {
		field := fields.Get(index)
		if field.ContainingOneof() != nil && !field.ContainingOneof().IsSynthetic() && !message.Has(field) {
			continue
		}
		switch {
		case field.IsMap():
			continue
		case field.IsList():
			fillList(message.Mutable(field).List(), field, value, depth)
		case field.Message() != nil:
			fill(message.Mutable(field).Message(), value, depth+1)
		case isText(field):
			message.Set(field, scalar(field, value))
		}
	}
}

func fillList(list protoreflect.List, field protoreflect.FieldDescriptor, value string, depth int) {
	switch {
	case field.Message() != nil:
		if list.Len() == 0 {
			list.Append(protoreflect.ValueOfMessage(list.NewElement().Message()))
		}
		for item := range list.Len() {
			fill(list.Get(item).Message(), value, depth+1)
		}
	case isText(field):
		if list.Len() == 0 {
			list.Append(scalar(field, value))
		}
		for item := range list.Len() {
			list.Set(item, scalar(field, value))
		}
	}
}

func isText(field protoreflect.FieldDescriptor) bool {
	return field.Kind() == protoreflect.StringKind || field.Kind() == protoreflect.BytesKind
}

func scalar(field protoreflect.FieldDescriptor, value string) protoreflect.Value {
	if field.Kind() == protoreflect.BytesKind {
		return protoreflect.ValueOfBytes([]byte(value))
	}
	return protoreflect.ValueOfString(value)
}

// Leak reports the first raw control, bidi, or invalid-UTF-8 byte sequence in rendered output.
// Newlines are the only allowed control character. Output must come from a color-free theme,
// so any escape character is remote text that was not escaped.
func Leak(output string) (string, bool) {
	for position := 0; position < len(output); {
		character, size := utf8.DecodeRuneInString(output[position:])
		if character == utf8.RuneError && size == 1 {
			return "invalid UTF-8 near " + quote(output[max(0, position-contextBytes):position]), true
		}
		position += size
	}
	for position, character := range output {
		switch {
		case character == '\n':
		case character < firstPrint, character >= c1Start && character <= c1End,
			character >= bidiStart && character <= bidiEnd, character >= isolateStart && character <= isolateEnd,
			character == leftMark, character == rightMark, character == arabicMark:
			start := max(0, position-contextBytes)
			return "U+" + hex(character) + " near " + quote(output[start:min(len(output), position+contextBytes)]), true
		}
	}
	return "", false
}

func hex(character rune) string {
	const digits = "0123456789ABCDEF"
	out := []byte{digits[character>>12&15], digits[character>>8&15], digits[character>>4&15], digits[character&15]}
	return string(out)
}

func quote(value string) string { return strings.ToValidUTF8(value, "?") }

// Alternatives returns one filled clone of template per alternative of the named oneof.
func Alternatives(template proto.Message, oneof protoreflect.Name, value string) map[string]proto.Message {
	descriptor := template.ProtoReflect().Descriptor().Oneofs().ByName(oneof)
	result := make(map[string]proto.Message, descriptor.Fields().Len())
	for index := range descriptor.Fields().Len() {
		field := descriptor.Fields().Get(index)
		clone := proto.Clone(template)
		reflected := clone.ProtoReflect()
		reflected.Set(field, reflected.NewField(field))
		Fill(clone, value)
		result[string(field.Name())] = clone
	}
	return result
}
