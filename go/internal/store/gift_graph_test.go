package store

import (
	"fmt"
	"reflect"
	"strings"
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

// Every derangement through n=8 is an independent oracle for cycle extraction.
// No assumptions about cycle count, parity, or mutual gifts are made here.
func TestGiftCyclesAllSmallDerangements(t *testing.T) {
	for n := 2; n <= 8; n++ {
		ids := make([]uuid.UUID, n)
		for i := range ids {
			ids[i] = uuid.New()
		}
		permutation := make([]int, n)
		used := make([]bool, n)
		checked := 0
		var visit func(int)
		visit = func(at int) {
			if at < n {
				for to := 0; to < n; to++ {
					if to == at || used[to] {
						continue
					}
					permutation[at], used[to] = to, true
					visit(at + 1)
					used[to] = false
				}
				return
			}
			input := make([]giftAssignment, n)
			for i := range input {
				input[i] = giftAssignment{ids[i], ids[permutation[i]], fmt.Sprintf("Guest %d", i)}
			}
			cycles, err := giftCycles(input)
			if err != nil || !validGiftCycles(cycles) {
				t.Fatalf("n=%d permutation=%v: cycles=%v err=%v", n, permutation, cycles, err)
			}
			edges := make(map[int]int)
			for _, cycle := range cycles {
				for i, node := range cycle {
					if _, exists := edges[node.ID]; exists {
						t.Fatal("duplicate giver")
					}
					if node.Label != fmt.Sprintf("Guest %d", node.ID-1) {
						t.Fatal("wrong label")
					}
					edges[node.ID] = cycle[(i+1)%len(cycle)].ID
				}
			}
			if len(edges) != n {
				t.Fatal("missing giver")
			}
			for i, to := range permutation {
				if edges[i+1] != to+1 {
					t.Fatalf("n=%d: wrong edge %d -> %d, want %d", n, i+1, edges[i+1], to+1)
				}
			}
			checked++
		}
		visit(0)
		want := []int{0, 0, 1, 2, 9, 44, 265, 1854, 14833}[n]
		if checked != want {
			t.Fatalf("n=%d checked=%d want=%d", n, checked, want)
		}
		t.Logf("n=%d: verified all %d derangements", n, checked)
	}
}

func TestGiftCyclesRejectInvalidAssignments(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	for name, input := range map[string][]giftAssignment{
		"empty": nil, "singleton": {{a, a, "A"}},
		"self gift":           {{a, a, "A"}, {b, b, "B"}},
		"unknown recipient":   {{a, b, "A"}, {b, c, "B"}},
		"duplicate recipient": {{a, b, "A"}, {b, a, "B"}, {c, b, "C"}},
		"duplicate giver":     {{a, b, "A"}, {a, b, "A"}, {b, a, "B"}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := giftCycles(input); err == nil {
				t.Fatal("invalid assignments accepted")
			}
		})
	}
}

func TestGiftCyclesLabelsRemainPrivateAndUnique(t *testing.T) {
	names := []string{"Миша", "миша", "Миша · 1", "", "  ", "private@example.test", "private＠example.test", "Участник · 4"}
	ids := make([]uuid.UUID, len(names))
	for i := range ids {
		ids[i] = uuid.New()
	}
	input := make([]giftAssignment, len(ids))
	for i := range input {
		input[i] = giftAssignment{ids[i], ids[(i+1)%len(ids)], names[i]}
	}
	cycles, err := giftCycles(input)
	if err != nil || !validGiftCycles(cycles) {
		t.Fatalf("invalid cycles: %v", err)
	}
	labels := map[string]bool{}
	for _, cycle := range cycles {
		for _, node := range cycle {
			label := strings.ToLower(node.Label)
			if labels[label] || strings.ContainsAny(label, "@＠") || strings.TrimSpace(label) == "" {
				t.Fatalf("unsafe or ambiguous label %q", node.Label)
			}
			labels[label] = true
		}
	}
	if len(labels) != len(ids) {
		t.Fatal("missing labels")
	}
}
