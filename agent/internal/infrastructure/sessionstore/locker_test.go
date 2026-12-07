package sessionstore_test

import (
	"sync"
	"testing"
	"time"

	"github.com/observer-mimiron/suanming-agent/internal/infrastructure/sessionstore"
)

func TestMemoryLockerSerializesSameSession(t *testing.T) {
	locker := sessionstore.NewMemoryLocker()
	const workers = 32
	var wg sync.WaitGroup
	value := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := locker.Lock("same-session")
			value++
			unlock()
		}()
	}
	wg.Wait()
	if value != workers {
		t.Fatalf("value = %d, want %d", value, workers)
	}
}

func TestMemoryLockerDoesNotBlockOtherSessions(t *testing.T) {
	locker := sessionstore.NewMemoryLocker()
	unlock := locker.Lock("first")
	defer unlock()
	acquired := make(chan struct{})
	go func() {
		unlockOther := locker.Lock("second")
		defer unlockOther()
		close(acquired)
	}()
	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("different session remained blocked")
	}
}

func TestMemoryLockerWaitsUntilSameSessionIsReleased(t *testing.T) {
	locker := sessionstore.NewMemoryLocker()
	unlock := locker.Lock("same-session")
	started := make(chan struct{})
	acquired := make(chan struct{})
	go func() {
		close(started)
		unlockWaiter := locker.Lock("same-session")
		defer unlockWaiter()
		close(acquired)
	}()
	<-started
	select {
	case <-acquired:
		unlock()
		t.Fatal("same session acquired before release")
	case <-time.After(50 * time.Millisecond):
	}
	unlock()
	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("same session did not acquire after release")
	}
}
