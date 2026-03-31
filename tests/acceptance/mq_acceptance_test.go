package acceptance

import (
	"fmt"
	"os"
	"testing"
	"time"

	"minifinance/internal/domain"
	"minifinance/internal/mq"
)

func TestDBAcceptance_MQEndToEndSettlement(t *testing.T) {
	svc := setupMySQLService(t)
	rabbitURL := os.Getenv("RABBITMQ_URL_TEST")
	if rabbitURL == "" {
		t.Skip("RABBITMQ_URL_TEST is empty, skip mq acceptance test")
	}

	timestamp := time.Now().UnixNano()
	buyerID := int64(timestamp%1_000_000_000 + 5_000_000_000)
	merchantID := buyerID + 1
	svcStoreSeed(t, svc, buyerID, merchantID, timestamp)

	queueName := fmt.Sprintf("settlement.trigger.test.%d", timestamp)
	dlqName := fmt.Sprintf("settlement.dlq.test.%d", timestamp)
	rabbit, err := mq.NewRabbitMQ(rabbitURL, queueName, dlqName)
	if err != nil {
		t.Fatalf("init rabbitmq failed: %v", err)
	}
	defer rabbit.Close()

	consumeErr := rabbit.ConsumeSettlement(func(orderNo string) error {
		if _, triggerErr := svc.TriggerSettlement(orderNo); triggerErr != nil && triggerErr != domain.ErrOrderStatusConflict {
			return triggerErr
		}
		_, runErr := svc.RunSettlement(orderNo)
		return runErr
	})
	if consumeErr != nil {
		t.Fatalf("start consumer failed: %v", consumeErr)
	}

	orderNo := fmt.Sprintf("PO_DB_MQ_%d", timestamp)
	_, err = svc.CreatePayment(fmt.Sprintf("idem_db_mq_%d", timestamp), domain.CreatePaymentRequest{
		OrderNo:        orderNo,
		PayerAccountID: buyerID,
		PayeeAccountID: merchantID,
		Amount:         700,
		Currency:       "CNY",
	})
	if err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	published := false
	for time.Now().Before(deadline) {
		messages, pullErr := svc.PullOutboxBatch(50)
		if pullErr != nil {
			t.Fatalf("pull outbox failed: %v", pullErr)
		}
		if len(messages) == 0 {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		for _, message := range messages {
			if publishErr := rabbit.PublishSettlement(message.BizKey); publishErr != nil {
				_ = svc.MarkOutboxFailed(message.MsgID, message.RetryCount+1)
				t.Fatalf("publish outbox failed: %v", publishErr)
			}
			if markErr := svc.MarkOutboxSent(message.MsgID); markErr != nil {
				t.Fatalf("mark outbox sent failed: %v", markErr)
			}
			if message.BizKey == orderNo {
				published = true
			}
		}
		if published {
			break
		}
	}
	if !published {
		t.Fatalf("target order not published to mq in time")
	}

	settleDeadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(settleDeadline) {
		order, getErr := svc.GetPayment(orderNo)
		if getErr != nil {
			t.Fatalf("get payment failed: %v", getErr)
		}
		if order.SettlementStatus == domain.SettlementSuccess {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}

	task, taskErr := svc.GetSettlement(orderNo)
	if taskErr != nil {
		t.Fatalf("query settlement task failed: %v", taskErr)
	}
	t.Fatalf("mq e2e settlement timeout, current task status=%s", task.Status)
}
