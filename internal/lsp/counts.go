package lsp

import (
	"context"
	"sync"
	"sync/atomic"
)

// UseCount is the number of uses of the declaration at one position.
type UseCount struct {
	Line  int         `json:"line"`
	Col   int         `json:"col"`
	State AnswerState `json:"state"`
	// Count is len(References(...).Items) when State is final. When it is
	// provisional there can be more ("3+"), and Reason says why if that is known.
	Count  int    `json:"count"`
	Reason string `json:"reason,omitempty"`
}

// CountAnswer is the result of UseCounts.
type CountAnswer struct {
	Server Status     `json:"server"`
	Counts []UseCount `json:"counts"`
	// Asked is how many of the positions went to the server in this call;
	// the rest came from memory.
	Asked int `json:"asked"`
}

// countKey names one remembered count. The epoch is the language's epoch
// when the answer was asked for.
type countKey struct {
	lang  Lang
	rel   string
	line  int
	col   int
	epoch uint64
}

// countParallel is how many uses questions run at once.
const countParallel = 4

// counted is what is remembered of a count: why it can be short, "" for a final one.
type counted struct {
	n    int
	lack string
}

// counts remembers counts per language until the language's epoch
// moves. The epoch moves when files of the language change on disk (after
// the server was told) and when the server's state changes (restart,
// indexing again, trust taken back). A count asked before the move but
// answered after it is not remembered.
type counts struct {
	mu     sync.Mutex
	epoch  map[Lang]uint64
	memo   map[countKey]counted
	asked  atomic.Int64 // uses questions sent to servers by UseCounts, all calls
	served atomic.Int64 // counts given from memory
}

func (c *counts) epochOf(l Lang) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.epoch[l]
}

// bump forgets every count of l.
func (c *counts) bump(l Lang) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.epoch == nil {
		c.epoch = map[Lang]uint64{}
	}
	c.epoch[l]++
	for k := range c.memo {
		if k.lang == l {
			delete(c.memo, k)
		}
	}
}

func (c *counts) get(k countKey) (counted, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, ok := c.memo[k]
	return n, ok
}

// put remembers n unless the epoch moved since the question was asked.
func (c *counts) put(k countKey, n counted) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.epoch[k.lang] != k.epoch {
		return
	}
	if c.memo == nil {
		c.memo = map[countKey]counted{}
	}
	c.memo[k] = n
}

// put fills in the count: final, or provisional when places are known to be left out.
func (c *UseCount) put(n counted) {
	c.State, c.Count, c.Reason = AnswerFinal, n.n, n.lack
	if n.lack != "" {
		c.State = AnswerProvisional
	}
}

// CountStats reports how many uses questions UseCounts sent to servers and
// how many counts it gave from memory, since the manager was made.
func (m *Manager) CountStats() (asked, fromMemory int64) {
	return m.counts.asked.Load(), m.counts.served.Load()
}

// UseCounts counts the uses of the declarations at the given positions of rel
// (the screen sends the declarations it shows). Each count is the length of
// References at that position, so it equals the uses list. Counts are given
// only once the server is ready: before that the state is "counting" and the
// count 0 means nothing. A count that is known to leave places out is
// provisional and says why. Both are remembered until a file of the language
// changes on disk or the server's state changes; one from a server that does
// not tell when it is ready is not, since the next can be higher.
func (m *Manager) UseCounts(ctx context.Context, rel string, at []Position) CountAnswer {
	l := LangOf(rel)
	out := CountAnswer{Counts: make([]UseCount, len(at))}
	epoch := m.counts.epochOf(l)
	var todo []int
	for i, p := range at {
		out.Counts[i] = UseCount{Line: p.Line, Col: p.Col}
		if n, ok := m.counts.get(countKey{l, rel, p.Line, p.Col, epoch}); ok {
			out.Counts[i].put(n)
			m.counts.served.Add(1)
			continue
		}
		todo = append(todo, i)
	}
	if len(todo) == 0 {
		out.Server = m.Status(l)
		return out
	}
	// One question first: it starts the server if needed and says whether it
	// can answer at all; the rest only when it could.
	var mu sync.Mutex
	ask := func(i int) AnswerState {
		p := at[i]
		m.counts.asked.Add(1)
		a := m.referencesWith(ctx, rel, p, false, nil)
		n := counted{len(a.Items), a.Reason}
		whole := a.State == AnswerFinal || a.State == AnswerProvisional && n.lack != ""
		mu.Lock()
		out.Asked++
		out.Server = a.Server
		switch {
		case whole:
			out.Counts[i].put(n)
		case a.State == AnswerProvisional:
			out.Counts[i].State, out.Counts[i].Count = a.State, n.n
		default:
			out.Counts[i].State = a.State
		}
		mu.Unlock()
		if whole {
			m.counts.put(countKey{l, rel, p.Line, p.Col, epoch}, n)
		}
		return a.State
	}
	if first := ask(todo[0]); first != AnswerFinal && first != AnswerProvisional {
		for _, i := range todo[1:] {
			out.Counts[i].State = first
		}
		return out
	}
	sem := make(chan struct{}, countParallel)
	var wg sync.WaitGroup
	for _, i := range todo[1:] {
		if ctx.Err() != nil {
			out.Counts[i].State = AnswerUnavailable
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			ask(i)
		}()
	}
	wg.Wait()
	return out
}
