package api

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"minifinance/internal/domain"
)

func createRateLimitMiddleware() gin.HandlerFunc {
	limit := 300
	if raw := os.Getenv("RATE_LIMIT_PER_SEC"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		return localRateLimitMiddleware(limit, time.Second)
	}
	client := redis.NewClient(&redis.Options{Addr: redisAddr})
	contextValue, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Ping(contextValue).Err(); err != nil {
		return localRateLimitMiddleware(limit, time.Second)
	}
	return redisRateLimitMiddleware(client, limit, time.Second)
}

func redisRateLimitMiddleware(client *redis.Client, limit int, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		now := time.Now().Unix()
		key := fmt.Sprintf("rate:%s:%d", c.FullPath(), now)
		contextValue, cancel := context.WithTimeout(c.Request.Context(), 200*time.Millisecond)
		defer cancel()
		count, err := client.Incr(contextValue, key).Result()
		if err != nil {
			c.Next()
			return
		}
		if count == 1 {
			_ = client.Expire(contextValue, key, window).Err()
		}
		if count > int64(limit) {
			writeError(c, domain.ErrRateLimited, domain.ErrRateLimited.Error())
			c.Abort()
			return
		}
		c.Next()
	}
}

func localRateLimitMiddleware(limit int, window time.Duration) gin.HandlerFunc {
	var lock sync.Mutex
	resetAt := time.Now().Add(window)
	counter := 0

	return func(c *gin.Context) {
		lock.Lock()
		now := time.Now()
		if now.After(resetAt) {
			counter = 0
			resetAt = now.Add(window)
		}
		counter += 1
		allowed := counter <= limit
		lock.Unlock()

		if !allowed {
			writeError(c, domain.ErrRateLimited, domain.ErrRateLimited.Error())
			c.Abort()
			return
		}
		c.Next()
	}
}
