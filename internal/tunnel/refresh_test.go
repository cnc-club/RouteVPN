package tunnel

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestRefreshScheduleAndDomains(t *testing.T) {
	live, err := NewLiveRules(t.TempDir(), []string{"Example.org", "git.example.org", "example.org", "*.other.test", "192.0.2.5", "2001:db8::/32"})
	if err != nil {
		t.Fatal(err)
	}
	count := make(map[string]int)
	var mu sync.Mutex
	flushes := 0
	r := NewRefresher(live, RouteResolver{
		Flush: func(context.Context) error { flushes++; return nil },
		Lookup: func(_ context.Context, name string) bool {
			mu.Lock()
			defer mu.Unlock()
			count[name]++
			return name == "git.example.org"
		},
	})
	defer r.Close()
	now := time.Now()
	if r.start(now.Add(23*time.Hour), true) != nil {
		t.Fatal("too early")
	}
	j := r.start(now.Add(day), true)
	if j == nil {
		t.Fatal("missed daily refresh")
	}
	<-j.Done
	if j.Result != RefreshPartial || flushes != 1 || len(count) != 2 || count["git.example.org"] != 1 || count["example.org"] != 1 {
		t.Fatal(j.Result, count, flushes)
	}
	j = r.start(now.Add(day+time.Hour), false)
	<-j.Done
	if flushes != 2 || r.start(now.Add(2*day), true) != nil {
		t.Fatal("manual refresh did not reset next due time")
	}
	if err = live.Update([]string{"*.test"}); err != nil {
		t.Fatal(err)
	}
	r.Update(live)
	j = r.start(now.Add(3*day), true)
	<-j.Done
	if j.Result != RefreshWildcard || flushes != 3 || len(count) != 2 {
		t.Fatal("queried wildcard apex")
	}
	if err = live.Update([]string{"192.0.2.1"}); err != nil {
		t.Fatal(err)
	}
	r.Update(live)
	j = r.Start()
	<-j.Done
	if j.Result != RefreshEmpty || flushes != 3 {
		t.Fatal("unnecessary cache reset")
	}
}

func TestRefreshCancelAndCoalesce(t *testing.T) {
	live, err := NewLiveRules(t.TempDir(), []string{"one.test"})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	r := NewRefresher(live, RouteResolver{
		Flush:  func(context.Context) error { return nil },
		Lookup: func(ctx context.Context, _ string) bool { started <- struct{}{}; <-ctx.Done(); return false },
	})
	defer r.Close()
	j := r.Start()
	<-started
	if r.Start() != j {
		t.Fatal("multiple simultaneous cache clears")
	}
	if err = live.Update([]string{"next.test"}); err != nil {
		t.Fatal(err)
	}
	r.Update(live)
	select {
	case <-j.Done:
		if j.Result != RefreshCanceled {
			t.Fatal(j.Result)
		}
	case <-time.After(time.Second):
		t.Fatal("rule changes did not cancel queries")
	}
	j = r.Start()
	<-started
	r.Close()
	if j.Result != RefreshCanceled || r.Start() != nil {
		t.Fatal("refresh survived tunnel shutdown")
	}
}
