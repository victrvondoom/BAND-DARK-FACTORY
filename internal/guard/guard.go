// Package guard is the hard check behind the ledger: a pull request that
// carries a BAND work order may merge only with a valid attestation for its
// exact head commit. It runs in CI with the shared key and no ledger access.
package guard

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/victrvondoom/band-dark-factory/internal/attest"
)

// PR is the part of a pull request the guard reads.
type PR struct {
	Number   int
	Title    string
	Body     string
	Branch   string
	HeadSHA  string
	Comments []string
}

// Verdict is the outcome of one check.
type Verdict struct {
	Pass    bool     `json:"pass"`
	WO      int      `json:"wo"`
	Reasons []string `json:"reasons,omitempty"`
	Notes   []string `json:"notes,omitempty"`
}

var (
	woRe     = regexp.MustCompile(`(?i)\bband[-_ ]?work[-_ ]?order:\s*WO-(\d+)\b`)
	branchRe = regexp.MustCompile(`(?i)^band/wo-(\d+)\b`)
)

// WorkOrder finds the order a PR claims to deliver (body trailer or branch).
func WorkOrder(pr PR) int {
	if m := woRe.FindStringSubmatch(pr.Body); m != nil {
		return atoi(m[1])
	}
	if m := branchRe.FindStringSubmatch(pr.Branch); m != nil {
		return atoi(m[1])
	}
	return 0
}

// Evaluate checks a PR. A PR that names no work order passes with a note:
// it is human work and goes through ordinary review.
func Evaluate(key []byte, pr PR) Verdict {
	v := Verdict{WO: WorkOrder(pr)}
	if v.WO == 0 {
		v.Pass = true
		v.Notes = append(v.Notes, "No BAND work order named (Band-Work-Order: WO-N or branch band/wo-N); nothing to verify.")
		return v
	}
	tokens := attest.Find(pr.Body + "\n" + strings.Join(pr.Comments, "\n"))
	if len(tokens) == 0 {
		v.Reasons = append(v.Reasons, fmt.Sprintf("WO-%d has no attestation. The ledger issues one when the order clears its gates.", v.WO))
		return v
	}
	var lastErr string
	for _, t := range tokens {
		p, err := attest.Verify(key, t)
		switch {
		case err != nil:
			lastErr = err.Error()
		case p.WO != v.WO:
			lastErr = fmt.Sprintf("attestation is for WO-%d, not WO-%d", p.WO, v.WO)
		case !strings.EqualFold(p.SHA, pr.HeadSHA):
			lastErr = fmt.Sprintf("attestation covers %s but the head is %s; new commits need a new clearance", short(p.SHA), short(pr.HeadSHA))
		default:
			v.Pass = true
			who := "lights-out"
			if p.ClearedBy != "ledger" {
				who = "approved by " + p.ClearedBy
			}
			v.Notes = append(v.Notes, fmt.Sprintf("WO-%d cleared at darkness %d (%s) for %s; gates: %s.", p.WO, p.Darkness, who, short(p.SHA), strings.Join(p.Gates, ", ")))
			return v
		}
	}
	v.Reasons = append(v.Reasons, lastErr)
	return v
}

// Summary renders the verdict as markdown for the CI job summary.
func Summary(pr PR, v Verdict) string {
	var b strings.Builder
	if v.Pass {
		b.WriteString("## BAND guard passed\n\n")
	} else {
		b.WriteString("## BAND guard blocked this PR\n\n")
	}
	fmt.Fprintf(&b, "PR #%d at %s\n", pr.Number, short(pr.HeadSHA))
	for _, r := range v.Reasons {
		fmt.Fprintf(&b, "\n- %s", r)
	}
	for _, n := range v.Notes {
		fmt.Fprintf(&b, "\n- %s", n)
	}
	b.WriteString("\n")
	return b.String()
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
		if n > 1e9 {
			return 0
		}
	}
	return n
}
