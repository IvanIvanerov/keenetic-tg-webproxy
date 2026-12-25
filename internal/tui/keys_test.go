package tui

import (
	"reflect"
	"testing"
)

func TestParseKeys(t *testing.T) {
	keys, rest := parseKeys([]byte("q1\t\x1b[A\x1b[B\x1b[C\x1b[D\x1b[Z\x1b[5~\x1b[6~\x1b[H\x1b[F\x03"))
	want := []string{"q", "1", "tab", "up", "down", "right", "left", "backtab", "pgup", "pgdn", "home", "end", "ctrl+c"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("keys = %#v, want %#v", keys, want)
	}
	if len(rest) != 0 {
		t.Fatalf("rest = %q, want empty", rest)
	}
}

func TestParseKeysIncompleteEscapeIsPreserved(t *testing.T) {
	keys, rest := parseKeys([]byte("j\x1b["))
	if !reflect.DeepEqual(keys, []string{"j"}) {
		t.Fatalf("keys = %#v", keys)
	}
	if string(rest) != "\x1b[" {
		t.Fatalf("rest = %q", rest)
	}
	keys, rest = parseKeys(append(rest, 'A'))
	if !reflect.DeepEqual(keys, []string{"up"}) || len(rest) != 0 {
		t.Fatalf("continued parse = %#v rest=%q", keys, rest)
	}
}

func TestParseKeysIgnoresUnknownSequences(t *testing.T) {
	keys, rest := parseKeys([]byte("\x1b[99~x\x1b[1;5C"))
	if !reflect.DeepEqual(keys, []string{"x"}) || len(rest) != 0 {
		t.Fatalf("keys = %#v rest = %q", keys, rest)
	}
}
