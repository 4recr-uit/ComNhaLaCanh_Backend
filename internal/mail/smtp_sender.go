package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// SMTPConfig holds connection settings for an SMTP relay or local mail catcher (e.g. Mailpit).
type SMTPConfig struct {
	Host       string
	Port       int
	From       string
	Username   string
	Password   string
	Timeout    time.Duration
	RequireTLS bool
	// AllowInsecureAuth permits SMTP AUTH without TLS (for local test servers only).
	AllowInsecureAuth bool
}

// SMTPSender delivers verification emails over SMTP with bounded timeouts.
type SMTPSender struct {
	cfg SMTPConfig
}

// NewSMTPSender validates the minimum configuration and returns an SMTPSender.
func NewSMTPSender(cfg SMTPConfig) (*SMTPSender, error) {
	cfg.Host = strings.TrimSpace(cfg.Host)
	cfg.From = strings.TrimSpace(cfg.From)
	if cfg.Host == "" {
		return nil, errors.New("smtp host is required")
	}
	if cfg.Port <= 0 || cfg.Port > 65535 {
		return nil, errors.New("smtp port must be between 1 and 65535")
	}
	if cfg.From == "" || containsCRLF(cfg.From) {
		return nil, errors.New("smtp from address is invalid")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	return &SMTPSender{cfg: cfg}, nil
}

// SendVerification sends a UTF-8 plain text email containing the verification code.
// It never logs or returns the message content, recipient address, or SMTP credentials.
func (s *SMTPSender) SendVerification(ctx context.Context, msg VerificationEmail) error {
	to := strings.TrimSpace(msg.To)
	if to == "" || containsCRLF(to) {
		return fmt.Errorf("%w: invalid recipient", ErrUnavailable)
	}
	if len(msg.Code) != 6 {
		return fmt.Errorf("%w: invalid code length", ErrUnavailable)
	}
	return s.sendRaw(ctx, to, formatVerificationMessage(s.cfg.From, to, msg))
}

// SendAccountExistsNotice tells the mailbox owner their email already has an account
// and directs them to sign in, without sending a verification code that cannot work.
func (s *SMTPSender) SendAccountExistsNotice(ctx context.Context, msg AccountExistsEmail) error {
	to := strings.TrimSpace(msg.To)
	if to == "" || containsCRLF(to) {
		return fmt.Errorf("%w: invalid recipient", ErrUnavailable)
	}
	return s.sendRaw(ctx, to, formatAccountExistsMessage(s.cfg.From, to, msg))
}

func (s *SMTPSender) sendRaw(ctx context.Context, to, body string) error {
	timeout := s.cfg.Timeout
	if deadline, ok := ctx.Deadline(); ok {
		if rem := time.Until(deadline); rem < timeout {
			timeout = rem
		}
	}
	if timeout <= 0 {
		return fmt.Errorf("%w: context deadline exceeded", ErrUnavailable)
	}

	sendCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	addr := net.JoinHostPort(s.cfg.Host, fmt.Sprintf("%d", s.cfg.Port))
	dialer := &net.Dialer{Timeout: timeout}

	var (
		conn net.Conn
		err  error
	)
	if s.cfg.Port == 465 {
		tlsDialer := &tls.Dialer{
			NetDialer: dialer,
			Config:    &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12},
		}
		conn, err = tlsDialer.DialContext(sendCtx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(sendCtx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("%w: dial failed", ErrUnavailable)
	}
	if deadline, ok := sendCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	client, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("%w: handshake failed", ErrUnavailable)
	}
	defer func() { _ = client.Close() }()

	if s.cfg.Port != 465 {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
				return fmt.Errorf("%w: starttls failed", ErrUnavailable)
			}
		} else if s.cfg.RequireTLS {
			return fmt.Errorf("%w: starttls required but not supported", ErrUnavailable)
		}
	}

	if s.cfg.Username != "" {
		if !s.cfg.AllowInsecureAuth && s.cfg.Port != 465 {
			state, ok := client.TLSConnectionState()
			if !ok || !state.HandshakeComplete {
				return fmt.Errorf("%w: refusing smtp auth without tls", ErrUnavailable)
			}
		}
		auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("%w: auth failed", ErrUnavailable)
		}
	}

	if err := client.Mail(s.cfg.From); err != nil {
		return fmt.Errorf("%w: mail from rejected", ErrUnavailable)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("%w: rcpt to rejected", ErrUnavailable)
	}

	wc, err := client.Data()
	if err != nil {
		return fmt.Errorf("%w: data command rejected", ErrUnavailable)
	}

	if _, err := wc.Write([]byte(body)); err != nil {
		_ = wc.Close()
		return fmt.Errorf("%w: write failed", ErrUnavailable)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("%w: message rejected", ErrUnavailable)
	}

	_ = client.Quit()
	return nil
}

func formatVerificationMessage(from, to string, msg VerificationEmail) string {
	minutes := int(msg.ExpiresIn.Minutes())
	if minutes < 1 {
		minutes = 1
	}
	name := sanitizeHeader(msg.DisplayName)
	greeting := "Xin chào,"
	if name != "" {
		greeting = "Xin chào " + name + ","
	}
	return strings.Join([]string{
		"From: " + from,
		"To: " + to,
		"Subject: =?UTF-8?B?TcOjIHjDoWMgbWluaCBDxqFtIE5ow6AgTMOhIEPDoG5o?=",
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: 8bit",
		"",
		greeting,
		"",
		fmt.Sprintf("Mã xác minh email của bạn là: %s", msg.Code),
		fmt.Sprintf("Mã có hiệu lực trong %d phút.", minutes),
		"",
		"Nếu bạn không yêu cầu đăng ký tài khoản Cơm Nhà Lá Cành, hãy bỏ qua email này.",
		"",
	}, "\r\n")
}

func formatAccountExistsMessage(from, to string, msg AccountExistsEmail) string {
	name := sanitizeHeader(msg.DisplayName)
	greeting := "Xin chào,"
	if name != "" {
		greeting = "Xin chào " + name + ","
	}
	return strings.Join([]string{
		"From: " + from,
		"To: " + to,
		"Subject: =?UTF-8?B?RW1haWwgxJHDoyDEkcaw4bujYyDEkcSDbmcga8O9IHThuqFpIEPGoW0gTmjDoCBMw6AgQ8Ogbmg=?=",
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: 8bit",
		"",
		greeting,
		"",
		"Email này đã được dùng để đăng ký một tài khoản Cơm Nhà Lá Cành.",
		"Nếu là bạn, vui lòng quay lại ứng dụng và đăng nhập bằng mật khẩu hiện có.",
		"Không có mã xác minh mới nào được cấp và mật khẩu hiện tại của bạn không bị thay đổi.",
		"",
		"Nếu bạn không thực hiện yêu cầu này, hãy bỏ qua email này.",
		"",
	}, "\r\n")
}

func containsCRLF(s string) bool {
	return strings.ContainsAny(s, "\r\n")
}

func sanitizeHeader(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}
