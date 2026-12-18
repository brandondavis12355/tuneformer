// tuneformer exports an Intune tenant into a Terraform project for the microsoft365wp provider, read-only: it lists
// objects with MS Graph GET calls, writes import blocks and lets terraform generate the configuration with
// `terraform plan -generate-config-out`. It never applies, imports into state or writes to MS Graph.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var version = "0.1.0"

type options struct {
	out, providerSource, providerVersion, terraformPath, resources string
	listResources, dryRun, keepSecrets, noSplash, debug, force     bool
	noGUI, yes, noMenu, setup                                      bool
	showVersion                                                    bool
	providerExplicit                                               bool // -provider-source was given, so no fork detection
}

func parseFlags() options {
	var o options
	flag.StringVar(&o.out, "out", "", "output folder, new or empty (-force replaces an earlier export); without it, tuneformer asks for one")
	flag.StringVar(&o.providerSource, "provider-source", upstreamProvider, "provider source address (default: the local fork build when one is found, see README, else "+upstreamProvider+"); anything else enables the fork-only resource types")
	flag.StringVar(&o.providerVersion, "provider-version", "", "provider version constraint (default \">= 0.21.8\" for terraprovider, none for a fork/dev build)")
	flag.StringVar(&o.terraformPath, "terraform-path", "", "terraform binary (default: terraform on PATH)")
	flag.StringVar(&o.resources, "resources", "", "comma-separated resource types to export (default: all, see -list-resources)")
	flag.BoolVar(&o.listResources, "list-resources", false, "list the exportable resource types and exit")
	flag.BoolVar(&o.dryRun, "dry-run", false, "discover and write import blocks only, without running terraform")
	flag.BoolVar(&o.keepSecrets, "keep-secrets", false, "keep values that look like secrets instead of redacting them")
	flag.BoolVar(&o.noSplash, "no-splash", false, "skip the banner")
	flag.BoolVar(&o.debug, "debug", false, "keep terraform output in .tuneformer-*.log files in the output folder")
	flag.BoolVar(&o.force, "force", false, "allow a non-empty output folder (its *.tf files are replaced)")
	flag.BoolVar(&o.noGUI, "no-gui", false, "ask for the output folder in the terminal instead of the macOS folder dialog")
	flag.BoolVar(&o.yes, "yes", false, "save the export without asking at the end")
	flag.BoolVar(&o.noMenu, "no-menu", false, "start the export straight away instead of showing the main menu")
	flag.BoolVar(&o.setup, "setup", false, "show how to set up the Graph app registration and its permissions, then exit")
	flag.BoolVar(&o.showVersion, "version", false, "print the version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "tuneformer %s: read-only Intune ➜ Terraform export\n\nUsage: tuneformer [flags]\n\nCredentials: ARM_TENANT_ID, ARM_CLIENT_ID, ARM_CLIENT_SECRET (prompted for on a terminal).\n\nFlags:\n", version)
		flag.PrintDefaults()
	}
	flag.Parse()
	flag.Visit(func(f *flag.Flag) { o.providerExplicit = o.providerExplicit || f.Name == "provider-source" })
	return o
}

func main() {
	o := parseFlags()
	u := NewUI()
	if o.showVersion {
		fmt.Println("tuneformer", version)
		return
	}
	src := ProviderSource{Address: o.providerSource, Version: o.providerVersion}
	if !src.IsFork() && src.Version == "" {
		src.Version = ">= 0.21.8"
	}
	if o.listResources {
		listResources(u, src)
		return
	}
	if o.setup {
		u.ShowSetup()
		return
	}
	defer releaseKeys() // the terminal gets its settings back however tuneformer ends
	u.ClearScreen()
	if !o.noSplash {
		u.Splash(displayVersion(version))
	}
	openLog(time.Now())
	logStart(os.Args[1:])
	if showMenu(u, o) && !menuLoop(u, &o, src) {
		logf("quit from the menu")
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := run(ctx, u, o, src); err != nil {
		releaseKeys()         // os.Exit skips the deferred release
		if ctx.Err() != nil { // Ctrl-C: whatever was running reports its own failure, which isn't the point
			logf("interrupted: %v", err)
			err = errInterrupted
		}
		u.Fail(err)
		os.Exit(1)
	}
	logf("finished")
}

func run(ctx context.Context, u *UI, o options, src ProviderSource) error {
	// the output folder is settled before anything is read from the tenant; nothing is written to it until Save
	target, replacing, err := chooseOutDir(u, o, time.Now())
	if err != nil {
		return err
	}
	dir, err := newStaging()
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	configDir, err := os.MkdirTemp("", "tuneformer-tfrc-") // kept out of staging, which gets saved
	if err != nil {
		return err
	}
	defer os.RemoveAll(configDir)
	choice, err := chooseProvider(o.providerExplicit, src, target, configDir)
	if err != nil {
		return err
	}
	src = choice.Src
	logf("%s", choice.Why)
	u.Step(src.IsFork() || o.providerExplicit, choice.Why)
	report := Report{Started: time.Now(), Provider: src, DryRun: o.dryRun}
	only, err := parseResources(o.resources, src)
	if err != nil {
		return err
	}
	tfBin := ""
	if !o.dryRun {
		if tfBin, err = findTerraform(o.terraformPath); err != nil {
			return err
		}
	}
	creds, err := LoadCredentials(u.tty)
	if err != nil {
		return err
	}
	// from here until the save question, keys do nothing (Ctrl-C still cancels); see terminput.go
	holdKeys()

	sp := u.StartSpinner("Signing in to Microsoft Graph")
	sp.Detail("waiting for login.microsoftonline.com to issue a token for app " + creds.ClientID)
	g, err := NewGraphClient(ctx, creds)
	sp.Stop()
	if err != nil {
		return err
	}
	u.Step(true, fmt.Sprintf("Signed in to tenant %s as app %s (%d Graph permissions)", creds.TenantID, creds.ClientID, len(g.Roles())))

	types := SelectTypes(src.IsFork(), only)
	sp = u.StartSpinner("Looking for Intune objects")
	g.OnRead = func(what string) { sp.Detail("reading " + what + " from Microsoft Graph") }
	objects, results := Discover(ctx, g, types, func(done, total int, label string) {
		sp.Update("Looking for "+label, done, total)
	})
	sp.Stop()
	g.OnRead = nil
	report.Types = results
	failed := 0
	for _, r := range results {
		if r.Err != nil {
			failed++
		}
	}
	found := fmt.Sprintf("Found %s objects in %d resource types", num(len(objects)), len(types))
	if failed > 0 {
		found += fmt.Sprintf(" (%d %s couldn't be read, see the report)", failed, plural(failed, "type", "types"))
	}
	u.Step(failed == 0, found)
	if len(objects) == 0 {
		return errors.New("Nothing to export: no Intune objects were found")
	}

	if o.dryRun {
		if err := WriteProject(dir, src, objects); err != nil {
			return err
		}
		report.Export.Objects = objects
		names, err := SplitImports(dir, objects)
		if err != nil {
			return err
		}
		report.Post.ImportFiles = names
		u.Step(true, fmt.Sprintf("Wrote provider.tf and %d import files (dry run, so Terraform wasn't started)", len(names)))
		return finish(u, o, report, dir, target, replacing)
	}

	env := creds.Env()
	if choice.Config != "" {
		env = withDefaultEnv(env, cliConfigEnv, choice.Config)
	}
	if !o.keepSecrets {
		// Encrypted custom OMA values can only be read back with a ReadWrite permission; tuneformer redacts them anyway,
		// so the provider is told not to decrypt them and a read-only app registration is enough.
		env = withDefaultEnv(env, skipOMADecryptionEnv, "1")
	}
	tf := Terraform{Bin: tfBin, Dir: dir, Env: env, Debug: o.debug}
	tf.OnRun = func(args []string) { sp.Detail(commandDetail(args)) }
	sp = u.StartSpinner("Generating the configuration")
	res, err := Export(ctx, tf, src, objects, func(msg string, cur, total int) { sp.Update(msg, cur, total) })
	sp.Stop()
	report.Export = res
	if err != nil {
		return err
	}
	generated := fmt.Sprintf("Generated the configuration for all %s objects", num(len(res.Objects)))
	if len(res.Dropped) > 0 {
		generated = fmt.Sprintf("Generated the configuration for %s of %s objects (%d left out, see the report)",
			num(len(res.Objects)), num(len(res.Objects)+len(res.Dropped)), len(res.Dropped))
	}
	u.Step(len(res.Dropped) == 0, generated)

	schemas, err := tf.Schemas(ctx)
	if err != nil {
		u.Step(false, "Couldn't read the provider schema, so missing required values were left empty: "+firstLine(err.Error()))
	}
	post, err := PostProcess(dir, res.Objects, PostOptions{KeepSecrets: o.keepSecrets, Schemas: schemas})
	report.Post = post
	if err != nil {
		return err
	}
	if post.ImportFiles, err = SplitImports(dir, res.Objects); err != nil {
		return err
	}
	report.Post = post
	u.Step(true, fmt.Sprintf("Wrote %d resource files, each with its import file (%s links between objects, %s empty values removed)",
		len(post.Files), num(post.References), num(post.NullsGone)))
	if len(post.Placeholders) > 0 {
		u.Step(false, fmt.Sprintf("Filled %s required %s that Intune doesn't return with placeholders (listed in the report)",
			num(len(post.Placeholders)), plural(len(post.Placeholders), "value", "values")))
	}

	sp = u.StartSpinner("Comparing the export with Intune (terraform plan)")
	if changes, err := tf.PlanChanges(ctx, configDir); err != nil {
		sp.Stop()
		if ctx.Err() != nil {
			return err
		}
		logf("%v", err)
		u.Step(false, "Couldn't plan the finished export, so it wasn't compared with Intune: "+firstLine(err.Error()))
	} else {
		report.Restored, report.Drift, err = ReconcileDrift(dir, changes)
		sp.Stop()
		if err != nil {
			return err
		}
		logf("plan of the export: %d resources with changes, %d empty values put back, %d still changing", len(changes), report.Restored, len(report.Drift))
		compared := "The export matches Intune: the first plan only imports"
		if len(report.Drift) > 0 {
			compared = fmt.Sprintf("The first plan would still change %d imported %s (see the report)", len(report.Drift), plural(len(report.Drift), "object", "objects"))
		}
		if report.Restored > 0 {
			compared += fmt.Sprintf("; %s empty %s put back that terraform had dropped", num(report.Restored), plural(report.Restored, "value", "values"))
		}
		u.Step(len(report.Drift) == 0, compared)
	}

	sp = u.StartSpinner("Checking the configuration (terraform validate)")
	if err := tf.Format(ctx); err != nil { // cosmetic: an unformatted export is still valid
		logf("%v", err)
	}
	report.Validate = tf.Validate(ctx)
	sp.Stop()
	validated := "Configuration check passed (terraform validate)"
	if n := len(report.Validate); n > 0 {
		validated = fmt.Sprintf("Configuration check found %d %s to fix by hand (see the report)", n, plural(n, "error", "errors"))
	}
	u.Step(len(report.Validate) == 0, validated)
	return finish(u, o, report, dir, target, replacing)
}

// finish writes the report into staging, shows the inventory, asks before saving (in a terminal, unless -yes) and
// moves the export into target.
func finish(u *UI, o options, report Report, staging, target string, replacing bool) error {
	if err := report.Write(staging); err != nil {
		return err
	}
	report.PrintInventory(u)
	names, err := stagedFiles(staging)
	if err != nil {
		return err
	}
	if u.tty && stdinIsTerminal() && !o.yes && !confirmSave(u, names, target, replacing) {
		return errSaveCancelled
	}
	if err := saveStaged(staging, target, replacing); err != nil {
		return err
	}
	logf("saved %d files to %s", len(names), target)
	report.PrintDone(u, target)
	return nil
}

func parseResources(list string, src ProviderSource) (map[string]bool, error) {
	if strings.TrimSpace(list) == "" {
		return nil, nil
	}
	known := map[string]bool{}
	for _, rt := range SelectTypes(src.IsFork(), nil) {
		known[rt.TfType] = true
	}
	only := map[string]bool{}
	for _, name := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' }) {
		name = strings.TrimPrefix(name, "microsoft365wp_")
		if !known[name] {
			return nil, fmt.Errorf("unknown resource type %q for provider %s (see -list-resources)", name, src.Address)
		}
		only[name] = true
	}
	return only, nil
}

// prepareOutDir only ever uses a fresh folder or one tuneformer wrote before. It refuses any folder holding
// terraform state (local, workspace or backend) or .tf files tuneformer did not write, even with -force, so an
// export can never overwrite or delete a real project's configuration.
func prepareOutDir(out string, force bool) (string, error) {
	dir, entries, err := checkOutDir(out, force)
	if err != nil {
		return "", err
	}
	if entries == nil {
		return dir, os.MkdirAll(dir, 0o755)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tf") {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return "", err
			}
		}
	}
	return dir, nil
}

// checkOutDir applies prepareOutDir's rules without changing anything. It returns the absolute folder and its
// entries (nil when the folder doesn't exist yet).
func checkOutDir(out string, force bool) (string, []os.DirEntry, error) {
	dir, err := filepath.Abs(out)
	if err != nil {
		return "", nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return dir, nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	if reason := notOurs(dir, entries); reason != "" {
		return "", nil, fmt.Errorf("%s %s: tuneformer only writes to a fresh folder or one it exported to before", dir, reason)
	}
	if len(entries) > 0 && !force {
		return "", nil, fmt.Errorf("%s is not empty (use -force to replace an earlier tuneformer export)", dir)
	}
	return dir, append([]os.DirEntry{}, entries...), nil
}

// tuneformerHeaders are the first lines of every .tf file tuneformer writes.
var tuneformerHeaders = []string{"# Written by tuneformer", "# Exported by tuneformer"}

// notOurs explains why dir is not a tuneformer export folder, or returns "" if it is one (or empty).
func notOurs(dir string, entries []os.DirEntry) string {
	for _, e := range entries {
		name := e.Name()
		switch {
		case strings.HasSuffix(name, ".tfstate") || strings.HasSuffix(name, ".tfstate.backup"):
			return "holds terraform state (" + name + ")"
		case name == "terraform.tfstate.d":
			return "holds terraform workspace state"
		case name == ".terraform":
			if _, err := os.Stat(filepath.Join(dir, ".terraform", "terraform.tfstate")); err == nil {
				return "is initialised with a terraform backend"
			}
		case strings.HasSuffix(name, ".tf") || strings.HasSuffix(name, ".tf.json"):
			if !writtenByTuneformer(filepath.Join(dir, name)) {
				return "holds " + name + ", which tuneformer did not write"
			}
		}
	}
	return ""
}

func writtenByTuneformer(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	first, _ := bufio.NewReader(f).ReadString('\n')
	for _, h := range tuneformerHeaders {
		if strings.HasPrefix(first, h) {
			return true
		}
	}
	return false
}

func findTerraform(path string) (string, error) {
	if path == "" {
		path = "terraform"
	}
	p, err := exec.LookPath(path)
	if err != nil {
		return "", fmt.Errorf("terraform not found (install Terraform 1.5+ or pass -terraform-path): %w", err)
	}
	return p, nil
}

func listResources(u *UI, src ProviderSource) {
	byGroup := map[string][]string{}
	var groups []string
	for _, rt := range SelectTypes(src.IsFork(), nil) {
		if _, ok := byGroup[rt.Group]; !ok {
			groups = append(groups, rt.Group)
		}
		name := "microsoft365wp_" + rt.TfType
		if rt.ForkOnly {
			name += u.fg(dimGray, "  (fork)")
		}
		byGroup[rt.Group] = append(byGroup[rt.Group], name)
	}
	fmt.Printf("Exportable with %s:\n", src.Address)
	for _, g := range groups {
		u.Section(g)
		sort.Strings(byGroup[g])
		for _, n := range byGroup[g] {
			fmt.Println("    " + n)
		}
	}
	if !src.IsFork() {
		fmt.Println(u.fg(dimGray, "\n  More types with the local fork build (found in a bin/ folder above the output folder, or set TUNEFORMER_PROVIDER_DIR)."))
	}
}

// menuLoop runs the main menu until the user starts an export (true) or quits (false). Information screens clear
// the terminal and come back to the menu under a still banner.
func menuLoop(u *UI, o *options, src ProviderSource) bool {
	for {
		switch u.Menu() {
		case menuExport:
			fmt.Println()
			return true
		case menuDryRun:
			o.dryRun = true
			fmt.Println()
			return true
		case menuQuit:
			return false
		case menuSetup:
			u.ClearScreen()
			u.ShowSetup()
		case menuTypes:
			u.ClearScreen()
			listResources(u, src)
		}
		u.waitForEnter()
		u.ClearScreen()
		if !o.noSplash {
			u.Banner(displayVersion(version))
		}
	}
}

// num writes n with thousands separators (25433 → 25,433).
func num(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// plural picks the word for n.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// displayVersion puts a "v" before release numbers (0.1.0 → v0.1.0) but not before a commit id or "dev".
func displayVersion(v string) string {
	if v != "" && v[0] >= '0' && v[0] <= '9' {
		return "v" + v
	}
	return v
}
