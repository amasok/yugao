package mcpserver

import (
	"cmp"
	"encoding/json"
	"slices"
	"sort"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// omittedMark is what leaving a plan's body out adds to the JSON.
const omittedMark = `,"body_omitted":true`

// fitThreads is ths with as few plans' bodies left out as it takes for list_threads' result
// to be at most limit bytes (#259): the largest first, of equal ones the last. A body is
// left out whole and marked (BodyOmitted), never cut: an agent follows a plan accepted, and
// must not take a part of one for the whole. ths itself, not changed, when nothing need be
// left out or when leaving out every body would not do.
func fitThreads(ths []readmodel.Thread, limit int) []readmodel.Thread {
	fits := func(ths []readmodel.Thread) bool {
		_, err := result(readmodel.ThreadsResult{Threads: ths}, limit)
		return err == nil
	}
	if fits(ths) {
		return ths
	}
	type plan struct{ at, size int }
	var plans []plan
	for i, th := range ths {
		if th.Plan == nil {
			continue
		}
		// The body as the JSON has it (a quote is two bytes); one shorter than the mark
		// would only make the result longer.
		b, err := json.Marshal(th.Plan.Body)
		if err == nil && len(b)-len(`""`) > len(omittedMark) {
			plans = append(plans, plan{i, len(b)})
		}
	}
	slices.SortFunc(plans, func(a, b plan) int {
		return cmp.Or(cmp.Compare(b.size, a.size), cmp.Compare(b.at, a.at))
	})
	without := func(n int) []readmodel.Thread {
		out := slices.Clone(ths)
		for _, p := range plans[:n] {
			pl := *out[p.at].Plan
			pl.Body, pl.BodyOmitted = termsafe.TextOf(""), true
			out[p.at].Plan = &pl
		}
		return out
	}
	if !fits(without(len(plans))) {
		return ths
	}
	return without(sort.Search(len(plans), func(n int) bool { return fits(without(n)) }))
}
