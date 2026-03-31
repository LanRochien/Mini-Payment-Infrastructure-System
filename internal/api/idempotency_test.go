package api

import (
	"context"
	"os"
	"testing"
)

func TestIdempotencyManagerLocalCache(t *testing.T) {
	_ = os.Unsetenv("REDIS_ADDR")
	manager := newIdempotencyManager()
	response := apiResponse{Code: "OK", Message: "success", Data: map[string]string{"order_no": "PO1"}}

	if ok := manager.tryAcquireLock(context.Background(), "idem_x"); !ok {
		t.Fatalf("expected first lock acquire true")
	}
	if ok := manager.tryAcquireLock(context.Background(), "idem_x"); ok {
		t.Fatalf("expected second lock acquire false")
	}
	manager.releaseLock(context.Background(), "idem_x")
	if ok := manager.tryAcquireLock(context.Background(), "idem_x"); !ok {
		t.Fatalf("expected lock acquire true after release")
	}

	manager.cacheResponse(context.Background(), "idem_x", response)
	cached, ok := manager.getCachedResponse(context.Background(), "idem_x")
	if !ok {
		t.Fatalf("expected cached response")
	}
	if cached.Code != "OK" {
		t.Fatalf("unexpected cached code: %s", cached.Code)
	}
}
