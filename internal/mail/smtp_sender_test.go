package mail

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSMTPSender_SendsVerificationOverLocalServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	var (
		mu      sync.Mutex
		rawData string
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
		write := func(line string) {
			_, _ = rw.WriteString(line + "\r\n")
			_ = rw.Flush()
		}
		write("220 localhost ESMTP test")
		inData := false
		var buf strings.Builder
		for {
			line, err := rw.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if inData {
				if line == "." {
					mu.Lock()
					rawData = buf.String()
					mu.Unlock()
					inData = false
					write("250 OK queued")
					continue
				}
				buf.WriteString(line + "\n")
				continue
			}
			upper := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				write("250-localhost")
				write("250 OK")
			case strings.HasPrefix(upper, "MAIL FROM:"):
				write("250 OK")
			case strings.HasPrefix(upper, "RCPT TO:"):
				write("250 OK")
			case upper == "DATA":
				inData = true
				write("354 Start mail input")
			case upper == "QUIT":
				write("221 Bye")
				return
			default:
				write("250 OK")
			}
		}
	}()

	addr := ln.Addr().(*net.TCPAddr)
	sender, err := NewSMTPSender(SMTPConfig{
		Host:    "127.0.0.1",
		Port:    addr.Port,
		From:    "no-reply@comnhalacanh.local",
		Timeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewSMTPSender: %v", err)
	}

	err = sender.SendVerification(context.Background(), VerificationEmail{
		To:          "an@example.com",
		DisplayName: "Nguyễn An",
		Code:        "012345",
		ExpiresIn:   10 * time.Minute,
	})
	if err != nil {
		t.Fatalf("SendVerification: %v", err)
	}
	<-done

	mu.Lock()
	got := rawData
	mu.Unlock()

	if !strings.Contains(got, "012345") {
		t.Fatalf("expected code in message body")
	}
	if !strings.Contains(got, "To: an@example.com") {
		t.Fatalf("expected recipient header")
	}
	if !strings.Contains(got, "10 phút") {
		t.Fatalf("expected expiration minutes")
	}
}

func TestSMTPSender_RejectsCRLFInjection(t *testing.T) {
	if _, err := NewSMTPSender(SMTPConfig{Host: "127.0.0.1", Port: 25, From: "a@b.com\r\nBcc: evil@c.com"}); err == nil {
		t.Fatal("expected error for CRLF in From")
	}
	sender, _ := NewSMTPSender(SMTPConfig{Host: "127.0.0.1", Port: 25, From: "a@b.com"})
	err := sender.SendVerification(context.Background(), VerificationEmail{
		To:        "ok@b.com\r\nBcc: evil@c.com",
		Code:      "012345",
		ExpiresIn: 10 * time.Minute,
	})
	if err == nil {
		t.Fatal("expected error for CRLF in To")
	}
}

func TestSMTPSender_UnavailablePortReturnsErrorWithoutLeakingCode(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	sender, _ := NewSMTPSender(SMTPConfig{Host: "127.0.0.1", Port: port, From: "a@b.com", Timeout: time.Second})
	err = sender.SendVerification(context.Background(), VerificationEmail{
		To:        "secret-user@example.com",
		Code:      "987654",
		ExpiresIn: 10 * time.Minute,
	})
	if err == nil {
		t.Fatal("expected error on closed port")
	}
	msg := fmt.Sprint(err)
	if strings.Contains(msg, "987654") || strings.Contains(msg, "secret-user@example.com") {
		t.Fatalf("error leaked sensitive data: %s", msg)
	}
}

func TestFormatAccountExistsMessage_ContainsNoVerificationCode(t *testing.T) {
	body := formatAccountExistsMessage("no-reply@comnhalacanh.local", "an@example.com", AccountExistsEmail{
		To:          "an@example.com",
		DisplayName: "Nguyễn An",
	})
	if !strings.Contains(body, "To: an@example.com") {
		t.Fatal("expected recipient header")
	}
	if !strings.Contains(body, "đăng nhập") {
		t.Fatal("expected sign-in instruction")
	}
	if strings.Contains(body, "Mã xác minh email của bạn là") {
		t.Fatal("account-exists notice must not contain a verification code prompt")
	}
}
