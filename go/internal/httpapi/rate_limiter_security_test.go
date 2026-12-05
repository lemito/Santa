package httpapi

import (
	"fmt"
	"net"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestRateLimiterBoundedKeys(t *testing.T) {
	r := NewRateLimiter(1, time.Minute)
	for i := 0; i < defaultRateLimiterMaxKeys+100; i++ {
		r.Allow(fmt.Sprintf("client-%d", i), RatePolicy{Limit: 1, Window: time.Minute}, time.Unix(0, 0))
	}
	if len(r.hits) > defaultRateLimiterMaxKeys {
		t.Fatalf("rate limiter retained %d keys, max %d", len(r.hits), defaultRateLimiterMaxKeys)
	}
}

func TestRateLimiterPolicyAndRetryAfter(t *testing.T) {
	r := NewRateLimiter(1, time.Minute)
	now := time.Unix(100, 0)
	policy := RatePolicy{Limit: 1, Window: time.Minute}
	if !r.Allow("auth:client", policy, now).Allowed {
		t.Fatal("first request rejected")
	}
	decision := r.Allow("write:client", policy, now)
	if !decision.Allowed {
		t.Fatal("route classes share a bucket")
	}
	decision = r.Allow("auth:client", policy, now.Add(10*time.Second))
	if decision.Allowed || decision.RetryAfter != 50*time.Second {
		t.Fatalf("decision=%+v", decision)
	}
	if !r.Allow("auth:client", policy, now.Add(time.Minute)).Allowed {
		t.Fatal("expired window did not reopen")
	}
	if r.Allow("bad", RatePolicy{}, now).Allowed {
		t.Fatal("invalid policy allowed request")
	}
}

func TestRateLimiterConcurrentFirstUse(t *testing.T) {
	r := NewRateLimiter(1, time.Minute)
	var wg sync.WaitGroup
	results := make(chan bool, 32)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- r.Allow("127.0.0.1", RatePolicy{Limit: 1, Window: time.Minute}, time.Now()).Allowed
		}()
	}
	wg.Wait()
	close(results)
	allowed := 0
	for v := range results {
		if v {
			allowed++
		}
	}
	if allowed != 1 {
		t.Fatalf("allowed=%d, want 1", allowed)
	}
}

func TestClientIPTrustedProxy(t *testing.T) {
	request := httptest.NewRequest("GET", "/", nil)
	request.RemoteAddr = "10.0.0.2:1234"
	request.Header.Set("X-Forwarded-For", "198.51.100.7, 10.0.0.1")
	if got := clientIP(request, nil); got != "10.0.0.2" {
		t.Fatalf("untrusted client IP=%q", got)
	}
	_, network, _ := net.ParseCIDR("10.0.0.0/24")
	if got := clientIP(request, []*net.IPNet{network}); got != "10.0.0.1" {
		t.Fatalf("trusted client IP=%q", got)
	}
}
