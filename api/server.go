package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"

	"github.com/fastclaw-ai/weclaw/ilink"
	"github.com/fastclaw-ai/weclaw/messaging"
)

// Server provides an HTTP API for sending messages.
type Server struct {
	clientsMu        sync.Mutex
	clients          []*ilink.Client
	addr             string
	onLoginConfirmed func(*ilink.Credentials, LoginBinding)
}

// LoginBinding contains FortuneClaw web-account metadata captured when the web
// app confirms QR login through the FortuneClaw backend.
type LoginBinding struct {
	FortuneUserID string
	APIKey        string
}

// NewServer creates an API server.
func NewServer(clients []*ilink.Client, addr string) *Server {
	if addr == "" {
		addr = "127.0.0.1:18011"
	}
	return &Server{clients: clients, addr: addr}
}

// SetLoginConfirmedHook registers a callback that runs after web QR login
// succeeds and credentials are persisted. The start command uses this to start
// a monitor immediately without requiring a service restart.
func (s *Server) SetLoginConfirmedHook(hook func(*ilink.Credentials, LoginBinding)) {
	s.onLoginConfirmed = hook
}

// SendRequest is the JSON body for POST /api/send.
type SendRequest struct {
	To       string `json:"to"`
	Text     string `json:"text,omitempty"`
	MediaURL string `json:"media_url,omitempty"` // image/video/file URL
}

// Run starts the HTTP server. Blocks until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/login/qrcode", s.handleLoginQRCode)
	mux.HandleFunc("/api/login/confirm", s.handleLoginConfirm)
	mux.HandleFunc("/api/send", s.handleSend)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "ok")
	})

	srv := &http.Server{Addr: s.addr, Handler: mux}

	go func() {
		<-ctx.Done()
		srv.Shutdown(context.Background())
	}()

	log.Printf("[api] listening on %s", s.addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	var req SendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}

	if req.To == "" {
		http.Error(w, `"to" is required`, http.StatusBadRequest)
		return
	}
	if req.Text == "" && req.MediaURL == "" {
		http.Error(w, `"text" or "media_url" is required`, http.StatusBadRequest)
		return
	}

	client := s.firstClient()
	if client == nil {
		http.Error(w, "no accounts configured", http.StatusServiceUnavailable)
		return
	}

	ctx := r.Context()

	// Send text if provided
	if req.Text != "" {
		if err := messaging.SendTextReply(ctx, client, req.To, req.Text, "", ""); err != nil {
			log.Printf("[api] send text failed: %v", err)
			http.Error(w, "send text failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		log.Printf("[api] sent text to %s: %q", req.To, req.Text)

		// Extract and send any markdown images embedded in text
		for _, imgURL := range messaging.ExtractImageURLs(req.Text) {
			if err := messaging.SendMediaFromURL(ctx, client, req.To, imgURL, ""); err != nil {
				log.Printf("[api] send extracted image failed: %v", err)
			} else {
				log.Printf("[api] sent extracted image to %s: %s", req.To, imgURL)
			}
		}
	}

	// Send media if provided
	if req.MediaURL != "" {
		if err := messaging.SendMediaFromURL(ctx, client, req.To, req.MediaURL, ""); err != nil {
			log.Printf("[api] send media failed: %v", err)
			http.Error(w, "send media failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		log.Printf("[api] sent media to %s: %s", req.To, req.MediaURL)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleLoginQRCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	qr, err := ilink.FetchQRCode(r.Context())
	if err != nil {
		http.Error(w, "fetch QR code failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	log.Println("[api] issued web QR login code")

	writeJSON(w, map[string]string{
		"qrcode":             qr.QRCode,
		"qrcode_img_content": qr.QRCodeImgContent,
	})
}

func (s *Server) handleLoginConfirm(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		QRCode string `json:"qrcode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if req.QRCode == "" {
		http.Error(w, `"qrcode" is required`, http.StatusBadRequest)
		return
	}
	log.Println("[api] waiting for web QR login confirmation")

	creds, err := ilink.PollQRStatus(r.Context(), req.QRCode, nil)
	if err != nil {
		http.Error(w, "confirm QR code failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	binding := LoginBinding{
		FortuneUserID: strings.TrimSpace(r.Header.Get("X-Fortune-User-ID")),
		APIKey:        strings.TrimSpace(r.Header.Get("Authorization")),
	}
	if binding.FortuneUserID != "" && binding.APIKey == "" {
		http.Error(w, "missing FortuneClaw Authorization for web binding", http.StatusUnauthorized)
		return
	}
	log.Printf("[api] web QR confirmed bot=%s fortune_user_id=%s token_bound=%t", creds.ILinkBotID, binding.FortuneUserID, binding.APIKey != "")
	if err := ilink.SaveCredentials(creds); err != nil {
		http.Error(w, "save credentials failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	s.addClient(ilink.NewClient(creds))
	if s.onLoginConfirmed != nil {
		s.onLoginConfirmed(creds, binding)
	}

	writeJSON(w, map[string]any{
		"status":              "confirmed",
		"ilink_bot_id":        creds.ILinkBotID,
		"ilink_user_id":       creds.ILinkUserID,
		"base_url":            creds.BaseURL,
		"fortune_user_id":     binding.FortuneUserID,
		"fortune_token_bound": binding.APIKey != "",
	})
}

func (s *Server) firstClient() *ilink.Client {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	if len(s.clients) == 0 {
		return nil
	}
	return s.clients[0]
}

func (s *Server) addClient(client *ilink.Client) {
	if client == nil {
		return
	}
	s.clientsMu.Lock()
	s.clients = append(s.clients, client)
	s.clientsMu.Unlock()
}

func writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("[api] write JSON failed: %v", err)
	}
}
