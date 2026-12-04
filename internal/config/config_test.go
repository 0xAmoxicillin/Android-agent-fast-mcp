package config

import (
	"path/filepath"
	"testing"
)

func TestSaveLoad(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	want := File{A11yMode: "on", A11yPort: 27183}
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	if Path() != filepath.Join(home, ".aam", "config.json") {
		t.Fatalf("unexpected path: %s", Path())
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
