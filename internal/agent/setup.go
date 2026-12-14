package agent

import "slices"

type Check struct {
	Name   string
	Loaded bool
	Off    bool
	Items  []string
}

type Setup struct {
	Tools        []Check
	Instructions []Check
	Skills       []Check
}

func (s Setup) clone() Setup {
	return Setup{
		Tools:        cloneChecks(s.Tools),
		Instructions: cloneChecks(s.Instructions),
		Skills:       cloneChecks(s.Skills),
	}
}

func cloneChecks(checks []Check) []Check {
	out := slices.Clone(checks)
	for i := range out {
		out[i].Items = slices.Clone(out[i].Items)
	}
	return out
}
