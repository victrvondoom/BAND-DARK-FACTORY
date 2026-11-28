package engine

import (
	"fmt"
	"regexp"
	"strings"
)

// Gate results: code checks every submission and inspection before an order
// moves. Agents never mark their own work as passed.
type GateResult struct {
	Gate     string `json:"gate"`
	Pass     bool   `json:"pass"`
	Severity string `json:"severity"` // info | warn | block
	Detail   string `json:"detail"`
}

// GateNames lists every gate in evaluation order with a short description.
var GateNames = [][2]string{
	{"scope", "Every touched path belongs to a known zone."},
	{"size", "The diff is small enough to review and to trust."},
	{"evidence", "Tests ran, all passed, and an evidence hash is attached."},
	{"secrets", "No credential or private key appears in the change."},
	{"two_key", "The inspector runs on a different vendor than the builder."},
	{"holdout", "Enough hidden scenarios ran and passed."},
	{"verdict", "The inspector passed the change."},
}

// SubmissionFacts is what a builder hands in.
type SubmissionFacts struct {
	TouchedPaths []string
	PlannedPaths []string
	ZonePaths    map[string][]string
	LinesAdded   int
	LinesRemoved int
	TestsRun     int
	TestsPassed  int
	EvidenceHash string
	SHA          string
	Text         string // summary + diff excerpt, scanned for secrets
}

// PreGateOutcome is the decision after a submission.
type PreGateOutcome struct {
	Gates     []GateResult `json:"gates"`
	Pass      bool         `json:"pass"`
	StopLine  bool         `json:"stop_line"` // a secret: pull the andon now
	OutOfPlan int          `json:"out_of_plan"`
	Zones     []string     `json:"zones"`
}

var (
	shaRe      = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
	evidenceRe = regexp.MustCompile(`^(sha256:)?[0-9a-f]{16,128}$`)
	secretRes  = []struct {
		name string
		re   *regexp.Regexp
	}{
		{"AWS access key", regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`)},
		{"private key", regexp.MustCompile(`-----BEGIN (RSA |EC |OPENSSH |DSA |PGP )?PRIVATE KEY`)},
		{"GitHub token", regexp.MustCompile(`\b(ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{36,}\b|\bgithub_pat_[A-Za-z0-9_]{60,}\b`)},
		{"Slack token", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}\b`)},
		{"Stripe live key", regexp.MustCompile(`\b(sk|rk)_live_[A-Za-z0-9]{20,}\b`)},
		{"Anthropic key", regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}\b`)},
		{"OpenAI key", regexp.MustCompile(`\bsk-(proj-)?[A-Za-z0-9]{32,}\b`)},
		{"Google API key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)},
		{"password assignment", regexp.MustCompile(`(?i)\b(password|passwd|secret|api_key|apikey)\s*[:=]\s*["'][^"'\s]{8,}["']`)},
	}
)

// FindSecrets returns the kinds of credential found in text (never the value).
func FindSecrets(text string) []string {
	var out []string
	for _, s := range secretRes {
		if s.re.MatchString(text) {
			out = append(out, s.name)
		}
	}
	return out
}

// PreGates runs scope, size, evidence and secrets on a submission.
func PreGates(s SubmissionFacts, p Policy) PreGateOutcome {
	o := PreGateOutcome{Pass: true}
	add := func(g GateResult) {
		if !g.Pass && g.Severity == "block" {
			o.Pass = false
		}
		o.Gates = append(o.Gates, g)
	}

	zones, unmatched := MatchZones(s.TouchedPaths, s.ZonePaths)
	o.Zones = zones
	planned := map[string]bool{}
	for _, pp := range s.PlannedPaths {
		planned[NormPath(pp)] = true
	}
	for _, tp := range s.TouchedPaths {
		n := NormPath(tp)
		if n == "" || len(planned) == 0 {
			continue
		}
		inPlan := false
		for pp := range planned {
			if n == pp || strings.HasPrefix(n, strings.TrimSuffix(pp, "/")+"/") {
				inPlan = true
				break
			}
		}
		if !inPlan {
			o.OutOfPlan++
		}
	}
	switch {
	case len(s.TouchedPaths) == 0:
		add(GateResult{"scope", false, "block", "no touched paths were reported"})
	case len(unmatched) > 0:
		add(GateResult{"scope", false, "block", fmt.Sprintf("%d path(s) belong to no zone: %s", len(unmatched), strings.Join(firstN(unmatched, 3), ", "))})
	case o.OutOfPlan > 0:
		add(GateResult{"scope", true, "warn", fmt.Sprintf("%d path(s) outside the plan; costs one level of darkness", o.OutOfPlan)})
	default:
		add(GateResult{"scope", true, "info", fmt.Sprintf("%d path(s) in %s", len(s.TouchedPaths), strings.Join(zones, ", "))})
	}

	lines := s.LinesAdded + s.LinesRemoved
	switch {
	case s.LinesAdded < 0 || s.LinesRemoved < 0:
		add(GateResult{"size", false, "block", "line counts cannot be negative"})
	case lines > p.MaxDiffLines:
		add(GateResult{"size", false, "block", fmt.Sprintf("%d lines changed; split it below %d", lines, p.MaxDiffLines)})
	case lines > p.DarkDiffLines:
		add(GateResult{"size", true, "warn", fmt.Sprintf("%d lines changed; over %d costs one level of darkness", lines, p.DarkDiffLines)})
	default:
		add(GateResult{"size", true, "info", fmt.Sprintf("%d lines changed", lines)})
	}

	switch {
	case s.TestsRun <= 0:
		add(GateResult{"evidence", false, "block", "no tests ran"})
	case s.TestsPassed != s.TestsRun:
		add(GateResult{"evidence", false, "block", fmt.Sprintf("%d of %d tests passed", s.TestsPassed, s.TestsRun)})
	case !evidenceRe.MatchString(strings.ToLower(s.EvidenceHash)):
		add(GateResult{"evidence", false, "block", "evidence hash is missing or not a hex digest"})
	case !shaRe.MatchString(strings.ToLower(s.SHA)):
		add(GateResult{"evidence", false, "block", "commit sha is missing or malformed"})
	default:
		add(GateResult{"evidence", true, "info", fmt.Sprintf("%d/%d tests passed, evidence %s", s.TestsPassed, s.TestsRun, short(s.EvidenceHash))})
	}

	if found := FindSecrets(s.Text); len(found) > 0 {
		o.StopLine = true
		add(GateResult{"secrets", false, "block", "possible " + strings.Join(found, ", ") + " in the submission"})
	} else {
		add(GateResult{"secrets", true, "info", "no credentials found"})
	}
	return o
}

// InspectionFacts is what an inspector hands in.
type InspectionFacts struct {
	Verdict         string
	ScenariosRun    int
	ScenariosPassed int
	InspectorVendor string
	BuilderVendor   string
}

// Satisfaction is the share of holdout scenarios that passed.
func Satisfaction(run, passed int) float64 {
	if run <= 0 || passed < 0 {
		return 0
	}
	if passed > run {
		passed = run
	}
	return r2(float64(passed) / float64(run))
}

// PostGates runs two-key, holdout and verdict after an inspection.
func PostGates(i InspectionFacts, p Policy) ([]GateResult, bool) {
	var gs []GateResult
	ok := true
	add := func(g GateResult) {
		if !g.Pass {
			ok = false
		}
		gs = append(gs, g)
	}
	if p.TwoKey && i.InspectorVendor == i.BuilderVendor {
		add(GateResult{"two_key", false, "block", "inspector and builder both run on " + i.BuilderVendor})
	} else {
		add(GateResult{"two_key", true, "info", fmt.Sprintf("built on %s, inspected on %s", i.BuilderVendor, i.InspectorVendor)})
	}
	sat := Satisfaction(i.ScenariosRun, i.ScenariosPassed)
	switch {
	case i.ScenariosRun < p.MinScenarios:
		add(GateResult{"holdout", false, "block", fmt.Sprintf("%d scenario(s) ran; at least %d required", i.ScenariosRun, p.MinScenarios)})
	case i.ScenariosPassed > i.ScenariosRun:
		add(GateResult{"holdout", false, "block", "more scenarios passed than ran"})
	case sat+1e-9 < p.HoldoutThreshold:
		add(GateResult{"holdout", false, "block", fmt.Sprintf("satisfaction %.0f%% is below %.0f%%", sat*100, p.HoldoutThreshold*100)})
	default:
		add(GateResult{"holdout", true, "info", fmt.Sprintf("%d/%d hidden scenarios passed (%.0f%%)", i.ScenariosPassed, i.ScenariosRun, sat*100)})
	}
	if i.Verdict == "pass" {
		add(GateResult{"verdict", true, "info", "inspector passed the change"})
	} else {
		add(GateResult{"verdict", false, "block", "inspector failed the change"})
	}
	return gs, ok
}

func firstN(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func short(h string) string {
	h = strings.TrimPrefix(strings.ToLower(h), "sha256:")
	if len(h) > 12 {
		return h[:12]
	}
	return h
}
