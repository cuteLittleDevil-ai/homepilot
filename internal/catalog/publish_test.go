package catalog

import (
	"errors"
	"strings"
	"testing"
)

func TestPublishRequiresPreviewAndNote(t *testing.T) {
	for _, in := range [][2]string{{"", "test"}, {strings.Repeat("a", 64), " "}, {strings.Repeat("b", 64), strings.Repeat("x", 901)}} {
		if _, err := Publish(t.Context(), nil, in[0], in[1]); !errors.Is(err, ErrPublish) {
			t.Fatal(err)
		}
	}
}
