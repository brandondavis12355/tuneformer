package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeForkBuild(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, providerBinary), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

var upstream = ProviderSource{Address: upstreamProvider, Version: ">= 0.21.8"}

func TestChooseProviderFindsTheForkAboveTheOutputFolder(t *testing.T) {
	t.Setenv(cliConfigEnv, "")
	t.Setenv(providerDirEnv, "")
	repo := t.TempDir()
	fakeForkBuild(t, filepath.Join(repo, "bin"))
	out := filepath.Join(repo, "exports", "tenant")
	cfgDir := t.TempDir()
	c, err := chooseProvider(false, upstream, out, cfgDir)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Src.IsFork() || c.Src.Version != "" {
		t.Fatalf("want the fork without a version, got %+v", c.Src)
	}
	b, err := os.ReadFile(c.Config)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"`+forkProvider+`" = "`+filepath.Join(repo, "bin")+`"`) {
		t.Fatalf("config doesn't point at the build:\n%s", b)
	}
	if filepath.Dir(c.Config) != cfgDir {
		t.Fatalf("config written to %s, want %s", c.Config, cfgDir)
	}
}

func TestChooseProviderUsesTheEnvironmentFolder(t *testing.T) {
	t.Setenv(cliConfigEnv, "")
	d := t.TempDir()
	fakeForkBuild(t, d)
	t.Setenv(providerDirEnv, d)
	c, err := chooseProvider(false, upstream, t.TempDir(), t.TempDir())
	if err != nil || !c.Src.IsFork() || !strings.Contains(c.Why, d) {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestChooseProviderKeepsAnExplicitSource(t *testing.T) {
	repo := t.TempDir()
	fakeForkBuild(t, filepath.Join(repo, "bin"))
	c, err := chooseProvider(true, upstream, repo, t.TempDir())
	if err != nil || c.Src != upstream || c.Config != "" {
		t.Fatalf("got %+v, %v", c, err)
	}
}

func TestChooseProviderRespectsTheCallersCLIConfig(t *testing.T) {
	repo := t.TempDir()
	fakeForkBuild(t, filepath.Join(repo, "bin"))
	cfg := filepath.Join(t.TempDir(), "dev.tfrc")
	os.WriteFile(cfg, []byte(`provider_installation { dev_overrides { "`+forkProvider+`" = "/x" } }`), 0o600)
	t.Setenv(cliConfigEnv, cfg)
	c, _ := chooseProvider(false, upstream, repo, t.TempDir())
	if !c.Src.IsFork() || c.Config != "" {
		t.Fatalf("fork override in the caller's config: got %+v", c)
	}
	os.WriteFile(cfg, []byte(`plugin_cache_dir = "/tmp"`), 0o600)
	c, _ = chooseProvider(false, upstream, repo, t.TempDir())
	if c.Src != upstream || c.Config != "" {
		t.Fatalf("caller's config without the fork: got %+v", c)
	}
}

func TestChooseProviderFallsBackToUpstream(t *testing.T) {
	t.Setenv(cliConfigEnv, "")
	t.Setenv(providerDirEnv, "")
	c, err := chooseProvider(false, upstream, t.TempDir(), t.TempDir())
	if err != nil || c.Src != upstream || c.Config != "" || !strings.Contains(c.Why, "no local fork build") {
		t.Fatalf("got %+v, %v", c, err)
	}
}
