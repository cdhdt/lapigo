package gen

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// This file is the §8.1 assertion: the keyset predicate List emits costs the
// same on page 10 000 as on page 1 (issue #32).
//
// Two halves. The measuring happens inside the generated module, in the perf
// driver (testdata/drivers/full/store/perf_test.go.txt): it seeds 500 000
// articles, runs the statements List really sends under
// EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON), and prints each plan as one PLAN
// line. The judging happens here, in the generator's own package: parsing the
// plans and applying the thresholds are ordinary functions with unit tests on
// literal EXPLAIN JSON, so a threshold can be moved and its tests fail, which
// is not true of a number buried in a driver that only runs against 500 000
// rows.
//
// THE THRESHOLDS, and why each is there. The spec gives none (issue #32), and
// the obvious one, a ratio between page 10 000 and page 1, is not enough.
// Measured on 500 000 rows, Postgres 17: with no index at all, page 1 and
// page 10 000 both read 7 770 buffers, a ratio of 1.0, so a ratio assertion
// PASSES a table scan. Hence three assertions that cover each other:
//
//   - page-1-buffers: page 1 reads at most 2*(limit+1)+8 buffers. An index
//     seek reads the index path (3 or 4 pages) and at most one heap page per
//     row returned, so limit+1 plus a few; measured 24 for 21 rows. The factor
//     2 and the 8 leave room for a taller index or an extra page per row, and
//     stay two orders of magnitude under the 7 770 of a table scan. This is
//     the assertion that catches a dropped index, and a direction mismatch
//     (Incremental Sort, which reads a whole group of equal sort values: 267).
//   - buffer-ratio: page 10 000 reads at most 2*(page 1)+8 buffers. This is the
//     assertion that catches a predicate the index cannot seek on, such as the
//     equivalent OR-chain (202 284 buffers at depth against 24 on page 1).
//   - rows-removed: rows discarded by a filter or an index recheck, summed over
//     every node and multiplied by its loops. Zero on the unfiltered shape,
//     where nothing may be filtered; on a filtered shape the equality column is
//     an index condition under a custom plan, so one page of slack; under a
//     generic plan the planner may legitimately choose the sort index plus a
//     filter, whose cost does not depend on depth, so the deep page may remove
//     what page 1 removed, doubled, plus one page.
//
// Both plan modes are measured because pgx moves a statement from custom to
// generic plans after five executions, and EXPLAIN with bound parameters is
// always custom: the generic plan is reached through PREPARE and EXECUTE.
//
// THE NEGATIVE CONTROLS. §8.1's own words: a test that cannot fail on the bug
// it exists to catch is worse than no test. The driver therefore also measures
// three broken statements (the OR-chain predicate, the sort indexes dropped,
// a mixed-direction ORDER BY) and this file requires each to be rejected, for
// exactly the assertion that is supposed to catch it.

// perfPageSize is the page size the driver reads: List's default.
const perfPageSize = 20

// perfRows is the number of rows a seeded plan was measured on.
const perfRows = 500000

// planStats is what the thresholds read out of one EXPLAIN plan.
type planStats struct {
	// Buffers is the shared blocks the whole statement touched, in the cache
	// or not: Shared Hit Blocks plus Shared Read Blocks of the root node,
	// which are cumulative over the tree. The planning's own blocks are
	// reported beside the plan, not in it, and are not counted.
	Buffers int64
	// Removed is the rows discarded by a filter or an index recheck, summed
	// over every node, each node's per-loop figure times its loops.
	Removed int64
}

// removedMembers are the EXPLAIN members that count a discarded row.
var removedMembers = []string{
	"Rows Removed by Filter",
	"Rows Removed by Index Recheck",
	"Rows Removed by Join Filter",
}

// parseExplain reads the output of EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON).
//
// JSON and not text: parsing plan text is the fragility §8.1's postmortem
// warns about. A plan that lacks what a threshold needs is an error, never a
// zero: a plan without buffer counts would pass every assertion.
func parseExplain(data []byte) (planStats, error) {
	var top []map[string]any
	if err := json.Unmarshal(data, &top); err != nil {
		return planStats{}, fmt.Errorf("explain output is not JSON: %v", err)
	}
	if len(top) != 1 {
		return planStats{}, fmt.Errorf("explain output has no plan: want one object, got %d", len(top))
	}
	root, ok := top[0]["Plan"].(map[string]any)
	if !ok {
		return planStats{}, fmt.Errorf(`explain output has no "Plan" member`)
	}

	var st planStats
	for _, member := range []string{"Shared Hit Blocks", "Shared Read Blocks"} {
		n, ok := root[member].(float64)
		if !ok {
			return planStats{}, fmt.Errorf("root plan node has no %q: was EXPLAIN run with ANALYZE and BUFFERS?", member)
		}
		st.Buffers += int64(n)
	}
	removed, err := removedRows(root)
	if err != nil {
		return planStats{}, err
	}
	st.Removed = removed
	return st, nil
}

// removedRows is the rows node and everything under it discarded. A figure in
// the JSON is per loop, rounded to an integer: a parallel scan run by three
// processes reports a third of the total and "Actual Loops": 3.
func removedRows(node map[string]any) (int64, error) {
	var total float64
	for _, member := range removedMembers {
		n, ok := node[member].(float64)
		if !ok {
			continue
		}
		loops, ok := node["Actual Loops"].(float64)
		if !ok {
			return 0, fmt.Errorf(`node %q removes rows but has no "Actual Loops": was EXPLAIN run with ANALYZE?`, node["Node Type"])
		}
		total += n * loops
	}
	sum := int64(math.Round(total))
	children, _ := node["Plans"].([]any)
	for _, c := range children {
		child, ok := c.(map[string]any)
		if !ok {
			continue
		}
		n, err := removedRows(child)
		if err != nil {
			return 0, err
		}
		sum += n
	}
	return sum, nil
}

// invarianceShape says which thresholds apply to a pair of plans.
type invarianceShape struct {
	// Asked is the rows the statement asks for: the page size plus the one
	// row the peek reads (spec §7.6).
	Asked int64
	// Filtered is whether the statement has an equality filter.
	Filtered bool
	// Generic is whether the plans are generic ones (PREPARE/EXECUTE under
	// force_generic_plan), not custom.
	Generic bool
}

// invarianceViolation is one threshold a pair of plans crosses.
type invarianceViolation struct {
	Rule   string
	Detail string
}

func (v invarianceViolation) String() string { return v.Rule + ": " + v.Detail }

// Rule names, in the order checkInvariance reports them.
const (
	rulePage1Buffers = "page-1-buffers"
	ruleBufferRatio  = "buffer-ratio"
	ruleRowsRemoved  = "rows-removed"
)

// checkInvariance applies the §8.1 thresholds (see the top of this file for
// why each is what it is) to the plan of page 1 and the plan of a deep page.
// It returns every threshold crossed, in a fixed order, or nil.
func checkInvariance(shape invarianceShape, shallow, deep planStats) []invarianceViolation {
	var vs []invarianceViolation

	anchor := 2*shape.Asked + 8
	if shallow.Buffers > anchor {
		vs = append(vs, invarianceViolation{rulePage1Buffers, fmt.Sprintf(
			"page 1 read %d buffers; the limit for a page of %d rows is %d (2*%d+8)",
			shallow.Buffers, shape.Asked, anchor, shape.Asked)})
	}

	ratio := 2*shallow.Buffers + 8
	if deep.Buffers > ratio {
		vs = append(vs, invarianceViolation{ruleBufferRatio, fmt.Sprintf(
			"the deep page read %d buffers against %d on page 1; the limit is %d (2*%d+8)",
			deep.Buffers, shallow.Buffers, ratio, shallow.Buffers)})
	}

	switch {
	case !shape.Filtered:
		if deep.Removed > 0 {
			vs = append(vs, invarianceViolation{ruleRowsRemoved, fmt.Sprintf(
				"the deep page removed %d rows by filter; an unfiltered keyset seek removes none", deep.Removed)})
		}
	case !shape.Generic:
		if deep.Removed > shape.Asked {
			vs = append(vs, invarianceViolation{ruleRowsRemoved, fmt.Sprintf(
				"the deep page removed %d rows by filter; the limit is %d (one page of %d rows)",
				deep.Removed, shape.Asked, shape.Asked)})
		}
	default:
		limit := 2*shallow.Removed + shape.Asked
		if deep.Removed > limit {
			vs = append(vs, invarianceViolation{ruleRowsRemoved, fmt.Sprintf(
				"the deep page removed %d rows by filter; the limit is %d (2*%d removed on page 1, plus one page of %d rows)",
				deep.Removed, limit, shallow.Removed, shape.Asked)})
		}
	}
	return vs
}

// violatedRules is the names of the rules vs breaks, in order.
func violatedRules(vs []invarianceViolation) []string {
	var out []string
	for _, v := range vs {
		out = append(out, v.Rule)
	}
	return out
}

// planKey names a measured statement: the scenario the driver ran and the
// plan mode ("custom" or "generic").
type planKey struct {
	Scenario string
	Mode     string
}

// planPair is the plans of one statement on page 1 and on a deep page.
type planPair struct {
	Shallow planStats
	Deep    planStats
}

// planLinePrefix starts each line the perf driver prints: PLAN, scenario,
// mode, depth and the plan's JSON on one line, separated by tabs.
const planLinePrefix = "PLAN\t"

// parsePlanLines reads the PLAN lines out of a driver run's output.
func parsePlanLines(out string) (map[planKey]planPair, error) {
	type half struct {
		stats planStats
		seen  bool
	}
	halves := map[planKey]*[2]half{} // [0] shallow, [1] deep
	var keys []planKey
	lines := 0

	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, planLinePrefix) {
			continue
		}
		lines++
		f := strings.SplitN(line, "\t", 5)
		if len(f) != 5 {
			return nil, fmt.Errorf("PLAN line %q has %d fields, want 5", line, len(f))
		}
		scenario, mode, depth := f[1], f[2], f[3]
		if mode != "custom" && mode != "generic" {
			return nil, fmt.Errorf("PLAN line for %q: mode %q is neither \"custom\" nor \"generic\"", scenario, mode)
		}
		slot := 0
		switch depth {
		case "shallow":
		case "deep":
			slot = 1
		default:
			return nil, fmt.Errorf("PLAN line for %q: depth %q is neither \"shallow\" nor \"deep\"", scenario, depth)
		}
		key := planKey{scenario, mode}
		h := halves[key]
		if h == nil {
			h = new([2]half)
			halves[key] = h
			keys = append(keys, key)
		}
		if h[slot].seen {
			return nil, fmt.Errorf("PLAN line for %q %s %s appears twice", scenario, mode, depth)
		}
		st, err := parseExplain([]byte(f[4]))
		if err != nil {
			return nil, fmt.Errorf("PLAN line for %q %s %s: %v", scenario, mode, depth, err)
		}
		h[slot] = half{stats: st, seen: true}
	}
	if lines == 0 {
		return nil, fmt.Errorf("the driver printed no PLAN line")
	}

	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Scenario != keys[j].Scenario {
			return keys[i].Scenario < keys[j].Scenario
		}
		return keys[i].Mode < keys[j].Mode
	})
	pairs := make(map[planKey]planPair, len(keys))
	for _, k := range keys {
		h := halves[k]
		switch {
		case !h[0].seen:
			return nil, fmt.Errorf("%q %s has a deep plan and no shallow one", k.Scenario, k.Mode)
		case !h[1].seen:
			return nil, fmt.Errorf("%q %s has a shallow plan and no deep one", k.Scenario, k.Mode)
		}
		pairs[k] = planPair{Shallow: h[0].stats, Deep: h[1].stats}
	}
	return pairs, nil
}

func TestParseExplain(t *testing.T) {
	cases := []struct {
		name string
		json string
		want planStats
	}{
		{
			name: "an index scan: hits and reads are added",
			json: `[{"Plan": {"Node Type": "Limit", "Actual Loops": 1, "Shared Hit Blocks": 23, "Shared Read Blocks": 1,
				"Plans": [{"Node Type": "Index Scan", "Actual Loops": 1, "Shared Hit Blocks": 23, "Shared Read Blocks": 1}]},
				"Planning": {"Shared Hit Blocks": 51, "Shared Read Blocks": 9}}]`,
			want: planStats{Buffers: 24, Removed: 0},
		},
		{
			name: "the root's blocks count, not the children's, and not the planning's",
			json: `[{"Plan": {"Node Type": "Limit", "Actual Loops": 1, "Shared Hit Blocks": 10, "Shared Read Blocks": 0,
				"Plans": [{"Node Type": "Index Scan", "Actual Loops": 1, "Shared Hit Blocks": 4000, "Shared Read Blocks": 4000}]},
				"Planning": {"Shared Hit Blocks": 51, "Shared Read Blocks": 9}}]`,
			want: planStats{Buffers: 10, Removed: 0},
		},
		{
			name: "rows removed by a filter",
			json: `[{"Plan": {"Node Type": "Limit", "Actual Loops": 1, "Shared Hit Blocks": 202284, "Shared Read Blocks": 0,
				"Plans": [{"Node Type": "Index Scan", "Actual Loops": 1, "Rows Removed by Filter": 199980,
					"Shared Hit Blocks": 202284, "Shared Read Blocks": 0}]}}]`,
			want: planStats{Buffers: 202284, Removed: 199980},
		},
		{
			name: "a parallel plan: removed rows are per loop, and there are three loops",
			json: `[{"Plan": {"Node Type": "Gather", "Actual Loops": 1, "Shared Hit Blocks": 7770, "Shared Read Blocks": 0,
				"Plans": [{"Node Type": "Parallel Seq Scan", "Actual Loops": 3, "Rows Removed by Filter": 66660,
					"Shared Hit Blocks": 2590, "Shared Read Blocks": 0}]}}]`,
			want: planStats{Buffers: 7770, Removed: 199980},
		},
		{
			name: "filters and index rechecks, on every node, each times its own loops",
			json: `[{"Plan": {"Node Type": "Limit", "Actual Loops": 1, "Shared Hit Blocks": 30, "Shared Read Blocks": 5,
				"Plans": [{"Node Type": "Nested Loop", "Actual Loops": 1, "Rows Removed by Filter": 1,
					"Plans": [
						{"Node Type": "Bitmap Heap Scan", "Actual Loops": 2, "Rows Removed by Index Recheck": 5, "Rows Removed by Filter": 7},
						{"Node Type": "Index Scan", "Actual Loops": 0, "Rows Removed by Filter": 1000}
					]}]}}]`,
			want: planStats{Buffers: 35, Removed: 1 + (5+7)*2 + 0},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := parseExplain([]byte(c.json))
			if err != nil {
				t.Fatalf("parseExplain: %v", err)
			}
			if got != c.want {
				t.Errorf("parseExplain = %+v, want %+v", got, c.want)
			}
		})
	}
}

// TestParseExplain_Rejects pins what is refused rather than read as zero: a
// plan without buffer counts would pass every threshold.
func TestParseExplain_Rejects(t *testing.T) {
	cases := []struct {
		name string
		json string
		want string
	}{
		{"not JSON", `Limit (cost=0.42..1.0)`, `explain output is not JSON: invalid character 'L' looking for beginning of value`},
		{"an empty array", `[]`, `explain output has no plan: want one object, got 0`},
		{"two plans", `[{"Plan": {}}, {"Plan": {}}]`, `explain output has no plan: want one object, got 2`},
		{"no Plan member", `[{"Planning": {}}]`, `explain output has no "Plan" member`},
		{
			"no buffer counts: BUFFERS was not asked for",
			`[{"Plan": {"Node Type": "Limit", "Actual Loops": 1}}]`,
			`root plan node has no "Shared Hit Blocks": was EXPLAIN run with ANALYZE and BUFFERS?`,
		},
		{
			"hits but no reads",
			`[{"Plan": {"Node Type": "Limit", "Actual Loops": 1, "Shared Hit Blocks": 3}}]`,
			`root plan node has no "Shared Read Blocks": was EXPLAIN run with ANALYZE and BUFFERS?`,
		},
		{
			"a removal count on a node that has no loop count",
			`[{"Plan": {"Node Type": "Limit", "Shared Hit Blocks": 3, "Shared Read Blocks": 0,
				"Plans": [{"Node Type": "Index Scan", "Rows Removed by Filter": 4}]}}]`,
			`node "Index Scan" removes rows but has no "Actual Loops": was EXPLAIN run with ANALYZE?`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := parseExplain([]byte(c.json))
			if err == nil {
				t.Fatalf("parseExplain accepted %s", c.json)
			}
			if err.Error() != c.want {
				t.Errorf("parseExplain error =\n%s\nwant\n%s", err.Error(), c.want)
			}
		})
	}
}

func TestCheckInvariance(t *testing.T) {
	// A page of 20 asks for 21 rows: the anchor is 2*21+8 = 50.
	const asked = perfPageSize + 1

	custom := invarianceShape{Asked: asked}
	filteredCustom := invarianceShape{Asked: asked, Filtered: true}
	filteredGeneric := invarianceShape{Asked: asked, Filtered: true, Generic: true}

	cases := []struct {
		name          string
		shape         invarianceShape
		shallow, deep planStats
		want          []string // the violations' text, in order
	}{
		{
			name:    "the measured healthy plan",
			shape:   custom,
			shallow: planStats{Buffers: 24}, deep: planStats{Buffers: 24},
		},
		{
			name:    "page 1 exactly at the anchor",
			shape:   custom,
			shallow: planStats{Buffers: 50}, deep: planStats{Buffers: 50},
		},
		{
			name:    "page 1 one buffer over the anchor: the table-scan case a ratio alone passes",
			shape:   custom,
			shallow: planStats{Buffers: 51}, deep: planStats{Buffers: 51},
			want: []string{"page-1-buffers: page 1 read 51 buffers; the limit for a page of 21 rows is 50 (2*21+8)"},
		},
		{
			name:    "the table scan with no index: 7 770 on both pages",
			shape:   custom,
			shallow: planStats{Buffers: 7770}, deep: planStats{Buffers: 7770},
			want: []string{"page-1-buffers: page 1 read 7770 buffers; the limit for a page of 21 rows is 50 (2*21+8)"},
		},
		{
			name:    "the deep page exactly at twice page 1 plus 8",
			shape:   custom,
			shallow: planStats{Buffers: 24}, deep: planStats{Buffers: 56},
		},
		{
			name:    "the deep page one buffer over twice page 1 plus 8",
			shape:   custom,
			shallow: planStats{Buffers: 24}, deep: planStats{Buffers: 57},
			want: []string{"buffer-ratio: the deep page read 57 buffers against 24 on page 1; the limit is 56 (2*24+8)"},
		},
		{
			name:    "the OR-chain: cheap on page 1, 202 284 buffers and 199 980 discarded rows deep",
			shape:   custom,
			shallow: planStats{Buffers: 24}, deep: planStats{Buffers: 202284, Removed: 199980},
			want: []string{
				"buffer-ratio: the deep page read 202284 buffers against 24 on page 1; the limit is 56 (2*24+8)",
				"rows-removed: the deep page removed 199980 rows by filter; an unfiltered keyset seek removes none",
			},
		},
		{
			name:    "a single removed row is already a filter on the unfiltered shape",
			shape:   custom,
			shallow: planStats{Buffers: 24}, deep: planStats{Buffers: 24, Removed: 1},
			want: []string{"rows-removed: the deep page removed 1 rows by filter; an unfiltered keyset seek removes none"},
		},
		{
			name:    "filtered, custom plan: one page of removed rows is allowed",
			shape:   filteredCustom,
			shallow: planStats{Buffers: 24}, deep: planStats{Buffers: 24, Removed: 21},
		},
		{
			name:    "filtered, custom plan: one more is not, whatever page 1 removed",
			shape:   filteredCustom,
			shallow: planStats{Buffers: 24, Removed: 500}, deep: planStats{Buffers: 24, Removed: 22},
			want: []string{"rows-removed: the deep page removed 22 rows by filter; the limit is 21 (one page of 21 rows)"},
		},
		{
			name:    "filtered, generic plan: twice page 1's removals plus one page",
			shape:   filteredGeneric,
			shallow: planStats{Buffers: 24, Removed: 3}, deep: planStats{Buffers: 24, Removed: 27},
		},
		{
			name:    "filtered, generic plan: one over",
			shape:   filteredGeneric,
			shallow: planStats{Buffers: 24, Removed: 3}, deep: planStats{Buffers: 24, Removed: 28},
			want: []string{"rows-removed: the deep page removed 28 rows by filter; the limit is 27 (2*3 removed on page 1, plus one page of 21 rows)"},
		},
		{
			name:    "unfiltered, generic: the generic allowance does not apply without a filter",
			shape:   invarianceShape{Asked: asked, Generic: true},
			shallow: planStats{Buffers: 24, Removed: 3}, deep: planStats{Buffers: 24, Removed: 3},
			want: []string{"rows-removed: the deep page removed 3 rows by filter; an unfiltered keyset seek removes none"},
		},
		{
			name:    "every assertion at once, in a fixed order",
			shape:   custom,
			shallow: planStats{Buffers: 300}, deep: planStats{Buffers: 900, Removed: 5},
			want: []string{
				"page-1-buffers: page 1 read 300 buffers; the limit for a page of 21 rows is 50 (2*21+8)",
				"buffer-ratio: the deep page read 900 buffers against 300 on page 1; the limit is 608 (2*300+8)",
				"rows-removed: the deep page removed 5 rows by filter; an unfiltered keyset seek removes none",
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, v := range checkInvariance(c.shape, c.shallow, c.deep) {
				got = append(got, v.String())
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("checkInvariance =\n%q\nwant\n%q", got, c.want)
			}
		})
	}
}

// TestCheckInvariance_RulesAreNamed pins the rule names the negative controls
// are matched on.
func TestCheckInvariance_RulesAreNamed(t *testing.T) {
	vs := checkInvariance(invarianceShape{Asked: 21}, planStats{Buffers: 300}, planStats{Buffers: 900, Removed: 5})
	got := violatedRules(vs)
	want := []string{"page-1-buffers", "buffer-ratio", "rows-removed"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("violatedRules = %q, want %q", got, want)
	}
	if got := violatedRules(nil); len(got) != 0 {
		t.Errorf("violatedRules(nil) = %q, want none", got)
	}
}

func TestParsePlanLines(t *testing.T) {
	plan := func(hit int) string {
		return fmt.Sprintf(`[{"Plan":{"Node Type":"Limit","Actual Loops":1,"Shared Hit Blocks":%d,"Shared Read Blocks":0}}]`, hit)
	}
	line := func(scenario, mode, depth string, hit int) string {
		return "PLAN\t" + scenario + "\t" + mode + "\t" + depth + "\t" + plan(hit)
	}

	t.Run("lines among other output, grouped by scenario and mode", func(t *testing.T) {
		out := strings.Join([]string{
			"=== RUN   TestArticleList_BufferInvariance",
			line("unfiltered", "custom", "shallow", 24),
			"SEED rows=500000",
			line("unfiltered", "custom", "deep", 25),
			line("unfiltered", "generic", "shallow", 26),
			line("unfiltered", "generic", "deep", 27),
			"--- PASS: TestArticleList_BufferInvariance (30.00s)",
		}, "\n")
		got, err := parsePlanLines(out)
		if err != nil {
			t.Fatalf("parsePlanLines: %v", err)
		}
		want := map[planKey]planPair{
			{"unfiltered", "custom"}:  {Shallow: planStats{Buffers: 24}, Deep: planStats{Buffers: 25}},
			{"unfiltered", "generic"}: {Shallow: planStats{Buffers: 26}, Deep: planStats{Buffers: 27}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("parsePlanLines = %+v, want %+v", got, want)
		}
	})

	rejects := []struct {
		name string
		out  string
		want string
	}{
		{"no line at all", "PASS\n", "the driver printed no PLAN line"},
		{
			"a field missing",
			"PLAN\tunfiltered\tcustom\tshallow\n",
			`PLAN line "PLAN\tunfiltered\tcustom\tshallow" has 4 fields, want 5`,
		},
		{
			"an unknown mode",
			line("unfiltered", "turbo", "shallow", 1) + "\n",
			`PLAN line for "unfiltered": mode "turbo" is neither "custom" nor "generic"`,
		},
		{
			"an unknown depth",
			line("unfiltered", "custom", "medium", 1) + "\n",
			`PLAN line for "unfiltered": depth "medium" is neither "shallow" nor "deep"`,
		},
		{
			"the same plan twice",
			line("unfiltered", "custom", "deep", 1) + "\n" + line("unfiltered", "custom", "deep", 2) + "\n",
			`PLAN line for "unfiltered" custom deep appears twice`,
		},
		{
			"a depth without its partner",
			line("unfiltered", "custom", "deep", 1) + "\n",
			`"unfiltered" custom has a deep plan and no shallow one`,
		},
		{
			"a plan that does not parse",
			"PLAN\tunfiltered\tcustom\tshallow\t[]\n",
			`PLAN line for "unfiltered" custom shallow: explain output has no plan: want one object, got 0`,
		},
	}
	for _, c := range rejects {
		t.Run(c.name, func(t *testing.T) {
			_, err := parsePlanLines(c.out)
			if err == nil {
				t.Fatalf("parsePlanLines accepted %q", c.out)
			}
			if err.Error() != c.want {
				t.Errorf("parsePlanLines error =\n%s\nwant\n%s", err.Error(), c.want)
			}
		})
	}
}

// perfModes are the plan modes every scenario is measured in.
var perfModes = []string{"custom", "generic"}

// TestStoreList_BufferInvariance is the §8.1 assertion, on the statements the
// generated List sends, against 500 000 rows in a real Postgres: skipped under
// -short, and subject to requireTestDatabase's rule outside it.
func TestStoreList_BufferInvariance(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping the §8.1 buffer-invariance test under -short: it seeds 500 000 rows and shells out to `go test`")
	}
	dbURL := requireTestDatabase(t)
	runURL := applyFixtureDDL(t, dbURL, "full", "perf")

	out := runGeneratedTests(t, generatedRun{
		Fixture: "full",
		Package: packageStore,
		Drivers: []string{perfDriver},
		Run:     "^TestArticleList_BufferInvariance$",
		Env:     []string{genTestURLVar + "=" + runURL},
	})

	if want := fmt.Sprintf("SEED rows=%d", perfRows); !hasLine(out, want) {
		t.Fatalf("the driver did not report %q: the plans were measured on some other table", want)
	}
	plans, err := parsePlanLines(out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	// Scenarios and what each must do. A measured scenario that is not in
	// this table, or one in it that was not measured, fails: a driver that
	// quietly stopped measuring a shape would otherwise leave the rest green.
	//
	// WantRules is nil for a healthy statement. For a control it is the exact
	// rules its plans must break: a control refused for the wrong reason, or
	// by every rule at once, says the assertions are not what this file
	// claims.
	scenarios := []struct {
		Name      string
		Filtered  bool
		WantRules []string
	}{
		{"unfiltered", false, nil},
		{"status_common", true, nil},
		{"status_rare", true, nil},
		{"author_id", true, nil},
		{"control_orchain", false, []string{ruleBufferRatio, ruleRowsRemoved}},
		{"control_mixed", false, []string{rulePage1Buffers}},
		{"control_noindex", false, []string{rulePage1Buffers, ruleRowsRemoved}},
	}
	var want []planKey
	for _, sc := range scenarios {
		for _, mode := range perfModes {
			want = append(want, planKey{sc.Name, mode})
		}
	}
	if got := sortedPlanKeys(plans); !reflect.DeepEqual(got, sortedKeys(want)) {
		t.Fatalf("the driver measured\n%v\nwant\n%v", got, sortedKeys(want))
	}

	for _, sc := range scenarios {
		for _, mode := range perfModes {
			pair := plans[planKey{sc.Name, mode}]
			shape := invarianceShape{Asked: perfPageSize + 1, Filtered: sc.Filtered, Generic: mode == "generic"}
			vs := checkInvariance(shape, pair.Shallow, pair.Deep)
			t.Logf("%-16s %-8s page 1: %6d buffers, %6d removed | deep: %6d buffers, %6d removed | broken: %q",
				sc.Name, mode, pair.Shallow.Buffers, pair.Shallow.Removed, pair.Deep.Buffers, pair.Deep.Removed, violatedRules(vs))

			if got := violatedRules(vs); !reflect.DeepEqual(got, sc.WantRules) {
				var detail []string
				for _, v := range vs {
					detail = append(detail, "  "+v.String())
				}
				t.Errorf("%s (%s plan) breaks rules %q, want %q\n%s", sc.Name, mode, got, sc.WantRules, strings.Join(detail, "\n"))
			}
		}
	}
}

// hasLine reports whether out has a line equal to line.
func hasLine(out, line string) bool {
	for _, l := range strings.Split(out, "\n") {
		if l == line {
			return true
		}
	}
	return false
}

// sortedPlanKeys is the keys of plans, ordered by scenario then mode.
func sortedPlanKeys(plans map[planKey]planPair) []planKey {
	keys := make([]planKey, 0, len(plans))
	for k := range plans {
		keys = append(keys, k)
	}
	return sortedKeys(keys)
}

func sortedKeys(keys []planKey) []planKey {
	out := append([]planKey(nil), keys...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Scenario != out[j].Scenario {
			return out[i].Scenario < out[j].Scenario
		}
		return out[i].Mode < out[j].Mode
	})
	return out
}

// TestDriverFilesFor_PerfDriverIsOptIn pins how the half-minute perf driver
// stays out of TestGeneratedStore_Postgres's "every driver" glob and still
// runs when named.
func TestDriverFilesFor_PerfDriverIsOptIn(t *testing.T) {
	all := driverFilesFor(t, generatedRun{Fixture: "full", Package: packageStore, Drivers: []string{"*_test.go" + driverSuffix}})
	for _, name := range all {
		if name == perfDriver {
			t.Errorf("the glob selected the opt-in driver %s: %v", perfDriver, all)
		}
	}
	if !hasLine(strings.Join(all, "\n"), "core_test.go.txt") {
		t.Errorf("the glob selected no ordinary driver, so the check above says nothing: %v", all)
	}

	named := driverFilesFor(t, generatedRun{Fixture: "full", Package: packageStore, Drivers: []string{perfDriver}})
	if want := []string{driverHelpers, perfDriver}; !reflect.DeepEqual(named, want) {
		t.Errorf("naming the perf driver selected %v, want %v", named, want)
	}
}
