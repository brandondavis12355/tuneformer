package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	upstreamProvider = "terraprovider/microsoft365wp"
	forkProvider     = "local/microsoft365wp"
	providerBinary   = "terraform-provider-microsoft365wp"
	providerDirEnv   = "TUNEFORMER_PROVIDER_DIR"
	cliConfigEnv     = "TF_CLI_CONFIG_FILE"
)

// providerChoice is the provider an export uses and, for a local fork build, the terraform CLI config that points
// terraform at it.
type providerChoice struct {
	Src    ProviderSource
	Config string // TF_CLI_CONFIG_FILE to hand terraform; empty to leave the caller's environment alone
	Why    string // one line for the log and the screen
}

// chooseProvider settles the provider once the output folder is known. An explicit -provider-source wins. Otherwise
// tuneformer uses the fork when it can find a build of it, so an export from the menu doesn't silently fall back to
// the upstream provider and leave out the subtypes only the fork can write. It looks, in order, at:
//   - TF_CLI_CONFIG_FILE, when it already has a dev override for the fork;
//   - $TUNEFORMER_PROVIDER_DIR;
//   - a bin/ folder in the output folder or any folder above it (a repo that keeps a build in bin/);
//   - the folder tuneformer itself runs from.
//
// configDir is where a CLI config for a found build is written; it must not be the staging folder, which is saved.
func chooseProvider(explicit bool, src ProviderSource, outDir, configDir string) (providerChoice, error) {
	if explicit {
		return providerChoice{Src: src, Why: "Provider " + src.Address + " (from -provider-source)"}, nil
	}
	if cfg := os.Getenv(cliConfigEnv); cfg != "" {
		if b, err := os.ReadFile(cfg); err == nil && strings.Contains(string(b), `"`+forkProvider+`"`) {
			return providerChoice{Src: ProviderSource{Address: forkProvider},
				Why: fmt.Sprintf("Provider %s (the local fork, through %s=%s)", forkProvider, cliConfigEnv, cfg)}, nil
		}
		// the caller's own CLI config might point the upstream address somewhere; don't override it
		return providerChoice{Src: src, Why: fmt.Sprintf("Provider %s (%s is set and has no override for %s)",
			src.Address, cliConfigEnv, forkProvider)}, nil
	}
	dir := findForkBuild(outDir)
	if dir == "" {
		return providerChoice{Src: src, Why: fmt.Sprintf("Provider %s (no local fork build found, so subtypes only the fork "+
			"can write are left out; put %s in a bin/ folder above the output folder or set %s)", src.Address, providerBinary, providerDirEnv)}, nil
	}
	cfg := filepath.Join(configDir, "tuneformer.tfrc")
	body := fmt.Sprintf("# Written by tuneformer for one export.\nprovider_installation {\n  dev_overrides {\n    %q = %q\n  }\n  direct {}\n}\n",
		forkProvider, dir)
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		return providerChoice{}, err
	}
	return providerChoice{Src: ProviderSource{Address: forkProvider}, Config: cfg,
		Why: fmt.Sprintf("Provider %s (the local fork build in %s)", forkProvider, dir)}, nil
}

// findForkBuild returns the first folder holding a provider build, or "".
func findForkBuild(outDir string) string {
	var candidates []string
	if d := os.Getenv(providerDirEnv); d != "" {
		candidates = append(candidates, d)
	}
	if abs, err := filepath.Abs(outDir); err == nil && outDir != "" {
		for d := abs; ; d = filepath.Dir(d) {
			candidates = append(candidates, filepath.Join(d, "bin"))
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Dir(exe))
	}
	for _, d := range candidates {
		if fi, err := os.Stat(filepath.Join(d, providerBinary)); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			return d
		}
	}
	return ""
}
