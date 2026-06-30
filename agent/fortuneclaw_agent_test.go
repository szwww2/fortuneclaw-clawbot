package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFortuneClawAgentChatAggregatesSSEAndReusesTopic(t *testing.T) {
	var requests []fortuneClawChatRequest

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("unexpected method: %s", r.Method)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Fatalf("unexpected authorization header: %q", got)
		}
		if got := r.Header.Get("Accept"); got != "text/event-stream" {
			t.Fatalf("unexpected accept header: %q", got)
		}

		var req fortuneClawChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		requests = append(requests, req)

		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(strings.Join([]string{
			"event: progress",
			`data: {"status":"started","topic_id":"topic-123"}`,
			"",
			"event: message",
			`data: {"delta":"你好"}`,
			"",
			"event: message",
			`data: {"delta":{"content":"，这是今天的运势。"}}`,
			"",
			"event: meta",
			`data: {"topic":{"topic_id":"topic-123"}}`,
			"",
			"event: done",
			`data: {"ok":true}`,
			"",
		}, "\n")))
	}))
	defer server.Close()

	ag := NewFortuneClawAgent(FortuneClawAgentConfig{
		Endpoint: server.URL,
		APIKey:   "test-token",
	})

	reply, err := ag.Chat(context.Background(), "wechat-user-1", "看看今天运势")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reply != "你好，这是今天的运势。" {
		t.Fatalf("unexpected reply: %q", reply)
	}

	if _, err := ag.Chat(context.Background(), "wechat-user-1", "那明天呢"); err != nil {
		t.Fatalf("unexpected second chat error: %v", err)
	}

	if len(requests) != 2 {
		t.Fatalf("expected 2 requests, got %d", len(requests))
	}
	if requests[0].TopicID != "" {
		t.Fatalf("first request should not send topic_id, got %q", requests[0].TopicID)
	}
	if requests[0].Channel != "clawbot" || requests[0].Metadata["locale"] != "zh-Hans" {
		t.Fatalf("unexpected default channel/locale: %#v", requests[0])
	}
	if requests[1].TopicID != "topic-123" {
		t.Fatalf("second request should reuse topic_id, got %q", requests[1].TopicID)
	}
}

func TestReadFortuneClawSSEReturnsErrorEvent(t *testing.T) {
	stream := strings.NewReader(strings.Join([]string{
		"event: error",
		`data: {"error":"余额不足"}`,
		"",
	}, "\n"))

	_, err := readFortuneClawSSE(stream)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "余额不足") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestFortuneClawAgentChatWithAPIKeyOverridesDefault(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer bound-token" {
			t.Fatalf("expected bound token, got %q", got)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(strings.Join([]string{
			"event: message",
			`data: {"delta":"ok"}`,
			"",
		}, "\n")))
	}))
	defer server.Close()

	ag := NewFortuneClawAgent(FortuneClawAgentConfig{
		Endpoint: server.URL,
		APIKey:   "default-token",
	})

	reply, err := ag.ChatWithAPIKey(context.Background(), "bot:user", "hello", "bound-token")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reply != "ok" {
		t.Fatalf("unexpected reply: %q", reply)
	}
}

func TestFortuneClawAgentServiceTokenSendsILinkBotID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer service-token" {
			t.Fatalf("expected service token, got %q", got)
		}
		var req fortuneClawChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.ILinkBotID != "bot-1" {
			t.Fatalf("expected ilink bot id bot-1, got %q", req.ILinkBotID)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(strings.Join([]string{
			"event: message",
			`data: {"delta":"ok"}`,
			"",
		}, "\n")))
	}))
	defer server.Close()

	ag := NewFortuneClawAgent(FortuneClawAgentConfig{
		Endpoint:     server.URL,
		APIKey:       "user-token-should-not-be-used",
		ServiceToken: "service-token",
	})

	reply, err := ag.ChatWithAPIKey(context.Background(), "bot-1:wechat-user", "hello", "bound-token-should-not-be-used")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reply != "ok" {
		t.Fatalf("unexpected reply: %q", reply)
	}
}
