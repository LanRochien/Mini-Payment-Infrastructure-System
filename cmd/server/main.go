package main

import (
	"errors"
	"log"
	"os"
	"strconv"
	"time"

	"minifinance/internal/api"
	"minifinance/internal/domain"
	"minifinance/internal/mq"
	"minifinance/internal/service"
	"minifinance/internal/store/memory"
	"minifinance/internal/store/mysql"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	address := os.Getenv("APP_ADDR")
	if address == "" {
		address = ":8080"
	}
	backend := os.Getenv("STORE_BACKEND")
	if backend == "" {
		backend = "memory"
	}

	var store service.Store
	if backend == "mysql" {
		dsn := os.Getenv("MYSQL_DSN")
		if dsn == "" {
			return errors.New("MYSQL_DSN is required when STORE_BACKEND=mysql")
		}
		mysqlStore, err := mysql.NewStore(dsn)
		if err != nil {
			return err
		}
		store = mysqlStore
	} else {
		persistPath := os.Getenv("DATA_FILE")
		if persistPath == "" {
			persistPath = "data/store.json"
		}
		store = memory.NewStoreWithPersistence(persistPath)
	}

	if _, err := store.GetAccount(10001); err != nil {
		store.SeedAccount(domain.Account{ID: 10001, UserID: "buyer_001", AccountType: domain.AccountTypeBuyer, Currency: "CNY", Balance: 1_000_000, FrozenBalance: 0, Status: 1, Version: 0})
	}
	if _, err := store.GetAccount(20001); err != nil {
		store.SeedAccount(domain.Account{ID: 20001, UserID: "merchant_001", AccountType: domain.AccountTypeMerchant, Currency: "CNY", Balance: 0, FrozenBalance: 0, Status: 1, Version: 0})
	}

	svc := service.NewService(store)
	mqEnabled := os.Getenv("ENABLE_RABBITMQ") == "true"
	if mqEnabled {
		rabbitURL := os.Getenv("RABBITMQ_URL")
		if rabbitURL == "" {
			return errors.New("RABBITMQ_URL is required when ENABLE_RABBITMQ=true")
		}
		queueName := os.Getenv("RABBITMQ_QUEUE")
		if queueName == "" {
			queueName = "settlement.trigger"
		}
		dlqName := os.Getenv("RABBITMQ_DLQ")
		if dlqName == "" {
			dlqName = "settlement.dlq"
		}
		rabbit, err := mq.NewRabbitMQ(rabbitURL, queueName, dlqName)
		if err != nil {
			return err
		}
		defer rabbit.Close()

		go func() {
			consumeErr := rabbit.ConsumeSettlement(func(orderNo string) error {
				if _, triggerErr := svc.TriggerSettlement(orderNo); triggerErr != nil && triggerErr != domain.ErrOrderStatusConflict {
					return triggerErr
				}
				_, executeErr := svc.RunSettlement(orderNo)
				if executeErr != nil && executeErr != domain.ErrOrderStatusConflict {
					return executeErr
				}
				return nil
			})
			if consumeErr != nil {
				log.Printf("rabbit consumer failed: %v", consumeErr)
			}
		}()

		interval := 1000
		if raw := os.Getenv("OUTBOX_TICK_MS"); raw != "" {
			if parsed, parseErr := strconv.Atoi(raw); parseErr == nil && parsed > 0 {
				interval = parsed
			}
		}
		go func() {
			ticker := time.NewTicker(time.Duration(interval) * time.Millisecond)
			defer ticker.Stop()
			for range ticker.C {
				messages, pullErr := svc.PullOutboxBatch(100)
				if pullErr != nil && pullErr != domain.ErrNotSupported {
					log.Printf("outbox pull failed: %v", pullErr)
					continue
				}
				for _, message := range messages {
					if publishErr := rabbit.PublishSettlement(message.BizKey); publishErr != nil {
						_ = svc.MarkOutboxFailed(message.MsgID, message.RetryCount+1)
						continue
					}
					_ = svc.MarkOutboxSent(message.MsgID)
				}
			}
		}()
	} else if os.Getenv("ENABLE_OUTBOX_DISPATCHER") != "false" {
		interval := 1000
		if raw := os.Getenv("OUTBOX_TICK_MS"); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				interval = parsed
			}
		}
		go func() {
			ticker := time.NewTicker(time.Duration(interval) * time.Millisecond)
			defer ticker.Stop()
			for range ticker.C {
				count, err := svc.DispatchOutboxBatch(100)
				if err != nil && err != domain.ErrNotSupported {
					log.Printf("outbox dispatch failed: %v", err)
					continue
				}
				if count > 0 {
					log.Printf("outbox dispatched messages: %d", count)
				}
			}
		}()
	}
	router := api.NewRouter(svc)

	return router.Run(address)
}
