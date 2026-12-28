package tunnel

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Refreshes operate only on the running session's validated domain set.
// Never broaden a bypass to all traffic sharing one of the returned IPs.
type RefreshResult byte

const (
	RefreshOK RefreshResult = iota + 1
	RefreshPartial
	RefreshFailed
	RefreshWildcard
	RefreshEmpty
	RefreshCanceled
)

type RefreshJob struct {
	Done   chan struct{}
	Result RefreshResult // read after Done
	cancel context.CancelFunc
}

type RouteResolver struct {
	Flush  func(context.Context) error
	Lookup func(context.Context, string) bool
}

type Refresher struct {
	mu       sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
	resolver RouteResolver
	domains  []string
	due      int64
	job      *RefreshJob
	wg       sync.WaitGroup
}

const day = 24 * time.Hour

func NewRefresher(live *LiveRules, resolver RouteResolver) *Refresher {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Refresher{ctx: ctx, cancel: cancel, resolver: resolver, domains: live.domains, due: time.Now().Add(day).Unix()}
	// Check wall time after sleep, independently of any foreground window.
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				r.start(time.Now(), true)
			}
		}
	}()
	return r
}

func (r *Refresher) Close() {
	r.mu.Lock()
	r.cancel()
	r.mu.Unlock()
	r.wg.Wait()
}

func (r *Refresher) Update(live *LiveRules) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Equal(r.domains, live.domains) {
		if r.job != nil {
			r.job.cancel()
		}
		r.domains = live.domains
	}
}

func (r *Refresher) Start() *RefreshJob { return r.start(time.Now(), false) }

func (r *Refresher) start(now time.Time, auto bool) *RefreshJob {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil || auto && (now.Unix() < r.due || len(r.domains) == 0) {
		return nil
	}
	if r.job != nil {
		return r.job
	}
	ctx, cancel := context.WithTimeout(r.ctx, 2*time.Minute)
	j := &RefreshJob{Done: make(chan struct{}), cancel: cancel}
	r.job = j
	r.due = now.Add(day).Unix()
	domains := r.domains
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer cancel()
		result := r.resolver.refresh(ctx, domains)
		r.mu.Lock()
		if ctx.Err() == context.Canceled {
			result = RefreshCanceled
		}
		j.Result = result
		r.job = nil
		close(j.Done)
		r.mu.Unlock()
	}()
	return j
}

func (r RouteResolver) refresh(ctx context.Context, domains []string) RefreshResult {
	if len(domains) == 0 {
		return RefreshEmpty
	}
	if r.Flush(ctx) != nil {
		return RefreshFailed
	}
	// Keep explicit subdomains even when their parent is listed. A wildcard
	// has no address of its own; matching hosts resolve on next use.
	var names []string
	for _, d := range domains {
		if !strings.HasPrefix(d, ".") {
			names = append(names, d)
		}
	}
	if len(names) == 0 {
		return RefreshWildcard
	}
	var next, ok atomic.Int32
	var wg sync.WaitGroup
	for range min(8, len(names)) {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(names) {
					return
				}
				query, cancel := context.WithTimeout(ctx, 6*time.Second)
				found := r.Lookup(query, names[i])
				cancel()
				if found {
					ok.Add(1)
				}
			}
		})
	}
	wg.Wait()
	switch int(ok.Load()) {
	case 0:
		return RefreshFailed
	case len(names):
		return RefreshOK
	default:
		return RefreshPartial
	}
}
