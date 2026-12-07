package rescue

// Min-cost flow by successive shortest paths with Bellman-Ford (queue-based), integer costs.
// The rescue graph is small (lots × destinations, re-solved on every event), so this simple,
// dependency-free solver is enough for v1; it can be swapped for OR-Tools behind optimise() if
// problem sizes grow (surplus-rescue-engine.md §3 layer 3).

type mcfEdge struct {
	to, rev   int
	cap, cost int64
}

type mcf struct{ g [][]mcfEdge }

func newMCF(n int) *mcf { return &mcf{g: make([][]mcfEdge, n)} }

// add returns the index of the forward edge in g[from].
func (m *mcf) add(from, to int, cap, cost int64) int {
	m.g[from] = append(m.g[from], mcfEdge{to: to, rev: len(m.g[to]), cap: cap, cost: cost})
	m.g[to] = append(m.g[to], mcfEdge{to: from, rev: len(m.g[from]) - 1, cap: 0, cost: -cost})
	return len(m.g[from]) - 1
}

// run sends up to limit units from s to t at minimum total cost and returns flow and cost.
func (m *mcf) run(s, t int, limit int64) (flow, cost int64) {
	n := len(m.g)
	const inf = int64(1) << 62
	dist := make([]int64, n)
	inq := make([]bool, n)
	pv, pe := make([]int, n), make([]int, n)
	for flow < limit {
		for i := range dist {
			dist[i] = inf
		}
		dist[s] = 0
		q := []int{s}
		inq[s] = true
		for len(q) > 0 {
			u := q[0]
			q = q[1:]
			inq[u] = false
			for i, e := range m.g[u] {
				if e.cap > 0 && dist[u]+e.cost < dist[e.to] {
					dist[e.to] = dist[u] + e.cost
					pv[e.to], pe[e.to] = u, i
					if !inq[e.to] {
						inq[e.to] = true
						q = append(q, e.to)
					}
				}
			}
		}
		if dist[t] == inf {
			break
		}
		f := limit - flow
		for v := t; v != s; v = pv[v] {
			f = min(f, m.g[pv[v]][pe[v]].cap)
		}
		for v := t; v != s; v = pv[v] {
			e := &m.g[pv[v]][pe[v]]
			e.cap -= f
			m.g[v][e.rev].cap += f
		}
		flow += f
		cost += f * dist[t]
	}
	return flow, cost
}

// flowOn returns the flow carried by forward edge idx of node u.
func (m *mcf) flowOn(u, idx int) int64 {
	e := m.g[u][idx]
	return m.g[e.to][e.rev].cap
}
