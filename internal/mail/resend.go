package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Resend sends transactional messages without logging credentials or message bodies.
type Resend struct {
	key, from, resetURL string
	client              *http.Client
}

func NewResend(key, from, resetURL string) (*Resend, error) {
	// The Android App Link is registered for this exact origin and path.
	if resetURL != "https://hdatuan.dev/reset-password" || strings.TrimSpace(key) == "" || strings.TrimSpace(from) == "" {
		return nil, errors.New("invalid email configuration")
	}
	return &Resend{key: key, from: from, resetURL: resetURL, client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (s *Resend) SendPasswordReset(ctx context.Context, recipient, token string) error {
	u, err := url.Parse(s.resetURL)
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("token", token)
	u.RawQuery = q.Encode()
	payload := struct {
		From    string   `json:"from"`
		To      []string `json:"to"`
		Subject string   `json:"subject"`
		Text    string   `json:"text"`
	}{s.from, []string{recipient}, "Đặt lại mật khẩu - Cơm Nhà Lá Cành", "Bạn đã yêu cầu đặt lại mật khẩu. Mở liên kết sau trong 30 phút:\n" + u.String() + "\nNếu bạn không yêu cầu, hãy bỏ qua email này."}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.resend.com/emails", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return errors.New("mail provider unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("mail provider rejected request: HTTP %d", resp.StatusCode)
	}
	return nil
}
