package config

import "testing"

func TestLanguageDefaultAndPersistence(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStoreAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Get().Language; got != "tr" {
		t.Fatalf("expected default language tr, got %q", got)
	}

	cfg := s.Get()
	cfg.Language = "en"
	saved, err := s.Update(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Language != "en" {
		t.Fatalf("expected persisted language en, got %q", saved.Language)
	}

	s2, err := NewStoreAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.Get().Language; got != "en" {
		t.Fatalf("expected reloaded language en, got %q", got)
	}

	cfg2 := s2.Get()
	cfg2.Language = "invalid"
	norm, err := s2.Update(cfg2)
	if err != nil {
		t.Fatal(err)
	}
	if norm.Language != "tr" {
		t.Fatalf("expected invalid language normalized to tr, got %q", norm.Language)
	}
}
