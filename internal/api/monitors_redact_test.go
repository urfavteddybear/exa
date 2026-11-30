package api

import (
	"encoding/json"
	"strings"
	"testing"

	"exa/internal/model"
)

func TestRedactMonitorForViewer(t *testing.T) {
	m := model.Monitor{
		Type:      model.MonitorTypeHTTP,
		Target:    "https://admin:hunter2@api.example.com/health",
		PushToken: "push-secret",
		Config:    json.RawMessage(`{"method":"POST","headers":{"Authorization":"Bearer tok-123"},"body":"{\"key\":\"k-456\"}","keyword":"ok"}`),
	}
	redactMonitorForViewer(&m)

	all := m.Target + string(m.Config) + m.PushToken
	for _, secret := range []string{"hunter2", "tok-123", "k-456", "push-secret"} {
		if strings.Contains(all, secret) {
			t.Fatalf("viewer can still see %q: target=%s config=%s", secret, m.Target, m.Config)
		}
	}
	var cfg map[string]any
	if err := json.Unmarshal(m.Config, &cfg); err != nil {
		t.Fatalf("config no longer valid JSON: %v", err)
	}
	// Non-secret settings stay visible so viewers can still read how the check works.
	if cfg["method"] != "POST" || cfg["keyword"] != "ok" || !strings.Contains(m.Target, "api.example.com/health") {
		t.Fatalf("non-secret fields were changed: target=%s config=%s", m.Target, m.Config)
	}
}
