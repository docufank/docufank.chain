package corruptiontrace

import (
"errors"
"fmt"
"sort"
"sync"
"time"

"github.com/docufank/docufank.chain/internal/bankingaudit"
)

// Errors returned by the tracer.
var (
ErrInvalidTransfer = errors.New("corruptiontrace: invalid transfer")
ErrUnknownAddress  = errors.New("corruptiontrace: unknown address")
ErrNoPath          = errors.New("corruptiontrace: no path found")
)

// Transfer is one on-chain transfer between two addresses.
type Transfer struct {
From      string
To        string
Amount    uint64 // smallest unit
Timestamp time.Time
TxHash    string
}

// Edge is a directed edge in the transfer graph.
type Edge struct {
From      string
To        string
Amount    uint64
Timestamp time.Time
TxHash    string
}

// Graph is a directed multigraph of transfers.
type Graph struct {
mu        sync.RWMutex
edges     []Edge
outgoing  map[string][]int
incoming  map[string][]int
addresses map[string]struct{}
}

// NewGraph creates an empty transfer graph.
func NewGraph() *Graph {
return &Graph{
outgoing:  make(map[string][]int),
incoming:  make(map[string][]int),
addresses: make(map[string]struct{}),
}
}

// AddTransfer adds a transfer to the graph.
func (g *Graph) AddTransfer(t Transfer) error {
if t.From == "" || t.To == "" {
return fmt.Errorf("%w: from and to are required", ErrInvalidTransfer)
}
if t.Amount == 0 {
return fmt.Errorf("%w: amount must be positive", ErrInvalidTransfer)
}
if t.Timestamp.IsZero() {
return fmt.Errorf("%w: timestamp is required", ErrInvalidTransfer)
}
g.mu.Lock()
defer g.mu.Unlock()
idx := len(g.edges)
g.edges = append(g.edges, Edge{
From:      t.From,
To:        t.To,
Amount:    t.Amount,
Timestamp: t.Timestamp,
TxHash:    t.TxHash,
})
g.outgoing[t.From] = append(g.outgoing[t.From], idx)
g.incoming[t.To] = append(g.incoming[t.To], idx)
g.addresses[t.From] = struct{}{}
g.addresses[t.To] = struct{}{}
return nil
}

// Addresses returns all addresses in the graph.
func (g *Graph) Addresses() []string {
g.mu.RLock()
defer g.mu.RUnlock()
out := make([]string, 0, len(g.addresses))
for a := range g.addresses {
out = append(out, a)
}
sort.Strings(out)
return out
}

// OutDegree returns the number of outgoing transfers for an address.
func (g *Graph) OutDegree(addr string) int {
g.mu.RLock()
defer g.mu.RUnlock()
return len(g.outgoing[addr])
}

// InDegree returns the number of incoming transfers for an address.
func (g *Graph) InDegree(addr string) int {
g.mu.RLock()
defer g.mu.RUnlock()
return len(g.incoming[addr])
}

// Path is one fund-flow path from source to target.
type Path struct {
Addresses []string
Transfers []Edge
MinAmount uint64
}

// FindPaths returns all simple paths from source to target, up to
// maxPaths and maxDepth. Cycles are avoided.
func (g *Graph) FindPaths(source, target string, maxPaths, maxDepth int) ([]Path, error) {
if maxPaths <= 0 {
maxPaths = 100
}
if maxDepth <= 0 {
maxDepth = 10
}
g.mu.RLock()
defer g.mu.RUnlock()
if _, ok := g.addresses[source]; !ok {
return nil, fmt.Errorf("%w: %s", ErrUnknownAddress, source)
}
if _, ok := g.addresses[target]; !ok {
return nil, fmt.Errorf("%w: %s", ErrUnknownAddress, target)
}

var paths []Path
visited := map[string]bool{source: true}
var curAddrs []string
var curEdges []Edge

var dfs func(node string, depth int)
dfs = func(node string, depth int) {
if len(paths) >= maxPaths {
return
}
if node == target && len(curEdges) > 0 {
p := Path{
Addresses: append([]string(nil), curAddrs...),
Transfers: append([]Edge(nil), curEdges...),
}
p.MinAmount = curEdges[0].Amount
for _, e := range curEdges[1:] {
if e.Amount < p.MinAmount {
p.MinAmount = e.Amount
}
}
paths = append(paths, p)
return
}
if depth >= maxDepth {
return
}
for _, idx := range g.outgoing[node] {
e := g.edges[idx]
if visited[e.To] {
continue
}
visited[e.To] = true
curAddrs = append(curAddrs, e.To)
curEdges = append(curEdges, e)
dfs(e.To, depth+1)
curEdges = curEdges[:len(curEdges)-1]
curAddrs = curAddrs[:len(curAddrs)-1]
visited[e.To] = false
}
}

curAddrs = append(curAddrs, source)
dfs(source, 0)
if len(paths) == 0 {
return nil, fmt.Errorf("%w: %s -> %s", ErrNoPath, source, target)
}
return paths, nil
}

// Pattern is a detected suspicious structure.
type Pattern string

const (
PatternFanOut     Pattern = "fan_out"     // one source -> many targets
PatternFanIn      Pattern = "fan_in"      // many sources -> one target
PatternLayering   Pattern = "layering"    // rapid chained transfers
PatternLargeFlow  Pattern = "large_flow"  // single large transfer
PatternRoundTrip  Pattern = "round_trip"  // A -> ... -> A
)

// Finding is one suspicious pattern hit.
type Finding struct {
Pattern     Pattern
Addresses   []string
Amount      uint64
Description string
}

// DetectPatterns scans the graph for suspicious structures.
// minFanOut is the threshold for fan-out/fan-in detection.
// largeAmount is the threshold for large-flow detection.
func (g *Graph) DetectPatterns(minFanOut int, largeAmount uint64) []Finding {
if minFanOut <= 0 {
minFanOut = 5
}
g.mu.RLock()
defer g.mu.RUnlock()
var out []Finding

for addr, idxs := range g.outgoing {
if len(idxs) >= minFanOut {
targets := make([]string, 0, len(idxs))
var total uint64
for _, i := range idxs {
targets = append(targets, g.edges[i].To)
total += g.edges[i].Amount
}
out = append(out, Finding{
Pattern:     PatternFanOut,
Addresses:   append([]string{addr}, targets...),
Amount:      total,
Description: fmt.Sprintf("%s fans out to %d addresses", addr, len(targets)),
})
}
}
for addr, idxs := range g.incoming {
if len(idxs) >= minFanOut {
sources := make([]string, 0, len(idxs))
var total uint64
for _, i := range idxs {
sources = append(sources, g.edges[i].From)
total += g.edges[i].Amount
}
out = append(out, Finding{
Pattern:     PatternFanIn,
Addresses:   append([]string{addr}, sources...),
Amount:      total,
Description: fmt.Sprintf("%s receives from %d addresses", addr, len(sources)),
})
}
}
for _, e := range g.edges {
if e.Amount >= largeAmount && largeAmount > 0 {
out = append(out, Finding{
Pattern:     PatternLargeFlow,
Addresses:   []string{e.From, e.To},
Amount:      e.Amount,
Description: fmt.Sprintf("large transfer %d from %s to %s", e.Amount, e.From, e.To),
})
}
}
return out
}

// RiskScore returns a 0..100 score for an address based on its
// connectivity and the size of flows through it.
func (g *Graph) RiskScore(addr string) int {
g.mu.RLock()
defer g.mu.RUnlock()
in := len(g.incoming[addr])
out := len(g.outgoing[addr])
score := 0
if in >= 5 {
score += 25
}
if out >= 5 {
score += 25
}
var total uint64
for _, i := range g.incoming[addr] {
total += g.edges[i].Amount
}
for _, i := range g.outgoing[addr] {
total += g.edges[i].Amount
}
switch {
case total >= 1_000_000:
score += 40
case total >= 100_000:
score += 25
case total >= 10_000:
score += 10
}
if score > 100 {
score = 100
}
return score
}

// Tracer is a high-level facade that combines a Graph with an optional
// bankingaudit Trail.
type Tracer struct {
Graph *Graph
Audit *bankingaudit.Trail
mu    sync.Mutex
now   func() time.Time
}

// NewTracer creates a Tracer. audit may be nil.
func NewTracer(audit *bankingaudit.Trail) *Tracer {
return &Tracer{
Graph: NewGraph(),
Audit: audit,
now:   time.Now,
}
}

// AddTransfer records a transfer on the graph and in the audit trail.
func (tr *Tracer) AddTransfer(t Transfer) error {
if err := tr.Graph.AddTransfer(t); err != nil {
return err
}
if tr.Audit != nil {
payload := []byte(t.From + "->" + t.To + fmt.Sprintf(":%d", t.Amount))
if _, err := tr.Audit.Append("corruptiontrace", "analyzer", bankingaudit.OpOther, payload); err != nil {
return fmt.Errorf("corruptiontrace: audit append failed: %w", err)
}
}
return nil
}

// Reconstruct finds all paths from source to target and returns them.
func (tr *Tracer) Reconstruct(source, target string, maxPaths, maxDepth int) ([]Path, error) {
paths, err := tr.Graph.FindPaths(source, target, maxPaths, maxDepth)
if err != nil {
return nil, err
}
if tr.Audit != nil {
payload := []byte(fmt.Sprintf("%s->%s paths=%d", source, target, len(paths)))
if _, err := tr.Audit.Append("corruptiontrace", "analyzer", bankingaudit.OpOther, payload); err != nil {
return nil, fmt.Errorf("corruptiontrace: audit append failed: %w", err)
}
}
return paths, nil
}