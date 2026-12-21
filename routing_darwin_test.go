package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResolverLifecycle(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "resolver")
	for i := 0; i < 2; i++ {
		if err := installResolvers(dir, defaultDomains); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range defaultDomains {
		if ok, err := ownsResolver(filepath.Join(dir, name)); err != nil || !ok {
			t.Fatal(name, err)
		}
	}
	path := filepath.Join(dir, "discord.com")
	if err := os.WriteFile(path, []byte("nameserver 10.0.0.1"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := removeResolvers(dir, defaultDomains); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "discord.com" {
		t.Fatal(entries, err)
	}
}
func TestConflictRollback(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "resolver")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "discord.gg")
	if err := os.Symlink("other", path); err != nil {
		t.Fatal(err)
	}
	if installResolvers(dir, defaultDomains) == nil {
		t.Fatal("conflict ignored")
	}
	if _, err := os.Stat(filepath.Join(dir, "discord.com")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("partial installation")
	}
	if link, err := os.Readlink(path); err != nil || link != "other" {
		t.Fatal(link, err)
	}
}
