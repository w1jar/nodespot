package iaxfw

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
)

func listening(port int) node.Status {
	return node.Status{Active: mode.AllStar, Mode: &mode.Status{Inbound: &mode.Inbound{Listening: true, Port: port}}}
}

func TestWant(t *testing.T) {
	for _, tc := range []struct {
		st   node.Status
		want bool
	}{
		{node.Status{}, false},
		{node.Status{Active: mode.AllStar, Mode: &mode.Status{}}, false},
		{listening(4569), true},
		{listening(4570), false},
		{node.Status{Active: mode.AllStar, Mode: &mode.Status{Inbound: &mode.Inbound{Port: 4569}}}, false},
		{node.Status{Active: mode.BM, Mode: &mode.Status{Inbound: &mode.Inbound{Listening: true, Port: 4569}}}, false},
	} {
		if got := Want(tc.st); got != tc.want {
			t.Errorf("Want(%+v) = %v", tc.st, got)
		}
	}
}

func TestRunAppliesChanges(t *testing.T) {
	var mu sync.Mutex
	st := node.Status{}
	var stErr error = errors.New("node not up")
	var calls []string
	failOpen := true
	s := &Sync{
		Status: func(context.Context) (node.Status, error) {
			mu.Lock()
			defer mu.Unlock()
			return st, stErr
		},
		Open: func(context.Context) error {
			mu.Lock()
			defer mu.Unlock()
			calls = append(calls, "open")
			if failOpen {
				failOpen = false
				return errors.New("helper down")
			}
			return nil
		},
		Close: func(context.Context) error {
			mu.Lock()
			defer mu.Unlock()
			calls = append(calls, "close")
			return nil
		},
		Interval: time.Millisecond,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	waitCalls := func(want ...string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			mu.Lock()
			got := append([]string(nil), calls...)
			mu.Unlock()
			if len(got) == len(want) {
				for i := range got {
					if got[i] != want[i] {
						t.Fatalf("calls %v, want %v", got, want)
					}
				}
				return
			}
			if len(got) > len(want) || time.Now().After(deadline) {
				t.Fatalf("calls %v, want %v", got, want)
			}
			time.Sleep(time.Millisecond)
		}
	}
	set := func(s node.Status, err error) { mu.Lock(); st, stErr = s, err; mu.Unlock() }

	time.Sleep(20 * time.Millisecond)
	waitCalls() // no status: nothing
	set(node.Status{}, nil)
	waitCalls("close") // first known state is applied
	time.Sleep(20 * time.Millisecond)
	waitCalls("close") // and not repeated
	set(listening(4569), nil)
	waitCalls("close", "open", "open") // a failure is retried later
	time.Sleep(20 * time.Millisecond)
	waitCalls("close", "open", "open")
	set(listening(4569), errors.New("node restarting"))
	time.Sleep(20 * time.Millisecond)
	waitCalls("close", "open", "open") // unknown state changes nothing
	set(listening(4570), nil)
	waitCalls("close", "open", "open", "close")
	cancel()
	<-done
}
