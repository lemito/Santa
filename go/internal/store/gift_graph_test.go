package store

import (
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/lemito/Santa/go/internal/app"
)

func TestGiftCycles(t *testing.T) {
	a, b, c, d, e := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	cycles, err := giftCycles([]giftAssignment{
		{a, c, "Миша"}, {b, d, "Лида <3"}, {c, e, "Alice <private@example.test>"},
		{d, b, "миша"}, {e, a, "  "},
	})
	want := app.GiftCycles{
		{{ID: 1, Label: "Миша · 1"}, {ID: 3, Label: "Участник · 3"}, {ID: 5, Label: "Участник · 5"}},
		{{ID: 2, Label: "Лида <3"}, {ID: 4, Label: "миша · 4"}},
	}
	if err != nil || !reflect.DeepEqual(cycles, want) {
		t.Fatalf("cycles=%+v err=%v, want %+v", cycles, err, want)
	}
}
