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
	State AnswerState `json:"state"` // only "final" counts are to be shown
	Count int         `json:"count"` // len(References(...).Items) when final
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

// counts remembers final counts per language until the language's epoch
// moves. The epoch moves when files of the language change on disk (after
// the server was told) and when the server's state changes (restart,
// indexing again, trust taken back). A count asked before the move but
// answered after it is not remembered.
type counts struct {
	mu     sync.Mutex
	epoch  map[Lang]uint64
	memo   map[countKey]int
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

func (c *counts) get(k countKey) (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, ok := c.memo[k]
	return n, ok
}

// put remembers n unless the epoch moved since the question was asked.
func (c *counts) put(k countKey, n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.epoch[k.lang] != k.epoch {
		return
	}
	if c.memo == nil {
		c.memo = map[countKey]int{}
	}
	c.memo[k] = n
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
// count 0 means nothing. Final counts are remembered until a file of the
// language changes on disk or the server's state changes.
func (m *Manager) UseCounts(ctx context.Context, rel string, at []Position) CountAnswer {
	l := LangOf(rel)
	out := CountAnswer{Counts: make([]UseCount, len(at))}
	epoch := m.counts.epochOf(l)
	var todo []int
	for i, p := range at {
		out.Counts[i] = UseCount{Line: p.Line, Col: p.Col}
		if n, ok := m.counts.get(countKey{l, rel, p.Line, p.Col, epoch}); ok {
			out.Counts[i].State, out.Counts[i].Count = AnswerFinal, n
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
	// can answer at all; the rest only when it gave a final answer.
	var mu sync.Mutex
	ask := func(i int) AnswerState {
		p := at[i]
		m.counts.asked.Add(1)
		a := m.References(ctx, rel, p)
		mu.Lock()
		out.Asked++
		out.Server = a.Server
		out.Counts[i].State = a.State
		if a.State == AnswerFinal {
			out.Counts[i].Count = len(a.Items)
		}
		mu.Unlock()
		if a.State == AnswerFinal {
			m.counts.put(countKey{l, rel, p.Line, p.Col, epoch}, len(a.Items))
		}
		return a.State
	}
	if first := ask(todo[0]); first != AnswerFinal {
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
