package observability

import (
	"testing"
	"time"
)

func TestObserveHTTPRequest(t *testing.T) {
	ObserveHTTPRequest("GET", "/health", 200, 10*time.Millisecond)
	ObserveHTTPRequest("POST", "/api/v1/payments", 200, 20*time.Millisecond)
	IncOutboxDead()
}
