package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// FortuneClawAgent calls FortuneClaw's /api/chat/stream SSE endpoint.
type FortuneClawAgent struct {
	endpoint     string
	apiKey       string
	serviceToken string
	headers      map[string]string
	channel      string
	locale       string
	httpClient   *http.Client

	mu       sync.Mutex
	topicIDs map[string]string // conversationID -> FortuneClaw topic_id
}

// FortuneClawAgentConfig holds configuration for the FortuneClaw adapter.
type FortuneClawAgentConfig struct {
	Endpoint     string
	APIKey       string
	ServiceToken string
	Headers      map[string]string
	Channel      string
	Locale       string
}

// NewFortuneClawAgent creates an agent that adapts weclaw messages to FortuneClaw.
func NewFortuneClawAgent(cfg FortuneClawAgentConfig) *FortuneClawAgent {
	channel := strings.TrimSpace(cfg.Channel)
	if channel == "" {
		channel = "clawbot"
	}
	locale := strings.TrimSpace(cfg.Locale)
	if locale == "" {
		locale = "zh-Hans"
	}
	return &FortuneClawAgent{
		endpoint:     strings.TrimSpace(cfg.Endpoint),
		apiKey:       strings.TrimSpace(cfg.APIKey),
		serviceToken: strings.TrimSpace(cfg.ServiceToken),
		headers:      cfg.Headers,
		channel:      channel,
		locale:       locale,
		httpClient:   &http.Client{Timeout: 180 * time.Second},
		topicIDs:     make(map[string]string),
	}
}

// Info returns metadata about this agent.
func (a *FortuneClawAgent) Info() AgentInfo {
	return AgentInfo{
		Name:    "fortuneclaw",
		Type:    "fortuneclaw",
		Model:   "fortuneclaw-chat-stream",
		Command: a.endpoint,
	}
}

// SetCwd is a no-op for the FortuneClaw HTTP adapter.
func (a *FortuneClawAgent) SetCwd(_ string) {}

// ResetSession drops the remembered FortuneClaw topic for a weclaw conversation.
func (a *FortuneClawAgent) ResetSession(_ context.Context, conversationID string) (string, error) {
	a.mu.Lock()
	delete(a.topicIDs, conversationID)
	a.mu.Unlock()
	return "", nil
}

// Chat sends one text message to FortuneClaw and returns the aggregated reply.
func (a *FortuneClawAgent) Chat(ctx context.Context, conversationID string, message string) (string, error) {
	return a.chat(ctx, conversationID, message, a.apiKey)
}

// ChatWithAPIKey sends one text message with a request-scoped FortuneClaw token.
// ClawBot bindings use this so each connected bot consumes the bound web user's quota.
func (a *FortuneClawAgent) ChatWithAPIKey(ctx context.Context, conversationID string, message string, apiKey string) (string, error) {
	return a.chat(ctx, conversationID, message, apiKey)
}

func (a *FortuneClawAgent) chat(ctx context.Context, conversationID string, message string, apiKey string) (string, error) {
	if a.endpoint == "" {
		return "", errors.New("fortuneclaw endpoint is empty")
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return "", errors.New("message is empty")
	}

	topicID := a.topicID(conversationID)
	reqBody := fortuneClawChatRequest{
		TopicID:    topicID,
		Message:    message,
		Channel:    a.channel,
		ILinkBotID: a.ilinkBotID(conversationID),
		Metadata: map[string]string{
			"locale": a.locale,
		},
	}
	data, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("marshal FortuneClaw request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoint, bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("create FortuneClaw request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if a.serviceToken != "" {
		req.Header.Set("Authorization", bearerValue(a.serviceToken))
	} else if apiKey != "" {
		req.Header.Set("Authorization", bearerValue(apiKey))
	}
	for k, v := range a.headers {
		req.Header.Set(k, v)
	}

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("call FortuneClaw stream: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("FortuneClaw HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	result, err := readFortuneClawSSE(resp.Body)
	if err != nil {
		return "", err
	}
	if result.topicID != "" {
		a.setTopicID(conversationID, result.topicID)
	}
	text := strings.TrimSpace(result.text)
	if text == "" {
		return "", errors.New("FortuneClaw returned an empty reply")
	}
	return text, nil
}

func (a *FortuneClawAgent) topicID(conversationID string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.topicIDs[conversationID]
}

func (a *FortuneClawAgent) setTopicID(conversationID string, topicID string) {
	if strings.TrimSpace(conversationID) == "" || strings.TrimSpace(topicID) == "" {
		return
	}
	a.mu.Lock()
	a.topicIDs[conversationID] = strings.TrimSpace(topicID)
	a.mu.Unlock()
}

func (a *FortuneClawAgent) ilinkBotID(conversationID string) string {
	if strings.TrimSpace(a.serviceToken) == "" {
		return ""
	}
	before, _, ok := strings.Cut(strings.TrimSpace(conversationID), ":")
	if !ok {
		return ""
	}
	return strings.TrimSpace(before)
}

type fortuneClawChatRequest struct {
	TopicID    string            `json:"topic_id,omitempty"`
	Message    string            `json:"message"`
	Channel    string            `json:"channel"`
	ILinkBotID string            `json:"ilink_bot_id,omitempty"`
	Metadata   map[string]string `json:"metadata,omitempty"`
}

type fortuneClawStreamResult struct {
	text    string
	topicID string
}

func readFortuneClawSSE(r io.Reader) (fortuneClawStreamResult, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var result fortuneClawStreamResult
	eventName := "message"
	var dataLines []string

	flush := func() error {
		if len(dataLines) == 0 {
			eventName = "message"
			return nil
		}
		data := strings.Join(dataLines, "\n")
		dataLines = nil
		defer func() { eventName = "message" }()

		switch eventName {
		case "message":
			chunk := fortuneClawTextDelta(data)
			result.text += chunk
		case "meta", "progress":
			if topicID := fortuneClawTopicID(data); topicID != "" {
				result.topicID = topicID
			}
		case "error":
			return fmt.Errorf("FortuneClaw stream error: %s", fortuneClawErrorMessage(data))
		case "done":
			if !fortuneClawDoneOK(data) {
				return fmt.Errorf("FortuneClaw stream failed: %s", data)
			}
		}
		return nil
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if err := flush(); err != nil {
				return result, err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			value := strings.TrimPrefix(line, "data:")
			if strings.HasPrefix(value, " ") {
				value = strings.TrimPrefix(value, " ")
			}
			dataLines = append(dataLines, value)
		}
	}
	if err := scanner.Err(); err != nil {
		return result, fmt.Errorf("read FortuneClaw SSE: %w", err)
	}
	if err := flush(); err != nil {
		return result, err
	}
	return result, nil
}

func fortuneClawTextDelta(data string) string {
	var payload map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &payload); err != nil {
		return data
	}
	if text, ok := payload["delta"].(string); ok {
		return text
	}
	if delta, ok := payload["delta"].(map[string]any); ok {
		if text, ok := delta["content"].(string); ok {
			return text
		}
	}
	if text, ok := payload["text"].(string); ok {
		return text
	}
	return ""
}

func fortuneClawTopicID(data string) string {
	var payload map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &payload); err != nil {
		return ""
	}
	for _, key := range []string{"topic_id", "topicID"} {
		if topicID, ok := payload[key].(string); ok && strings.TrimSpace(topicID) != "" {
			return strings.TrimSpace(topicID)
		}
	}
	if topic, ok := payload["topic"].(map[string]any); ok {
		for _, key := range []string{"topic_id", "topicID"} {
			if topicID, ok := topic[key].(string); ok && strings.TrimSpace(topicID) != "" {
				return strings.TrimSpace(topicID)
			}
		}
	}
	return ""
}

func fortuneClawErrorMessage(data string) string {
	var payload map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &payload); err != nil {
		return strings.TrimSpace(data)
	}
	for _, key := range []string{"message", "error", "detail"} {
		if msg, ok := payload[key].(string); ok && strings.TrimSpace(msg) != "" {
			return strings.TrimSpace(msg)
		}
	}
	return strings.TrimSpace(data)
}

func fortuneClawDoneOK(data string) bool {
	data = strings.TrimSpace(data)
	if data == "" {
		return true
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		return true
	}
	if ok, exists := payload["ok"].(bool); exists {
		return ok
	}
	if status, exists := payload["status"].(string); exists {
		return status == "ok" || status == "success"
	}
	return true
}

func bearerValue(apiKey string) string {
	apiKey = strings.TrimSpace(apiKey)
	if strings.HasPrefix(strings.ToLower(apiKey), "bearer ") {
		return apiKey
	}
	return "Bearer " + apiKey
}
