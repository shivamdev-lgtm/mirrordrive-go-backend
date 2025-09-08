package smtpclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/mail"
	"net/smtp"
	"strconv"

	"github.com/shivamdev-lgtm/go-mirror/models"
)

type ISMTPClient interface {
	SendMail(ctx context.Context, to []string, subject, body string, contentType models.EmailContentType) error
	SendMailTemplate(ctx context.Context, to []string, subject string, templateName models.EmailTemplate, data interface{}) error
}

var (
	ErrCannotParseTemplate = errors.New("cannot parse template")
	ErrExecutingTemplate   = errors.New("error executing template")
)

type SMTPClient struct {
	host       string
	port       int
	username   string
	password   string
	from       string
	senderName string
	auth       *smtp.Auth
	template   *template.Template
}

func NewSMTPClient(ctx context.Context, host string, port int, username, password, from, senderName string) *SMTPClient {
	var auth smtp.Auth
	if username == "" || password == "" {
		slog.WarnContext(ctx, "SMTP username or password is empty. Proceeding without authentication.")
		auth = smtp.Auth(nil)
	} else {
		auth = smtp.PlainAuth("", username, password, host)
	}

	tmpl, err := template.ParseGlob("smtpclient/templates/*.html")
	if err != nil {
		slog.ErrorContext(ctx, "Error parsing email templates", slog.Any("error", err.Error()))
		return nil
	}

	return &SMTPClient{
		host:       host,
		port:       port,
		username:   username,
		password:   password,
		from:       from,
		senderName: senderName,
		auth:       &auth,
		template:   tmpl,
	}
}

func (c *SMTPClient) SendMail(ctx context.Context, to []string, subject, body string, contentType models.EmailContentType) error {
	from := mail.Address{Name: c.senderName, Address: c.from}
	toAddr := mail.Address{Address: to[0]}

	msg := fmt.Sprintf("From: %s\r\n", from.String()) +
		fmt.Sprintf("To: %s\r\n", toAddr.String()) +
		"MIME-Version: 1.0\r\n" +
		fmt.Sprintf("Content-Type: %s; charset=\"UTF-8\"\r\n", string(contentType)) +
		"Subject: " + subject + "\n\n" +
		body

	addr := c.host + ":" + strconv.Itoa(c.port)
	return smtp.SendMail(addr, *c.auth, c.from, to, []byte(msg))
}

func (c *SMTPClient) SendMailTemplate(ctx context.Context, to []string, subject string, templateName models.EmailTemplate, data interface{}) error {
	var out = bytes.Buffer{}
	if err := c.template.ExecuteTemplate(&out, string(templateName), data); err != nil {
		slog.ErrorContext(ctx, "Error executing template", slog.Any("error", err.Error()))
		return ErrExecutingTemplate
	}

	return c.SendMail(ctx, to, subject, out.String(), models.EmailContentTypeHTML)
}
