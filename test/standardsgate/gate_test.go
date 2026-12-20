package standardsgate

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

type manifest struct {
	Tiers  []tier   `json:"tiers"`
	Policy []policy `json:"policy"`
}

type tier struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Scope    string   `json:"scope"`
	Claim    string   `json:"claim"`
	Requires []string `json:"requires"`
	Gates    []gate   `json:"gates"`
}

type gate struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Cmd          string `json:"cmd"`
	Manual       bool   `json:"manual"`
	EvidencePath string `json:"evidence_path"`
	External     bool   `json:"external"`
	TimeoutS     int    `json:"timeout_s"`
}

type policy struct {
	ID          string  `json:"id"`
	File        string  `json:"file"`
	Pointer     string  `json:"pointer"`
	Regex       string  `json:"regex"`
	Direction   string  `json:"direction"`
	Value       float64 `json:"value"`
	RecordedKey string  `json:"recorded_key"`
}

type status struct {
	Tiers  map[string]tierStatus  `json:"tiers"`
	Policy map[string]policyState `json:"policy"`
}

type tierStatus struct {
	State       string `json:"state"`
	Commit      string `json:"commit"`
	Report      string `json:"report"`
	ReportSHA   string `json:"report_sha256"`
	StaleReason string `json:"stale_reason"`
}

type policyState struct {
	SHA256 string             `json:"sha256"`
	Values map[string]float64 `json:"values"`
}

var allowedStates = map[string]bool{
	"unmeasured":  true,
	"provisional": true,
	"closed":      true,
	"regressed":   true,
	"stale":       true,
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

func loadManifest(t *testing.T) (string, manifest) {
	t.Helper()
	root := repoRoot(t)
	path := filepath.Join(root, "docs", "standards", "tiers.v1.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return root, m
}

func loadStatus(t *testing.T, root string) status {
	t.Helper()
	path := filepath.Join(root, "docs", "standards", "status.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var s status
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return s
}

func TestLadderIsCumulativeAndNamespaced(t *testing.T) {
	_, m := loadManifest(t)
	if len(m.Tiers) < 2 {
		t.Fatalf("ladder has %d tiers, want a cumulative ladder", len(m.Tiers))
	}
	seenGates := map[string]bool{}
	for i, tier := range m.Tiers {
		want := "T" + strconv.Itoa(i)
		if tier.ID != want {
			t.Fatalf("tier %d is %q, want contiguous id %q", i, tier.ID, want)
		}
		var wantRequires []string
		if i > 0 {
			wantRequires = []string{m.Tiers[i-1].ID}
		}
		if len(tier.Requires) != len(wantRequires) {
			t.Fatalf("%s requires %v, want %v", tier.ID, tier.Requires, wantRequires)
		}
		for j, req := range tier.Requires {
			if req != wantRequires[j] {
				t.Fatalf("%s requires %v, want %v", tier.ID, tier.Requires, wantRequires)
			}
		}
		for _, field := range []string{"name", "scope", "claim"} {
			if strings.TrimSpace(fieldValue(tier, field)) == "" {
				t.Fatalf("%s has an empty %s", tier.ID, field)
			}
		}
		if len(tier.Gates) == 0 {
			t.Fatalf("%s has no gates", tier.ID)
		}
		for _, gate := range tier.Gates {
			if !strings.HasPrefix(gate.ID, tier.ID+"-") {
				t.Fatalf("%s gate id %q is not namespaced", tier.ID, gate.ID)
			}
			if seenGates[gate.ID] {
				t.Fatalf("duplicate gate id %q", gate.ID)
			}
			seenGates[gate.ID] = true
			if strings.TrimSpace(gate.Title) == "" {
				t.Fatalf("%s has no title", gate.ID)
			}
			if gate.Manual == (strings.TrimSpace(gate.Cmd) != "") {
				t.Fatalf("%s must declare exactly one of cmd or manual", gate.ID)
			}
			if gate.Manual && strings.TrimSpace(gate.EvidencePath) == "" {
				t.Fatalf("%s is manual without evidence_path", gate.ID)
			}
			if !gate.Manual && gate.TimeoutS <= 0 {
				t.Fatalf("%s needs a positive timeout_s", gate.ID)
			}
		}
	}
}

func fieldValue(tier tier, field string) string {
	switch field {
	case "name":
		return tier.Name
	case "scope":
		return tier.Scope
	case "claim":
		return tier.Claim
	}
	return ""
}

func TestStatusCoversEveryTierAndEvidence(t *testing.T) {
	root, m := loadManifest(t)
	s := loadStatus(t, root)
	if len(s.Tiers) != len(m.Tiers) {
		t.Fatalf("status has %d tiers, manifest has %d", len(s.Tiers), len(m.Tiers))
	}
	for _, tier := range m.Tiers {
		entry, ok := s.Tiers[tier.ID]
		if !ok {
			t.Fatalf("status is missing %s", tier.ID)
		}
		if !allowedStates[entry.State] {
			t.Fatalf("%s state %q is not allowed", tier.ID, entry.State)
		}
		if entry.Report == "" {
			continue
		}
		path := filepath.Join(root, entry.Report)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s report %s: %v", tier.ID, entry.Report, err)
		}
		sum := sha256.Sum256(data)
		if entry.ReportSHA == "" {
			t.Fatalf("%s report has no recorded digest", tier.ID)
		}
		if got := hex.EncodeToString(sum[:]); got != entry.ReportSHA {
			t.Fatalf("%s report digest %s, want %s", tier.ID, got, entry.ReportSHA)
		}
		var report struct {
			Tier  string `json:"tier"`
			State string `json:"state"`
		}
		if err := json.Unmarshal(data, &report); err != nil {
			t.Fatalf("%s report is not JSON: %v", tier.ID, err)
		}
		if report.Tier != tier.ID {
			t.Fatalf("%s report belongs to %s", tier.ID, report.Tier)
		}
		if report.State != entry.State {
			t.Fatalf("%s status says %s, report says %s", tier.ID, entry.State, report.State)
		}
	}
	for id := range s.Tiers {
		if _, ok := findTier(m, id); !ok {
			t.Fatalf("status has unknown tier %s", id)
		}
	}
}

func findTier(m manifest, id string) (tier, bool) {
	for _, tier := range m.Tiers {
		if tier.ID == id {
			return tier, true
		}
	}
	return tier{}, false
}

func TestPolicyThresholdsCannotRegress(t *testing.T) {
	root, m := loadManifest(t)
	s := loadStatus(t, root)
	if len(m.Policy) == 0 {
		t.Fatal("manifest declares no protected policy thresholds")
	}
	for _, p := range m.Policy {
		path := filepath.Join(root, p.File)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("policy %s: read %s: %v", p.ID, p.File, err)
		}
		value := resolvePolicyValue(t, p, data)
		switch p.Direction {
		case "min":
			if value < p.Value {
				t.Fatalf("policy %s is %v, below the protected minimum %v", p.ID, value, p.Value)
			}
		case "max":
			if value > p.Value {
				t.Fatalf("policy %s is %v, above the protected maximum %v", p.ID, value, p.Value)
			}
		default:
			t.Fatalf("policy %s has direction %q", p.ID, p.Direction)
		}
		recorded := s.Policy[p.File].Values
		before, ok := recorded[p.RecordedKey]
		if !ok {
			continue
		}
		if p.Direction == "min" && value < before {
			t.Fatalf("policy %s fell from the recorded %v to %v", p.ID, before, value)
		}
		if p.Direction == "max" && value > before {
			t.Fatalf("policy %s rose from the recorded %v to %v", p.ID, before, value)
		}
	}
}

func resolvePolicyValue(t *testing.T, p policy, data []byte) float64 {
	t.Helper()
	if strings.TrimSpace(p.Regex) != "" {
		match := regexp.MustCompile(p.Regex).FindSubmatch(data)
		if match == nil {
			t.Fatalf("policy %s: regex %q did not match %s", p.ID, p.Regex, p.File)
		}
		value, err := strconv.ParseFloat(string(match[1]), 64)
		if err != nil {
			t.Fatalf("policy %s: parse %q: %v", p.ID, match[1], err)
		}
		return value
	}
	if !strings.HasPrefix(p.Pointer, "/") {
		t.Fatalf("policy %s: pointer %q must start with /", p.ID, p.Pointer)
	}
	var node any
	if err := json.Unmarshal(data, &node); err != nil {
		t.Fatalf("policy %s: parse %s: %v", p.ID, p.File, err)
	}
	for _, part := range strings.Split(strings.TrimPrefix(p.Pointer, "/"), "/") {
		object, ok := node.(map[string]any)
		if !ok {
			t.Fatalf("policy %s: %q is not an object", p.ID, p.Pointer)
		}
		node, ok = object[part]
		if !ok {
			t.Fatalf("policy %s: %q missing from %s", p.ID, p.Pointer, p.File)
		}
	}
	value, ok := node.(float64)
	if !ok {
		t.Fatalf("policy %s: %q is not a number", p.ID, p.Pointer)
	}
	return value
}

func runGate(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	root := repoRoot(t)
	script := filepath.Join(root, "scripts", "standards-gate.py")
	cmd := exec.Command("python3", append([]string{script}, args...)...)
	cmd.Dir = root
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("run standards-gate.py: %v", err)
		}
		code = exit.ExitCode()
	}
	return code, stdout.String(), stderr.String()
}

func TestRunnerListsTheSameLadder(t *testing.T) {
	_, m := loadManifest(t)
	code, stdout, stderr := runGate(t, "list", "--json")
	if code != 0 {
		t.Fatalf("list --json exited %d: %s", code, stderr)
	}
	var listed manifest
	if err := json.Unmarshal([]byte(stdout), &listed); err != nil {
		t.Fatalf("list --json is not JSON: %v", err)
	}
	if len(listed.Tiers) != len(m.Tiers) {
		t.Fatalf("runner lists %d tiers, manifest has %d", len(listed.Tiers), len(m.Tiers))
	}
	for i, tier := range m.Tiers {
		if listed.Tiers[i].ID != tier.ID {
			t.Fatalf("runner tier %d is %s, want %s", i, listed.Tiers[i].ID, tier.ID)
		}
		if len(listed.Tiers[i].Gates) != len(tier.Gates) {
			t.Fatalf("%s: runner lists %d gates, manifest has %d",
				tier.ID, len(listed.Tiers[i].Gates), len(tier.Gates))
		}
	}
}

func TestRunnerCheckIsGreen(t *testing.T) {
	code, stdout, stderr := runGate(t, "check")
	if code != 0 {
		t.Fatalf("check exited %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if !strings.Contains(stdout, "standards ladder: OK") {
		t.Fatalf("check did not print its green marker: %q", stdout)
	}
}

func writeFixture(t *testing.T, dir string, st map[string]any) (string, string) {
	t.Helper()
	tiersPath := filepath.Join(dir, "tiers.json")
	statusPath := filepath.Join(dir, "status.json")
	manifest := map[string]any{
		"schema": 1,
		"tiers": []any{
			map[string]any{
				"id": "T0", "name": "floor", "scope": "test", "claim": "test",
				"requires": []string{},
				"gates": []any{map[string]any{
					"id": "T0-G1", "title": "always passes", "cmd": "true",
					"timeout_s": 30,
				}},
			},
			map[string]any{
				"id": "T1", "name": "next", "scope": "test", "claim": "test",
				"requires": []string{"T0"},
				"gates": []any{map[string]any{
					"id": "T1-G1", "title": "always passes", "cmd": "true",
					"timeout_s": 30,
				}},
			},
		},
		"policy": []any{},
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal fixture manifest: %v", err)
	}
	if err := os.WriteFile(tiersPath, data, 0o644); err != nil {
		t.Fatalf("write fixture manifest: %v", err)
	}
	status := map[string]any{"schema": 1, "policy": map[string]any{}, "tiers": st}
	data, err = json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal fixture status: %v", err)
	}
	if err := os.WriteFile(statusPath, data, 0o644); err != nil {
		t.Fatalf("write fixture status: %v", err)
	}
	return tiersPath, statusPath
}

func TestRunnerRefusesTierAboveUnmeasuredPrerequisite(t *testing.T) {
	dir := t.TempDir()
	tiersPath, statusPath := writeFixture(t, dir, map[string]any{
		"T0": map[string]any{"state": "unmeasured"},
		"T1": map[string]any{"state": "unmeasured"},
	})
	code, _, stderr := runGate(t, "--tiers", tiersPath, "--status", statusPath,
		"plan", "T1")
	if code != 2 {
		t.Fatalf("plan T1 exited %d, want refusal 2: %s", code, stderr)
	}
	if !strings.Contains(stderr, "T0 is unmeasured") {
		t.Fatalf("refusal did not name the blocking tier: %s", stderr)
	}
}

func TestRunnerPlansTierWhosePrerequisiteIsClosed(t *testing.T) {
	dir := t.TempDir()
	tiersPath, statusPath := writeFixture(t, dir, map[string]any{
		"T0": map[string]any{"state": "closed", "commit": "0123456789abcdef"},
		"T1": map[string]any{"state": "unmeasured"},
	})
	code, stdout, stderr := runGate(t, "--tiers", tiersPath, "--status", statusPath,
		"plan", "T1")
	if code != 0 {
		t.Fatalf("plan T1 exited %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "T1-G1") {
		t.Fatalf("plan did not print the T1 gates: %s", stdout)
	}
}

func TestRunGatesMatchAtLeastOneTest(t *testing.T) {
	root, m := loadManifest(t)
	runPattern := regexp.MustCompile(`-run\s+'([^']+)'`)
	for _, tier := range m.Tiers {
		for _, gate := range tier.Gates {
			if gate.Manual || strings.Contains(gate.Cmd, "-fuzz") {
				continue
			}
			match := runPattern.FindStringSubmatch(gate.Cmd)
			if match == nil {
				continue
			}
			pattern := match[1]
			packages := gatePackages(gate.Cmd)
			if len(packages) == 0 {
				t.Fatalf("%s: -run without a package argument", gate.ID)
			}
			total := 0
			perPackage := make([]string, 0, len(packages))
			for _, pkg := range packages {
				cmd := exec.Command("go", "test", "-list", pattern, pkg)
				cmd.Dir = root
				output, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s: go test -list %q %s: %v\n%s", gate.ID, pattern, pkg, err, output)
				}
				count := 0
				for _, line := range strings.Split(string(output), "\n") {
					if strings.HasPrefix(line, "Test") {
						count++
					}
				}
				total += count
				perPackage = append(perPackage, pkg+"="+strconv.Itoa(count))
			}
			if total == 0 {
				t.Fatalf("%s: -run %q matches no test (%s); the gate would pass vacuously",
					gate.ID, pattern, strings.Join(perPackage, ", "))
			}
		}
	}
}

func gatePackages(cmd string) []string {
	var packages []string
	for _, field := range strings.Fields(cmd) {
		if strings.HasPrefix(field, "./") {
			packages = append(packages, field)
		}
	}
	return packages
}

func TestRunnerMintsReportWithEnvironment(t *testing.T) {
	dir := t.TempDir()
	tiersPath, statusPath := writeFixture(t, dir, map[string]any{
		"T0": map[string]any{"state": "unmeasured"},
		"T1": map[string]any{"state": "unmeasured"},
	})
	artifacts := filepath.Join(dir, "artifacts")
	reports := filepath.Join(dir, "reports")
	code, stdout, stderr := runGate(t,
		"--tiers", tiersPath, "--status", statusPath,
		"--artifacts", artifacts, "--reports", reports,
		"run", "T0", "--allow-dirty")
	if code != 0 {
		t.Fatalf("run T0 exited %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	matches, err := filepath.Glob(filepath.Join(reports, "T0", "*.json"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("reports: %v (err %v), want exactly one", matches, err)
	}
	data, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var report struct {
		State         string `json:"state"`
		MetadataDirty bool   `json:"metadata_dirty"`
		Environment   struct {
			Go   string `json:"go"`
			Goja string `json:"goja"`
		} `json:"environment"`
		Gates []struct {
			ID    string `json:"id"`
			State string `json:"state"`
		} `json:"gates"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("parse report: %v", err)
	}
	if report.State != "closed" && report.State != "provisional" {
		t.Fatalf("state = %q, want closed or provisional", report.State)
	}
	if report.Environment.Go == "" {
		t.Fatal("report has no environment.go")
	}
	if !strings.HasPrefix(report.Environment.Goja, "v") {
		t.Fatalf("environment.goja = %q, want the goja module version", report.Environment.Goja)
	}
	if len(report.Gates) != 1 || report.Gates[0].State != "passed" {
		t.Fatalf("gates = %+v, want one passed gate", report.Gates)
	}
}

func TestRunnerRefusesLoweredRatchet(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "policy.json")
	if err := os.WriteFile(policyPath, []byte("{\"floor\": 10}\n"), 0o644); err != nil {
		t.Fatalf("write policy: %v", err)
	}
	digest := sha256.Sum256([]byte("{\"floor\": 10}\n"))
	tiersPath := filepath.Join(dir, "tiers.json")
	statusPath := filepath.Join(dir, "status.json")
	manifest := map[string]any{
		"schema": 1,
		"tiers": []any{map[string]any{
			"id": "T0", "name": "floor", "scope": "test", "claim": "test",
			"requires": []string{},
			"gates": []any{map[string]any{
				"id": "T0-G1", "title": "always passes", "cmd": "true", "timeout_s": 30,
			}},
		}},
		"policy": []any{map[string]any{
			"id": "floor", "file": policyPath, "pointer": "/floor",
			"direction": "min", "value": 5, "recorded_key": "floor",
		}},
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if err := os.WriteFile(tiersPath, data, 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	state := map[string]any{
		"schema": 1,
		"tiers":  map[string]any{"T0": map[string]any{"state": "unmeasured"}},
		"policy": map[string]any{
			policyPath: map[string]any{
				"sha256": hex.EncodeToString(digest[:]),
				"values": map[string]float64{"floor": 20},
			},
		},
	}
	data, err = json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	if err := os.WriteFile(statusPath, data, 0o644); err != nil {
		t.Fatalf("write status: %v", err)
	}
	code, _, stderr := runGate(t, "--tiers", tiersPath, "--status", statusPath, "plan", "T0")
	if code != 2 {
		t.Fatalf("plan T0 exited %d, want refusal 2: %s", code, stderr)
	}
	if !strings.Contains(stderr, "ratchet fell") {
		t.Fatalf("refusal did not name the ratchet: %s", stderr)
	}
}
