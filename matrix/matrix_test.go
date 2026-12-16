package matrix

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestConstants(t *testing.T) {
	if APIVersion != "simplex.matrix/v0" {
		t.Fatalf("APIVersion = %q", APIVersion)
	}
	if DefaultFabric != "mesh" {
		t.Fatalf("DefaultFabric = %q", DefaultFabric)
	}
	want := []string{"partition", "quorum_short", "fabric_split", "self_partitioned"}
	if !reflect.DeepEqual(FindingKinds, want) {
		t.Fatalf("FindingKinds = %v, want %v", FindingKinds, want)
	}
}

func TestWorstResult(t *testing.T) {
	cases := []struct {
		mask uint8
		want string
	}{
		{resultBits[ResultUp], ResultUp},
		{resultBits[ResultUnknown], ResultUnknown},
		{resultBits[ResultDown], ResultDown},
		{resultBits[ResultUp] | resultBits[ResultUnknown], ResultUnknown},
		{resultBits[ResultUp] | resultBits[ResultDown], ResultDown},
		{resultBits[ResultUnknown] | resultBits[ResultDown], ResultDown},
		{0, ""},
	}
	for _, tc := range cases {
		if got := worstResult(tc.mask); got != tc.want {
			t.Errorf("worstResult(%d) = %q, want %q", tc.mask, got, tc.want)
		}
	}
}

func TestMajority(t *testing.T) {
	cases := []struct {
		name string
		n    int
		p    Policy
		want int
	}{
		{"empty", 0, Policy{}, 1},
		{"one", 1, Policy{}, 1},
		{"even two", 2, Policy{}, 2},
		{"odd three", 3, Policy{}, 2},
		{"even four", 4, Policy{}, 3},
		{"odd five", 5, Policy{}, 3},
		{"even six", 6, Policy{}, 4},
		{"override one", 4, Policy{Quorum: 1}, 1},
		{"override large", 4, Policy{Quorum: 9}, 9},
		{"override zero", 4, Policy{Quorum: 0}, 3},
		{"override negative", 4, Policy{Quorum: -2}, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := majority(tc.n, tc.p); got != tc.want {
				t.Fatalf("majority(%d, %+v) = %d, want %d", tc.n, tc.p, got, tc.want)
			}
		})
	}
}

func TestVerdict(t *testing.T) {
	cases := []struct {
		up, down, q int
		p           Policy
		want        string
	}{
		{2, 0, 2, Policy{}, ResultUp},
		{3, 1, 2, Policy{}, ResultUp},
		{0, 2, 2, Policy{}, ResultDown},
		{1, 3, 2, Policy{}, ResultDown},
		{1, 1, 2, Policy{}, ResultUnknown},
		{0, 0, 2, Policy{}, ResultUnknown},
		{1, 1, 1, Policy{}, ResultUnknown},
		{1, 1, 1, Policy{EvenTie: ResultUp}, ResultUp},
		{1, 1, 1, Policy{EvenTie: ResultDown}, ResultDown},
		{1, 1, 1, Policy{EvenTie: "bogus"}, ResultUnknown},
		{2, 1, 1, Policy{EvenTie: ResultUp}, ResultUp},
		{1, 2, 1, Policy{}, ResultDown},
		{1, 2, 1, Policy{EvenTie: ResultUp}, ResultDown},
		{2, 1, 1, Policy{EvenTie: ResultDown}, ResultUp},
		{1, 1, 2, Policy{EvenTie: ResultUp}, ResultUnknown},
		{1, 1, 2, Policy{EvenTie: ResultDown}, ResultUnknown},
		{0, 0, 1, Policy{EvenTie: ResultUp}, ResultUnknown},
	}
	for _, tc := range cases {
		if got := verdict(tc.up, tc.down, tc.q, tc.p); got != tc.want {
			t.Errorf("verdict(%d, %d, %d, %+v) = %q, want %q", tc.up, tc.down, tc.q, tc.p, got, tc.want)
		}
	}
}

func TestNormalizeRows(t *testing.T) {
	in := []Row{
		{Vantage: " Bravo ", Host: "Spoke", Fabric: " LAN ", Result: " DOWN "},
		{Vantage: "alpha", Host: "spoke", Result: "up"},
		{Vantage: "alpha", Host: "spoke", Result: "maybe"},
		{Vantage: "alpha", Host: "spoke", Result: "down"},
		{Vantage: "alpha", Host: "spoke", Result: "up"},
		{Vantage: "alpha", Host: "edge", Fabric: "mesh", Result: "unknown"},
		{Vantage: "alpha", Host: "edge", Fabric: "lan", Result: "up"},
		{Vantage: "", Host: "spoke", Result: "up"},
		{Vantage: "alpha", Host: "  ", Result: "up"},
		{Vantage: "bravo", Host: "spoke", Fabric: "", Result: "UP"},
	}
	want := []Row{
		{Vantage: "alpha", Host: "edge", Fabric: "lan", Result: "up"},
		{Vantage: "alpha", Host: "edge", Fabric: "mesh", Result: "unknown"},
		{Vantage: "alpha", Host: "spoke", Fabric: "mesh", Result: "down"},
		{Vantage: "bravo", Host: "spoke", Fabric: "lan", Result: "down"},
		{Vantage: "bravo", Host: "spoke", Fabric: "mesh", Result: "up"},
	}
	got := normalizeRows(in)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("normalizeRows:\n got  %+v\n want %+v", got, want)
	}
	if empty := normalizeRows(nil); empty == nil || len(empty) != 0 {
		t.Fatalf("empty input must normalize to a non-nil empty slice, got %#v", empty)
	}
	// Input order must not change the normalized result.
	reversed := make([]Row, len(in))
	for i := range in {
		reversed[i] = in[len(in)-1-i]
	}
	if again := normalizeRows(reversed); !reflect.DeepEqual(again, want) {
		t.Fatalf("order changed normalized rows:\n got  %+v\n want %+v", again, want)
	}
}

func TestCollectIDs(t *testing.T) {
	rows := []Row{
		{Vantage: "bravo", Host: "spoke", Result: ResultUp},
		{Vantage: "alpha", Host: "spoke", Result: ResultUp},
		{Vantage: "alpha", Host: "edge", Result: ResultUp},
		{Vantage: "charlie", Host: "edge", Result: ResultUp},
	}
	vantages, hosts := collectIDs(rows)
	if want := []string{"alpha", "bravo", "charlie"}; !reflect.DeepEqual(vantages, want) {
		t.Fatalf("vantages = %v, want %v", vantages, want)
	}
	if want := []string{"edge", "spoke"}; !reflect.DeepEqual(hosts, want) {
		t.Fatalf("hosts = %v, want %v", hosts, want)
	}
	ev, eh := collectIDs(nil)
	if ev == nil || len(ev) != 0 || eh == nil || len(eh) != 0 {
		t.Fatalf("empty IDs must be non-nil: %#v %#v", ev, eh)
	}
}

func TestHostVotes(t *testing.T) {
	rows := []Row{
		{Vantage: "alpha", Host: "spoke", Fabric: "mesh", Result: ResultUp},
		{Vantage: "alpha", Host: "spoke", Fabric: "lan", Result: ResultDown},
		{Vantage: "bravo", Host: "spoke", Fabric: "mesh", Result: ResultUnknown},
		{Vantage: "charlie", Host: "edge", Fabric: "mesh", Result: ResultUp},
	}
	votes, fabrics := hostVotes(rows, "spoke")
	wantVotes := map[string]string{"alpha": ResultDown, "bravo": ResultUnknown}
	if !reflect.DeepEqual(votes, wantVotes) {
		t.Fatalf("votes = %v, want %v", votes, wantVotes)
	}
	wantFabrics := map[string][3]int{
		"mesh": {1, 1, 0},
		"lan":  {0, 0, 1},
	}
	if !reflect.DeepEqual(fabrics, wantFabrics) {
		t.Fatalf("fabrics = %v, want %v", fabrics, wantFabrics)
	}
	// A weaker later result never replaces a stronger vote.
	weaker := []Row{
		{Vantage: "alpha", Host: "spoke", Fabric: "mesh", Result: ResultDown},
		{Vantage: "alpha", Host: "spoke", Fabric: "lan", Result: ResultUp},
	}
	v, _ := hostVotes(weaker, "spoke")
	if v["alpha"] != ResultDown {
		t.Fatalf("weaker vote replaced down: %v", v)
	}
}

func TestHostEntry(t *testing.T) {
	tieVotes := map[string]string{"alpha": ResultUp, "bravo": ResultDown}
	tieFabrics := map[string][3]int{
		"secondary": {1, 0, 0},
		"primary":   {0, 0, 1},
	}
	h, findings := hostEntry("spoke", tieVotes, tieFabrics, 2, Policy{})
	wantHost := Host{
		Host: "spoke", Status: ResultUnknown,
		Up: 1, Down: 1, Unknown: 0,
		Fabrics: []Fabric{
			{Fabric: "primary", Status: ResultDown, Up: 0, Down: 1, Unknown: 0},
			{Fabric: "secondary", Status: ResultUp, Up: 1, Down: 0, Unknown: 0},
		},
	}
	if !reflect.DeepEqual(h, wantHost) {
		t.Fatalf("tie host:\n got  %+v\n want %+v", h, wantHost)
	}
	wantFindings := []Finding{
		{Kind: FindingQuorumShort, Host: "spoke"},
		{Kind: FindingPartition, Host: "spoke"},
		{Kind: FindingFabricSplit, Host: "spoke"},
	}
	if !reflect.DeepEqual(findings, wantFindings) {
		t.Fatalf("tie findings = %+v, want %+v", findings, wantFindings)
	}

	upVotes := map[string]string{"alpha": ResultUp, "bravo": ResultUp, "charlie": ResultDown}
	upFabrics := map[string][3]int{"mesh": {2, 0, 1}}
	h, findings = hostEntry("edge", upVotes, upFabrics, 2, Policy{})
	if h.Status != ResultUp || h.Up != 2 || h.Down != 1 || h.Unknown != 0 {
		t.Fatalf("up host = %+v", h)
	}
	if len(h.Fabrics) != 1 || h.Fabrics[0].Status != ResultUp {
		t.Fatalf("up fabric = %+v", h.Fabrics)
	}
	if want := []Finding{{Kind: FindingPartition, Host: "edge"}}; !reflect.DeepEqual(findings, want) {
		t.Fatalf("up findings = %+v, want %+v", findings, want)
	}

	downVotes := map[string]string{"alpha": ResultDown, "bravo": ResultDown}
	h, findings = hostEntry("hub", downVotes, map[string][3]int{"mesh": {0, 0, 2}}, 2, Policy{})
	if h.Status != ResultDown || len(findings) != 0 {
		t.Fatalf("down host = %+v, findings = %+v", h, findings)
	}

	unknownVotes := map[string]string{"alpha": ResultUnknown}
	h, findings = hostEntry("spoke", unknownVotes, map[string][3]int{"mesh": {0, 1, 0}}, 1, Policy{})
	if h.Status != ResultUnknown || h.Unknown != 1 {
		t.Fatalf("unknown host = %+v", h)
	}
	if want := []Finding{{Kind: FindingQuorumShort, Host: "spoke"}}; !reflect.DeepEqual(findings, want) {
		t.Fatalf("unknown findings = %+v, want %+v", findings, want)
	}

	// Fabric status uses the fabric's own majority threshold and an unknown
	// fabric status is distinct from an up one.
	splitFabrics := map[string][3]int{
		"lan":  {1, 1, 0},
		"mesh": {1, 0, 0},
	}
	_, findings = hostEntry("spoke", map[string]string{"alpha": ResultUp}, splitFabrics, 1, Policy{})
	foundSplit := false
	for _, f := range findings {
		if f.Kind == FindingFabricSplit {
			foundSplit = true
		}
	}
	if !foundSplit {
		t.Fatalf("expected fabric_split for up vs unknown, got %+v", findings)
	}

	// An explicit policy quorum overrides the fabric threshold too.
	h, findings = hostEntry("spoke", map[string]string{"alpha": ResultUp},
		map[string][3]int{"mesh": {1, 0, 0}}, 2, Policy{Quorum: 2})
	if len(findings) != 1 || findings[0].Kind != FindingQuorumShort {
		t.Fatalf("override findings = %+v", findings)
	}
	if len(h.Fabrics) != 1 || h.Fabrics[0].Status != ResultUnknown {
		t.Fatalf("override fabric = %+v", h.Fabrics)
	}

	// The fabric split finding can be suppressed while statuses stay split.
	_, findings = hostEntry("spoke", map[string]string{"alpha": ResultUp}, splitFabrics, 1,
		Policy{SuppressFabricSplit: true})
	if len(findings) != 0 {
		t.Fatalf("suppressed fabric split findings = %+v", findings)
	}

	// An even tie resolved up removes the quorum_short finding but keeps the
	// partition finding for the disagreeing votes.
	tiedVotes := map[string]string{"alpha": ResultUp, "bravo": ResultDown}
	h, findings = hostEntry("spoke", tiedVotes, map[string][3]int{"mesh": {1, 1, 0}}, 1,
		Policy{EvenTie: ResultUp})
	if h.Status != ResultUp {
		t.Fatalf("tie resolved up = %+v", h)
	}
	if want := []Finding{{Kind: FindingPartition, Host: "spoke"}}; !reflect.DeepEqual(findings, want) {
		t.Fatalf("tie resolved findings = %+v, want %+v", findings, want)
	}

	// Fabric majority counts up, down and unknown together: with four votes
	// the threshold is three and a 2-1-1 split stays unknown.
	mixedVotes := map[string]string{
		"alpha": ResultUp, "bravo": ResultUp, "charlie": ResultDown, "delta": ResultUnknown,
	}
	h, _ = hostEntry("hub", mixedVotes, map[string][3]int{"mesh": {2, 1, 1}}, 3, Policy{})
	if len(h.Fabrics) != 1 || h.Fabrics[0].Status != ResultUnknown ||
		h.Fabrics[0].Up != 2 || h.Fabrics[0].Down != 1 || h.Fabrics[0].Unknown != 1 {
		t.Fatalf("mixed fabric = %+v", h.Fabrics)
	}
}

func TestSelfPartitioned(t *testing.T) {
	hosts := []Host{
		{Host: "spoke", Status: ResultUp},
		{Host: "edge", Status: ResultDown},
		{Host: "hub", Status: ResultUnknown},
	}
	rows := []Row{
		{Vantage: "alpha", Host: "spoke", Fabric: "mesh", Result: ResultUp},
		{Vantage: "alpha", Host: "spoke", Fabric: "lan", Result: ResultDown},
		{Vantage: "alpha", Host: "edge", Fabric: "mesh", Result: ResultUp},
		{Vantage: "alpha", Host: "hub", Fabric: "mesh", Result: ResultUp},
		{Vantage: "bravo", Host: "spoke", Fabric: "mesh", Result: ResultUp},
		{Vantage: "bravo", Host: "edge", Fabric: "mesh", Result: ResultDown},
		{Vantage: "charlie", Host: "spoke", Fabric: "mesh", Result: ResultUnknown},
		{Vantage: "charlie", Host: "edge", Fabric: "mesh", Result: ResultUp},
	}
	got := selfPartitioned([]string{"alpha", "bravo", "charlie"}, rows, hosts, 2)
	want := []Finding{{Kind: FindingSelfPartitioned, Vantage: "alpha"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("selfPartitioned = %+v, want %+v", got, want)
	}
	got = selfPartitioned([]string{"alpha", "bravo", "charlie"}, rows, hosts, 1)
	want = []Finding{
		{Kind: FindingSelfPartitioned, Vantage: "alpha"},
		{Kind: FindingSelfPartitioned, Vantage: "charlie"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("selfPartitioned q=1 = %+v, want %+v", got, want)
	}
	if none := selfPartitioned(nil, rows, hosts, 2); len(none) != 0 {
		t.Fatalf("no vantages produced findings: %+v", none)
	}
}

func TestReduceEmpty(t *testing.T) {
	got := Reduce(nil, Policy{})
	want := Mesh{
		APIVersion: APIVersion,
		Quorum:     1,
		Vantages:   []string{},
		Hosts:      []Host{},
		Findings:   []Finding{},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("empty mesh:\n got  %+v\n want %+v", got, want)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, frag := range []string{`"vantages":[]`, `"hosts":[]`, `"findings":[]`} {
		if !strings.Contains(string(raw), frag) {
			t.Fatalf("empty mesh JSON %s missing %s", raw, frag)
		}
	}
}

func TestReduceEvenNodeTieRule(t *testing.T) {
	vantages := []string{"alpha", "bravo", "charlie", "delta"}
	tie := make([]Row, 0, len(vantages))
	for i, v := range vantages {
		result := ResultDown
		if i < 2 {
			result = ResultUp
		}
		tie = append(tie, Row{Vantage: v, Host: "spoke", Result: result})
	}
	mesh := Reduce(tie, Policy{})
	if mesh.Quorum != 3 {
		t.Fatalf("four-vantage quorum = %d, want 3", mesh.Quorum)
	}
	if len(mesh.Hosts) != 1 || mesh.Hosts[0].Status != ResultUnknown {
		t.Fatalf("even tie must be unknown: %+v", mesh.Hosts)
	}
	if len(mesh.Findings) != 2 ||
		mesh.Findings[0].Kind != FindingPartition ||
		mesh.Findings[1].Kind != FindingQuorumShort {
		t.Fatalf("even tie findings = %+v", mesh.Findings)
	}

	majority := append([]Row(nil), tie...)
	majority[2].Result = ResultUp
	mesh = Reduce(majority, Policy{})
	if len(mesh.Hosts) != 1 || mesh.Hosts[0].Status != ResultUp {
		t.Fatalf("three of four must be up: %+v", mesh.Hosts)
	}
	if len(mesh.Findings) != 1 || mesh.Findings[0].Kind != FindingPartition {
		t.Fatalf("majority findings = %+v", mesh.Findings)
	}

	// An explicit half-quorum reaches a tie, and the policy breaks it.
	mesh = Reduce(tie, Policy{Quorum: 2, EvenTie: ResultDown})
	if mesh.Quorum != 2 || mesh.Hosts[0].Status != ResultDown {
		t.Fatalf("half quorum tie = %d %+v", mesh.Quorum, mesh.Hosts)
	}
	mesh = Reduce(tie, Policy{Quorum: 2, SuppressFabricSplit: true})
	if mesh.Hosts[0].Status != ResultUnknown {
		t.Fatalf("half quorum default tie = %+v", mesh.Hosts)
	}
}

func TestReduceSortsFindingsAndIsDeterministic(t *testing.T) {
	rows := []Row{
		{Vantage: "charlie", Host: "spoke", Fabric: "lan", Result: ResultDown},
		{Vantage: "bravo", Host: "spoke", Fabric: "mesh", Result: ResultUp},
		{Vantage: "alpha", Host: "spoke", Fabric: "mesh", Result: ResultUp},
		{Vantage: "alpha", Host: "edge", Fabric: "primary", Result: ResultUp},
		{Vantage: "bravo", Host: "edge", Fabric: "primary", Result: ResultDown},
		{Vantage: "charlie", Host: "edge", Fabric: "secondary", Result: ResultUp},
		{Vantage: "alpha", Host: "hub", Fabric: "mesh", Result: ResultUnknown},
		{Vantage: "bravo", Host: "hub", Fabric: "mesh", Result: ResultUnknown},
		{Vantage: "charlie", Host: "hub", Fabric: "mesh", Result: ResultUp},
		{Vantage: "alpha", Host: "zulu", Result: ResultUnknown},
		{Vantage: "bravo", Host: "zulu", Result: ResultUnknown},
		{Vantage: "charlie", Host: "zulu", Result: ResultUnknown},
	}
	mesh := Reduce(rows, Policy{})
	wantFindings := []Finding{
		{Kind: FindingFabricSplit, Host: "edge"},
		{Kind: FindingFabricSplit, Host: "spoke"},
		{Kind: FindingPartition, Host: "edge"},
		{Kind: FindingPartition, Host: "spoke"},
		{Kind: FindingQuorumShort, Host: "hub"},
		{Kind: FindingQuorumShort, Host: "zulu"},
	}
	if !reflect.DeepEqual(mesh.Findings, wantFindings) {
		t.Fatalf("findings:\n got  %+v\n want %+v", mesh.Findings, wantFindings)
	}
	if want := []string{"alpha", "bravo", "charlie"}; !reflect.DeepEqual(mesh.Vantages, want) {
		t.Fatalf("vantages = %v, want %v", mesh.Vantages, want)
	}
	if want := []string{"edge", "hub", "spoke", "zulu"}; len(mesh.Hosts) != len(want) {
		t.Fatalf("hosts = %+v", mesh.Hosts)
	} else {
		for i, h := range mesh.Hosts {
			if h.Host != want[i] {
				t.Fatalf("hosts[%d] = %q, want %q", i, h.Host, want[i])
			}
		}
	}

	// Shuffling the input rows cannot change the document.
	reversed := make([]Row, len(rows))
	for i := range rows {
		reversed[i] = rows[len(rows)-1-i]
	}
	if again := Reduce(reversed, Policy{}); !reflect.DeepEqual(again, mesh) {
		t.Fatalf("Reduce is order dependent:\n got  %+v\n want %+v", again, mesh)
	}
}

func TestReduceSortsSelfPartitionedVantages(t *testing.T) {
	rows := []Row{
		{Vantage: "alpha", Host: "edge", Result: ResultUp},
		{Vantage: "alpha", Host: "spoke", Result: ResultDown},
		{Vantage: "bravo", Host: "edge", Result: ResultDown},
		{Vantage: "bravo", Host: "spoke", Result: ResultUp},
		{Vantage: "charlie", Host: "edge", Result: ResultDown},
		{Vantage: "charlie", Host: "spoke", Result: ResultDown},
	}
	mesh := Reduce(rows, Policy{Quorum: 1})
	if mesh.Quorum != 1 {
		t.Fatalf("quorum = %d, want 1", mesh.Quorum)
	}
	for _, h := range mesh.Hosts {
		if h.Status != ResultDown || h.Up != 1 || h.Down != 2 {
			t.Fatalf("host %s = %+v, want down with 1 up and 2 down", h.Host, h)
		}
	}
	want := []Finding{
		{Kind: FindingPartition, Host: "edge"},
		{Kind: FindingPartition, Host: "spoke"},
		{Kind: FindingSelfPartitioned, Vantage: "alpha"},
		{Kind: FindingSelfPartitioned, Vantage: "bravo"},
	}
	if !reflect.DeepEqual(mesh.Findings, want) {
		t.Fatalf("findings:\n got  %+v\n want %+v", mesh.Findings, want)
	}
}

func TestReduceFullShape(t *testing.T) {
	rows := []Row{
		{Vantage: "alpha", Host: "spoke", Fabric: "mesh", Result: ResultUp},
		{Vantage: "bravo", Host: "spoke", Fabric: "mesh", Result: ResultUp},
		{Vantage: "charlie", Host: "spoke", Fabric: "lan", Result: ResultDown},
		{Vantage: "alpha", Host: "spoke", Fabric: "lan", Result: ResultDown},
	}
	mesh := Reduce(rows, Policy{})
	if len(mesh.Hosts) != 1 {
		t.Fatalf("hosts = %+v", mesh.Hosts)
	}
	h := mesh.Hosts[0]
	if h.Host != "spoke" || h.Status != ResultDown || h.Up != 1 || h.Down != 2 || h.Unknown != 0 {
		t.Fatalf("host = %+v", h)
	}
	if len(h.Fabrics) != 2 {
		t.Fatalf("fabrics = %+v", h.Fabrics)
	}
	if h.Fabrics[0].Fabric != "lan" || h.Fabrics[0].Status != ResultDown ||
		h.Fabrics[1].Fabric != "mesh" || h.Fabrics[1].Status != ResultUp {
		t.Fatalf("fabrics = %+v", h.Fabrics)
	}
	wantFindings := []Finding{
		{Kind: FindingFabricSplit, Host: "spoke"},
		{Kind: FindingPartition, Host: "spoke"},
	}
	if !reflect.DeepEqual(mesh.Findings, wantFindings) {
		t.Fatalf("findings = %+v, want %+v", mesh.Findings, wantFindings)
	}
}
