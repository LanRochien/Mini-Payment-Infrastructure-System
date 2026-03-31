package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

type Event struct {
	Type       string `json:"type"`
	MsgID      string `json:"msg_id"`
	BizKey     string `json:"biz_key"`
	RetryCount int    `json:"retry_count"`
	Error      string `json:"error"`
	At         string `json:"at"`
}

type Notifier interface {
	NotifyDeadLetter(ctx context.Context, event Event) error
}

type noopNotifier struct{}

func (noopNotifier) NotifyDeadLetter(ctx context.Context, event Event) error {
	return nil
}

type webhookNotifier struct {
	client *http.Client
	url    string
}

type multiNotifier struct {
	notifiers []Notifier
}

func NewNotifierFromEnv() Notifier {
	webhookURL := strings.TrimSpace(os.Getenv("ALERT_WEBHOOK_URL"))
	smsWebhookURL := strings.TrimSpace(os.Getenv("ALERT_SMS_WEBHOOK_URL"))
	notifiers := make([]Notifier, 0, 2)
	if webhookURL != "" {
		notifiers = append(notifiers, &webhookNotifier{client: &http.Client{Timeout: 2 * time.Second}, url: webhookURL})
	}
	if smsWebhookURL != "" {
		notifiers = append(notifiers, &webhookNotifier{client: &http.Client{Timeout: 2 * time.Second}, url: smsWebhookURL})
	}
	if len(notifiers) == 0 {
		return noopNotifier{}
	}
	if len(notifiers) == 1 {
		return notifiers[0]
	}
	return &multiNotifier{notifiers: notifiers}
}

func (w *webhookNotifier) NotifyDeadLetter(ctx context.Context, event Event) error {
	if w == nil || w.url == "" {
		return errors.New("invalid webhook notifier")
	}
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := w.client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		return fmt.Errorf("webhook status=%d", response.StatusCode)
	}
	return nil
}

func (m *multiNotifier) NotifyDeadLetter(ctx context.Context, event Event) error {
	if m == nil {
		return nil
	}
	for _, notifier := range m.notifiers {
		if err := notifier.NotifyDeadLetter(ctx, event); err != nil {
			return err
		}
	}
	return nil
}
