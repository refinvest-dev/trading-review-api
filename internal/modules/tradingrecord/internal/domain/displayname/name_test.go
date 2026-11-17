package displayname

import (
	"errors"
	"strings"
	"testing"
)

func TestNameCharacterCountAndOriginalText(t *testing.T) {
	for _, value := range []string{" ", "  preserved  ", strings.Repeat("한", 100), strings.Repeat("😀", 100)} {
		if err := Validate(value); err != nil {
			t.Fatal("valid Unicode name rejected")
		}
	}

	for _, value := range []string{"", strings.Repeat("😀", 101), "private\x00value", "private\xffvalue"} {
		if err := Validate(value); !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), "private") {
			t.Fatal("invalid name accepted or disclosed")
		}
	}
}
