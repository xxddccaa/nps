package controllers

import (
	"sync"
	"testing"
)

// Checks and increments used to race, so parallel guesses got far more than
// the allowed attempts.
func TestLoginLimiterIsAtomic(t *testing.T) {
	l := newLoginLimiter()
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed := 0
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.acquire("1.2.3.4") {
				mu.Lock()
				allowed++
				mu.Unlock()
				l.fail("1.2.3.4")
			}
		}()
	}
	wg.Wait()
	if allowed > maxLoginFailures {
		t.Fatalf("%d attempts allowed, limit %d", allowed, maxLoginFailures)
	}
	if l.acquire("1.2.3.4") {
		t.Fatal("locked address allowed again")
	}
	if !l.acquire("5.6.7.8") {
		t.Fatal("other address locked out")
	}
}

func TestLoginLimiterResetsOnSuccess(t *testing.T) {
	l := newLoginLimiter()
	for i := 0; i < maxLoginFailures-1; i++ {
		l.acquire("1.1.1.1")
		l.fail("1.1.1.1")
	}
	l.success("1.1.1.1")
	for i := 0; i < maxLoginFailures; i++ {
		if !l.acquire("1.1.1.1") {
			t.Fatalf("attempt %d refused after a successful login reset", i)
		}
		l.fail("1.1.1.1")
	}
}
