package catalog

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		name string
		in   Entry
		want Entry
	}{
		{
			name: "collapses whitespace in category",
			in:   Entry{Category: "  Git   &  Workflow "},
			want: Entry{Category: "Git & Workflow", Tags: []string{}},
		},
		{
			name: "lowercases, kebab-cases, dedupes and sorts tags",
			in:   Entry{Tags: []string{"React", "unit tests", "#react", "", "  "}},
			want: Entry{Tags: []string{"react", "unit-tests"}},
		},
		{
			name: "caps tag count",
			in:   Entry{Tags: []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p", "q", "r", "s", "t", "u", "v"}},
			want: Entry{Tags: []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o", "p", "q", "r", "s", "t"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Normalize(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Normalize() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestStorePersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", ".catalog.json")

	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open missing file: %v", err)
	}
	if got := store.Get("alpha"); got.Category != "" || len(got.Tags) != 0 {
		t.Fatalf("empty store returned %+v", got)
	}

	saved, err := store.Set("alpha", Entry{Category: "Go", Tags: []string{"Errors"}})
	if err != nil {
		t.Fatalf("Set: %v", err)
	}
	if !reflect.DeepEqual(saved, Entry{Category: "Go", Tags: []string{"errors"}}) {
		t.Fatalf("Set returned %+v", saved)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got := reopened.Get("alpha"); !reflect.DeepEqual(got, saved) {
		t.Fatalf("after reopen Get = %+v, want %+v", got, saved)
	}
}

func TestOpenRejectsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".catalog.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("expected an error for a corrupt catalog")
	}
}
