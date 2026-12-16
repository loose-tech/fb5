package fb5

import (
	"context"
	"fmt"
	"log"
	"net/smtp"
	"os"
	"sync"
)

// Sender delivers out-of-band info (codes, links). One interface, swap
// implementations: SMTP in prod, TestSender in dev/tests.
type Sender interface {
	SendEmail(ctx context.Context, to, subject, body string) error
}

// TestSender records the last email instead of sending. Used in dev and tests.
type TestSender struct {
	mu   sync.Mutex
	Last struct{ To, Subject, Body string }
}

func (t *TestSender) SendEmail(ctx context.Context, to, subject, body string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Last.To, t.Last.Subject, t.Last.Body = to, subject, body
	log.Printf("sender(test): to=%s subject=%q body=%q", to, subject, body)
	return nil
}

// SmtpSender sends via SMTP when SMTP_HOST is configured.
type SmtpSender struct {
	addr string
	from string
	auth smtp.Auth
}

func (s *SmtpSender) SendEmail(ctx context.Context, to, subject, body string) error {
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\n\r\n%s",
		s.from, to, subject, body)
	return smtp.SendMail(s.addr, s.auth, s.from, []string{to}, []byte(msg))
}

// NewSender picks the sender from env: SMTP when SMTP_HOST is set, else
// TestSender (dev).
func NewSender() Sender {
	host := os.Getenv("SMTP_HOST")
	if host == "" {
		return &TestSender{}
	}
	port := os.Getenv("SMTP_PORT")
	if port == "" {
		port = "587"
	}
	from := os.Getenv("SMTP_FROM")
	if from == "" {
		from = "noreply@localhost"
	}
	user, pass := os.Getenv("SMTP_USER"), os.Getenv("SMTP_PASS")
	s := &SmtpSender{addr: host + ":" + port, from: from}
	if user != "" {
		s.auth = smtp.PlainAuth("", user, pass, host)
	}
	return s
}
