package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const generatedFile = "generated.tf"

// Terraform runs the only terraform commands tuneformer needs: init, plan (with config generation), fmt (on the
// export's own files) and validate. It never runs apply, import or any state-changing command.
type Terraform struct {
	Bin   string
	Dir   string
	Env   []string // full environment for the child process, including ARM_* credentials
	Debug bool
	// OnRun, when set, hears which terraform command starts, for the progress display.
	OnRun func(args []string)
}

// commandDetail explains a running terraform command in plain words.
func commandDetail(args []string) string {
	switch args[0] {
	case "init":
		return "terraform init: setting up the provider (a first run downloads it)"
	case "plan":
		return "terraform plan: the provider reads each object from Intune (large tenants take minutes)"
	case "providers":
		return "terraform providers schema: reading which arguments each resource type requires"
	case "validate":
		return "terraform validate: checking every generated file against the provider's schema"
	case "fmt":
		return "terraform fmt: lining up the generated files"
	case "show":
		return "terraform show: reading which values the first plan would change"
	}
	return "terraform " + args[0]
}

// skipOMADecryptionEnv tells the provider (v0.18.3 and later) not to call getOmaSettingPlainTextValue, which needs
// DeviceManagementConfiguration.ReadWrite.All even for a plan.
const skipOMADecryptionEnv = "TF_M365WP_SKIP_OMA_SETTING_SECRET_DECRYPTION"

// withDefaultEnv adds key=value to env unless the caller already set key.
func withDefaultEnv(env []string, key, value string) []string {
	for _, kv := range env {
		if strings.HasPrefix(kv, key+"=") {
			return env
		}
	}
	return append(append([]string(nil), env...), key+"="+value)
}

var allowedCommands = map[string]bool{"init": true, "plan": true, "validate": true, "version": true, "providers": true, "fmt": true, "show": true}

func (t Terraform) run(ctx context.Context, args ...string) ([]byte, error) {
	if len(args) == 0 || !allowedCommands[args[0]] {
		return nil, fmt.Errorf("tuneformer never runs terraform %v", args)
	}
	if t.OnRun != nil {
		t.OnRun(args)
	}
	cmd := exec.CommandContext(ctx, t.Bin, args...)
	cmd.Dir = t.Dir
	cmd.Env = append(append([]string(nil), t.Env...), "TF_IN_AUTOMATION=1", "TF_INPUT=0")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	started := time.Now()
	err := cmd.Run()
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	logf("terraform %s: exit code %d in %s", strings.Join(args, " "), code, time.Since(started).Round(time.Millisecond))
	if err != nil && code != 0 && !strings.Contains(strings.Join(args, " "), "-json") {
		logf("terraform %s output (last lines):\n%s", args[0], tail(out.Bytes(), 15))
	}
	if t.Debug && args[0] != "show" { // show -json of a plan holds every value terraform read, secrets included
		_ = os.WriteFile(filepath.Join(t.Dir, ".tuneformer-"+args[0]+".log"), out.Bytes(), 0o600)
	}
	return out.Bytes(), err
}

// Init runs terraform init (a dev override build is used as is; init then only warns).
func (t Terraform) Init(ctx context.Context) error {
	out, err := t.run(ctx, "init", "-no-color", "-input=false")
	if err != nil {
		return fmt.Errorf("terraform init failed:\n%s", tail(out, 20))
	}
	return nil
}

// Diagnostic is one error from terraform plan -json.
type Diagnostic struct {
	Summary string
	Detail  string
	Address string
	File    string
	Line    int
}

// Plan runs terraform plan -generate-config-out and returns its error diagnostics. It writes no state and
// changes nothing in Intune: a plan with import blocks only reads the objects.
func (t Terraform) Plan(ctx context.Context) ([]Diagnostic, error) {
	_ = os.Remove(filepath.Join(t.Dir, generatedFile)) // terraform refuses to overwrite it
	out, runErr := t.run(ctx, "plan", "-json", "-input=false", "-lock=false", "-refresh=true",
		"-generate-config-out="+generatedFile)
	diags := parseDiagnostics(out)
	logDiagnostics("plan", diags)
	if runErr != nil && len(diags) == 0 {
		return nil, fmt.Errorf("terraform plan failed:\n%s", tail(out, 20))
	}
	return diags, nil
}

// logDiagnostics records terraform's errors, one line each, for troubleshooting.
func logDiagnostics(command string, diags []Diagnostic) {
	for _, d := range diags {
		where := d.Address
		if d.File != "" {
			where = strings.TrimSpace(fmt.Sprintf("%s %s:%d", where, filepath.Base(d.File), d.Line))
		}
		detail := firstLine(d.Detail)
		if len(detail) > 200 {
			detail = detail[:200] + "…"
		}
		logf("terraform %s error: %s [%s] %s", command, d.Summary, where, detail)
	}
}

// Schemas reads the provider's resource schemas (`terraform providers schema -json`, which only reads).
func (t Terraform) Schemas(ctx context.Context) (map[string]resourceSchema, error) {
	out, err := t.run(ctx, "providers", "schema", "-json")
	if err != nil {
		return nil, fmt.Errorf("terraform providers schema failed:\n%s", tail(out, 10))
	}
	return parseSchemas(out)
}

// Format lines up the export's files after post-processing removed lines (terraform fmt, in Dir only).
func (t Terraform) Format(ctx context.Context) error {
	out, err := t.run(ctx, "fmt", "-no-color", "-list=false")
	if err != nil {
		return fmt.Errorf("terraform fmt failed:\n%s", tail(out, 10))
	}
	return nil
}

// Validate runs terraform validate -json on the finished project and returns its errors.
func (t Terraform) Validate(ctx context.Context) []Diagnostic {
	out, _ := t.run(ctx, "validate", "-json", "-no-color")
	var v struct {
		Diagnostics []rawDiag `json:"diagnostics"`
	}
	_ = json.Unmarshal(out, &v)
	var diags []Diagnostic
	for _, d := range v.Diagnostics {
		if d.Severity == "error" {
			diags = append(diags, d.toDiagnostic())
		}
	}
	diags = uniqueDiagnostics(diags)
	logDiagnostics("validate", diags)
	return diags
}

// uniqueDiagnostics drops repeats: a validator reports the same error once for every path it checks.
func uniqueDiagnostics(diags []Diagnostic) []Diagnostic {
	seen := map[Diagnostic]bool{}
	var out []Diagnostic
	for _, d := range diags {
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

type rawDiag struct {
	Severity string `json:"severity"`
	Summary  string `json:"summary"`
	Detail   string `json:"detail"`
	Address  string `json:"address"`
	Range    struct {
		Filename string `json:"filename"`
		Start    struct {
			Line int `json:"line"`
		} `json:"start"`
	} `json:"range"`
}

func (d rawDiag) toDiagnostic() Diagnostic {
	return Diagnostic{Summary: d.Summary, Detail: d.Detail, Address: d.Address, File: d.Range.Filename, Line: d.Range.Start.Line}
}

func parseDiagnostics(out []byte) []Diagnostic {
	var diags []Diagnostic
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		var line struct {
			Type       string  `json:"type"`
			Diagnostic rawDiag `json:"diagnostic"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil || line.Type != "diagnostic" || line.Diagnostic.Severity != "error" {
			continue
		}
		diags = append(diags, line.Diagnostic.toDiagnostic())
	}
	return uniqueDiagnostics(diags)
}

func tail(out []byte, n int) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
