package engine

import "fmt"

// Trust is one agent's standing in one zone.
type Trust struct {
	Level       int `json:"level"`
	Streak      int `json:"streak"` // clean deliveries since the last level change
	Deliveries  int `json:"deliveries"`
	Clean       int `json:"clean"`
	Regressions int `json:"regressions"`
}

// TrustChange records one movement on the trust map with its reason.
type TrustChange struct {
	Zone   string `json:"zone"`
	From   int    `json:"from"`
	To     int    `json:"to"`
	Reason string `json:"reason"`
}

// Needed is how many clean deliveries the next level takes (0 at the top).
func Needed(level int, p Policy) int {
	if level >= MaxLevel || level < 0 || level >= len(p.PromoteAfter) {
		return 0
	}
	return p.PromoteAfter[level]
}

// IsClean is a delivery that passed inspection first time with no human
// change request: first-pass yield.
func IsClean(submissions, humanChanges int) bool { return submissions == 1 && humanChanges == 0 }

// OnRecord credits a soaked delivery to every zone it touched. Only clean
// deliveries move the streak; a level rises when the streak reaches the
// policy's threshold for that level.
func OnRecord(t map[string]Trust, zones []string, clean bool, p Policy) []TrustChange {
	var ch []TrustChange
	for _, z := range zones {
		s := t[z]
		s.Deliveries++
		if clean {
			s.Clean++
			s.Streak++
			if n := Needed(s.Level, p); n > 0 && s.Streak >= n {
				from := s.Level
				s.Level++
				s.Streak = 0
				ch = append(ch, TrustChange{z, from, s.Level, fmt.Sprintf("%d clean soaked deliveries", n)})
			}
		}
		t[z] = s
	}
	return ch
}

// OnRegression demotes by two levels in every touched zone: a change that
// escaped is the strongest evidence the factory gets.
func OnRegression(t map[string]Trust, zones []string) []TrustChange {
	return demote(t, zones, 2, "regression after shipping", true)
}

// OnAndon demotes by one level when an agent's own work stopped the line.
func OnAndon(t map[string]Trust, zones []string, reason string) []TrustChange {
	return demote(t, zones, 1, "andon: "+reason, false)
}

func demote(t map[string]Trust, zones []string, by int, reason string, regression bool) []TrustChange {
	var ch []TrustChange
	for _, z := range zones {
		s := t[z]
		from := s.Level
		s.Level = clampLevel(s.Level - by)
		s.Streak = 0
		if regression {
			s.Regressions++
		}
		t[z] = s
		if s.Level != from {
			ch = append(ch, TrustChange{z, from, s.Level, reason})
		}
	}
	return ch
}
