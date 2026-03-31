package alert

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestNotifierWebhook(t *testing.T) {
	hit := false
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		hit = true
		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	notifier := &webhookNotifier{client: server.Client(), url: server.URL}
	err := notifier.NotifyDeadLetter(context.Background(), Event{Type: "OUTBOX_DEAD", MsgID: "m1", BizKey: "o1", RetryCount: 3, Error: "x", At: "now"})
	if err != nil {
		t.Fatalf("notify failed: %v", err)
	}
	if !hit {
		t.Fatalf("expected webhook called")
	}
}

func TestNewNotifierFromEnvNoop(t *testing.T) {
	_ = os.Unsetenv("ALERT_WEBHOOK_URL")
	_ = os.Unsetenv("ALERT_SMS_WEBHOOK_URL")
	notifier := NewNotifierFromEnv()
	if err := notifier.NotifyDeadLetter(context.Background(), Event{}); err != nil {
		t.Fatalf("noop should not fail: %v", err)
	}
}
