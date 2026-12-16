// Package matrix reduces multi-vantage reachability rows into a deterministic
// mesh document. It is pure: no I/O, no clock, no goroutines, and only the
// standard library.
package matrix

import (
	"slices"
	"strings"
)

// APIVersion is the schema version stamped on every Mesh.
const APIVersion = "simplex.matrix/v0"

// DefaultFabric is used when a Row leaves Fabric empty.
const DefaultFabric = "mesh"

// Row.Result values. Any other value normalizes to ResultUnknown.
const (
	ResultUp      = "up"
	ResultDown    = "down"
	ResultUnknown = "unknown"
)

// Finding kinds emitted by Reduce.
const (
	FindingPartition       = "partition"
	FindingQuorumShort     = "quorum_short"
	FindingFabricSplit     = "fabric_split"
	FindingSelfPartitioned = "self_partitioned"
)

// FindingKinds is the closed set of finding kinds, in schema order.
var FindingKinds = []string{
	FindingPartition,
	FindingQuorumShort,
	FindingFabricSplit,
	FindingSelfPartitioned,
}

var (
	resultBits = map[string]uint8{
		ResultUp:      1,
		ResultUnknown: 2,
		ResultDown:    4,
	}
	tallyIndex = map[string]int{
		ResultUp:      0,
		ResultUnknown: 1,
		ResultDown:    2,
	}
)

// Row is one vantage's observation of one host on one fabric. An external
// consumer can build rows from parsed probe documents without importing any
// internal package.
type Row struct {
	Vantage string `json:"vantage"`
	Host    string `json:"host"`
	Fabric  string `json:"fabric,omitempty"`
	Result  string `json:"result"`
}

// Policy controls the quorum threshold, the even-node tie rule, and whether a
// fabric split is reported. The zero value is the default: a strict majority
// of the vantages present in the rows (n/2+1), an even-node tie resolves to
// unknown, and disagreeing fabric statuses produce a fabric_split finding.
type Policy struct {
	// Quorum overrides the default threshold when positive. Setting it to
	// n/2 for an even n lets an n/2-to-n/2 vote reach the threshold, where
	// EvenTie decides the outcome.
	Quorum int `json:"quorum,omitempty"`
	// EvenTie names the result for an even-node tie: "unknown" (the default
	// and zero value), "up", or "down". Any other value resolves to unknown.
	EvenTie string `json:"even_tie,omitempty"`
	// SuppressFabricSplit turns off fabric_split findings when true.
	SuppressFabricSplit bool `json:"suppress_fabric_split,omitempty"`
}

// Fabric is the reduced status of one host on one fabric.
type Fabric struct {
	Fabric  string `json:"fabric"`
	Status  string `json:"status"`
	Up      int    `json:"up"`
	Down    int    `json:"down"`
	Unknown int    `json:"unknown"`
}

// Host is the reduced status of one host across all fabrics.
type Host struct {
	Host    string   `json:"host"`
	Status  string   `json:"status"`
	Up      int      `json:"up"`
	Down    int      `json:"down"`
	Unknown int      `json:"unknown"`
	Fabrics []Fabric `json:"fabrics"`
}

// Finding reports a disagreement or a quorum gap. Host findings name the
// host; self_partitioned findings name the vantage.
type Finding struct {
	Kind    string `json:"kind"`
	Host    string `json:"host,omitempty"`
	Vantage string `json:"vantage,omitempty"`
}

// Mesh is the simplex.matrix/v0 document.
type Mesh struct {
	APIVersion string    `json:"apiVersion"`
	Quorum     int       `json:"quorum"`
	Vantages   []string  `json:"vantages"`
	Hosts      []Host    `json:"hosts"`
	Findings   []Finding `json:"findings"`
}

// Reduce normalizes rows, resolves per-host quorum and per-fabric status, and
// returns a deterministic mesh document. Findings are sorted by kind, host and
// vantage.
func Reduce(rows []Row, p Policy) Mesh {
	clean := normalizeRows(rows)
	vantages, hosts := collectIDs(clean)
	q := majority(len(vantages), p)
	mesh := Mesh{
		APIVersion: APIVersion,
		Quorum:     q,
		Vantages:   vantages,
		Hosts:      make([]Host, 0, len(hosts)),
		Findings:   make([]Finding, 0),
	}
	for _, host := range hosts {
		votes, fabrics := hostVotes(clean, host)
		h, findings := hostEntry(host, votes, fabrics, q, p)
		mesh.Hosts = append(mesh.Hosts, h)
		mesh.Findings = append(mesh.Findings, findings...)
	}
	mesh.Findings = append(mesh.Findings, selfPartitioned(vantages, clean, mesh.Hosts, q)...)
	slices.SortFunc(mesh.Findings, func(a, b Finding) int {
		aKey := a.Kind + "\x00" + a.Host + "\x00" + a.Vantage
		bKey := b.Kind + "\x00" + b.Host + "\x00" + b.Vantage
		return strings.Compare(aKey, bKey)
	})
	return mesh
}

// normalizeRows trims and lowercases identifiers, defaults an empty fabric,
// maps an unrecognized result to unknown, drops rows without a vantage or host,
// and keeps the worst result per (vantage, host, fabric). The output is sorted.
func normalizeRows(rows []Row) []Row {
	byKey := make(map[string]Row, len(rows))
	masks := make(map[string]uint8, len(rows))
	for _, row := range rows {
		vantage := strings.ToLower(strings.TrimSpace(row.Vantage))
		host := strings.ToLower(strings.TrimSpace(row.Host))
		if vantage == "" || host == "" {
			continue
		}
		fabric := strings.ToLower(strings.TrimSpace(row.Fabric))
		if fabric == "" {
			fabric = DefaultFabric
		}
		result := strings.ToLower(strings.TrimSpace(row.Result))
		bit, ok := resultBits[result]
		if !ok {
			bit = resultBits[ResultUnknown]
		}
		key := vantage + "\x00" + host + "\x00" + fabric
		byKey[key] = Row{Vantage: vantage, Host: host, Fabric: fabric}
		masks[key] |= bit
	}
	out := make([]Row, 0, len(byKey))
	for key, row := range byKey {
		row.Result = worstResult(masks[key])
		out = append(out, row)
	}
	slices.SortFunc(out, func(a, b Row) int {
		if a.Vantage != b.Vantage {
			return strings.Compare(a.Vantage, b.Vantage)
		}
		if a.Host != b.Host {
			return strings.Compare(a.Host, b.Host)
		}
		return strings.Compare(a.Fabric, b.Fabric)
	})
	return out
}

// worstResult turns a mask of observed result bits into the worst result:
// down over unknown over up.
func worstResult(mask uint8) string {
	switch {
	case mask&resultBits[ResultDown] != 0:
		return ResultDown
	case mask&resultBits[ResultUnknown] != 0:
		return ResultUnknown
	case mask&resultBits[ResultUp] != 0:
		return ResultUp
	default:
		return ""
	}
}

// collectIDs returns the unique vantages and hosts in lexical order.
func collectIDs(rows []Row) (vantages, hosts []string) {
	vs := make(map[string]bool)
	hs := make(map[string]bool)
	for _, row := range rows {
		vs[row.Vantage] = true
		hs[row.Host] = true
	}
	vantages = make([]string, 0, len(vs))
	for v := range vs {
		vantages = append(vantages, v)
	}
	hosts = make([]string, 0, len(hs))
	for h := range hs {
		hosts = append(hosts, h)
	}
	slices.Sort(vantages)
	slices.Sort(hosts)
	return vantages, hosts
}

// majority returns the quorum threshold: an explicit positive policy value,
// otherwise n/2+1 (a strict majority, at least one).
func majority(n int, p Policy) int {
	if p.Quorum > 0 {
		return p.Quorum
	}
	return n/2 + 1
}

// verdict decides a status from up and down counts against threshold q. A
// side must reach the threshold and lead the other side. When up and down tie
// and both reach q, the policy's even-node tie rule decides.
func verdict(up, down, q int, p Policy) string {
	if up >= q && up > down {
		return ResultUp
	}
	if down >= q && down > up {
		return ResultDown
	}
	if up >= q && up == down {
		if p.EvenTie == ResultUp || p.EvenTie == ResultDown {
			return p.EvenTie
		}
		return ResultUnknown
	}
	return ResultUnknown
}

// hostVotes collapses one host's rows into one worst vote per vantage and
// per-fabric tallies indexed up, unknown, down.
func hostVotes(rows []Row, host string) (map[string]string, map[string][3]int) {
	masks := make(map[string]uint8)
	fabrics := make(map[string][3]int)
	for _, row := range rows {
		if row.Host != host {
			continue
		}
		masks[row.Vantage] |= resultBits[row.Result]
		tally := fabrics[row.Fabric]
		tally[tallyIndex[row.Result]]++
		fabrics[row.Fabric] = tally
	}
	votes := make(map[string]string, len(masks))
	for vantage, mask := range masks {
		votes[vantage] = worstResult(mask)
	}
	return votes, fabrics
}

// hostEntry resolves one host and returns its host finding(s).
func hostEntry(host string, votes map[string]string, fabrics map[string][3]int, q int, p Policy) (Host, []Finding) {
	var counts [3]int
	for _, result := range votes {
		counts[tallyIndex[result]]++
	}
	h := Host{
		Host:    host,
		Up:      counts[0],
		Unknown: counts[1],
		Down:    counts[2],
	}
	h.Status = verdict(h.Up, h.Down, q, p)
	var findings []Finding
	if h.Status == ResultUnknown {
		findings = append(findings, Finding{Kind: FindingQuorumShort, Host: host})
	}
	if h.Up > 0 && h.Down > 0 {
		findings = append(findings, Finding{Kind: FindingPartition, Host: host})
	}
	names := make([]string, 0, len(fabrics))
	for name := range fabrics {
		names = append(names, name)
	}
	slices.Sort(names)
	h.Fabrics = make([]Fabric, 0, len(names))
	statuses := make(map[string]bool)
	for _, name := range names {
		tally := fabrics[name]
		f := Fabric{
			Fabric:  name,
			Up:      tally[0],
			Unknown: tally[1],
			Down:    tally[2],
		}
		f.Status = verdict(f.Up, f.Down, majority(f.Up+f.Down+f.Unknown, p), p)
		statuses[f.Status] = true
		h.Fabrics = append(h.Fabrics, f)
	}
	if len(statuses) > 1 && !p.SuppressFabricSplit {
		findings = append(findings, Finding{Kind: FindingFabricSplit, Host: host})
	}
	return h, findings
}

// selfPartitioned marks a vantage that reports the opposite of a host's
// quorum verdict on at least q hosts.
func selfPartitioned(vantages []string, rows []Row, hosts []Host, q int) []Finding {
	statuses := make(map[string]string, len(hosts))
	for _, h := range hosts {
		statuses[h.Host] = h.Status
	}
	masks := make(map[string]uint8, len(rows))
	for _, row := range rows {
		key := row.Vantage + "\x00" + row.Host
		masks[key] |= resultBits[row.Result]
	}
	votes := make(map[string]string, len(masks))
	for key, mask := range masks {
		votes[key] = worstResult(mask)
	}
	opposite := map[string]string{ResultUp: ResultDown, ResultDown: ResultUp}
	var out []Finding
	for _, vantage := range vantages {
		disagree := 0
		for host, status := range statuses {
			if want, ok := opposite[status]; ok && votes[vantage+"\x00"+host] == want {
				disagree++
			}
		}
		if disagree >= q {
			out = append(out, Finding{Kind: FindingSelfPartitioned, Vantage: vantage})
		}
	}
	return out
}
