package api

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

type idemCompensationTask struct {
	key    string
	value  string
	expire time.Duration
}

type idempotencyManager struct {
	redisClient *redis.Client
	ttl         time.Duration
	compensateC chan idemCompensationTask
	local       sync.Map
}

func newIdempotencyManager() *idempotencyManager {
	ttl := 15 * time.Minute
	if raw := os.Getenv("IDEMPOTENCY_TTL_SECONDS"); raw != "" {
		if seconds, err := time.ParseDuration(raw + "s"); err == nil && seconds > 0 {
			ttl = seconds
		}
	}
	manager := &idempotencyManager{ttl: ttl, compensateC: make(chan idemCompensationTask, 100)}
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		return manager
	}
	client := redis.NewClient(&redis.Options{Addr: redisAddr})
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if client.Ping(ctx).Err() == nil {
		manager.redisClient = client
		go manager.compensationWorker()
	}
	return manager
}

func (m *idempotencyManager) resultKey(idempotencyKey string) string {
	return fmt.Sprintf("idem:result:%s", idempotencyKey)
}
func (m *idempotencyManager) lockKey(idempotencyKey string) string {
	return fmt.Sprintf("idem:lock:%s", idempotencyKey)
}

func (m *idempotencyManager) getCachedResponse(ctx context.Context, idempotencyKey string) (apiResponse, bool) {
	if m.redisClient == nil {
		if value, ok := m.local.Load(m.resultKey(idempotencyKey)); ok {
			if result, cast := value.(apiResponse); cast {
				return result, true
			}
		}
		return apiResponse{}, false
	}
	value, err := m.redisClient.Get(ctx, m.resultKey(idempotencyKey)).Result()
	if err != nil {
		return apiResponse{}, false
	}
	var result apiResponse
	if err = json.Unmarshal([]byte(value), &result); err != nil {
		return apiResponse{}, false
	}
	return result, true
}

func (m *idempotencyManager) tryAcquireLock(ctx context.Context, idempotencyKey string) bool {
	if m.redisClient == nil {
		_, loaded := m.local.LoadOrStore(m.lockKey(idempotencyKey), time.Now().Add(10*time.Second))
		return !loaded
	}
	acquired, err := m.redisClient.SetNX(ctx, m.lockKey(idempotencyKey), "1", 10*time.Second).Result()
	return err == nil && acquired
}

func (m *idempotencyManager) releaseLock(ctx context.Context, idempotencyKey string) {
	if m.redisClient == nil {
		m.local.Delete(m.lockKey(idempotencyKey))
		return
	}
	_ = m.redisClient.Del(ctx, m.lockKey(idempotencyKey)).Err()
}

func (m *idempotencyManager) cacheResponse(ctx context.Context, idempotencyKey string, response apiResponse) {
	if m.redisClient == nil {
		m.local.Store(m.resultKey(idempotencyKey), response)
		return
	}
	payload, err := json.Marshal(response)
	if err != nil {
		return
	}
	if err = m.redisClient.Set(ctx, m.resultKey(idempotencyKey), payload, m.ttl).Err(); err != nil {
		select {
		case m.compensateC <- idemCompensationTask{key: m.resultKey(idempotencyKey), value: string(payload), expire: m.ttl}:
		default:
		}
	}
}

func (m *idempotencyManager) compensationWorker() {
	for task := range m.compensateC {
		for i := 0; i < 3; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
			err := m.redisClient.Set(ctx, task.key, task.value, task.expire).Err()
			cancel()
			if err == nil {
				break
			}
			time.Sleep(time.Duration(i+1) * 200 * time.Millisecond)
		}
	}
}
