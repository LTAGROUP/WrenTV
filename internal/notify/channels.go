package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/LTAGROUP/wrentv/internal/netguard"
	"github.com/LTAGROUP/wrentv/internal/redact"
)

// Field is one setting of a channel kind. A secret one is never read back.
type Field struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Secret   bool   `json:"secret"`
	Required bool   `json:"required"`
	Hint     string `json:"hint,omitempty"`
}

// KindInfo describes a kind of channel for the console's form.
type KindInfo struct {
	Kind   string  `json:"kind"`
	Label  string  `json:"label"`
	Fields []Field `json:"fields"`
}

var channelKinds = []KindInfo{
	{"discord", "Discord", []Field{{Name: "url", Label: "Webhook address", Secret: true, Required: true}}},
	{"ntfy", "ntfy", []Field{{Name: "url", Label: "Server", Hint: "Blank uses https://ntfy.sh"}, {Name: "topic", Label: "Topic", Required: true}, {Name: "token", Label: "Access token", Secret: true}}},
	{"email", "Email", []Field{{Name: "host", Label: "Mail server", Required: true}, {Name: "port", Label: "Port", Hint: "587"},
		{Name: "security", Label: "Security", Hint: "starttls, tls or none"}, {Name: "username", Label: "Username"},
		{Name: "password", Label: "Password", Secret: true}, {Name: "from", Label: "From", Required: true}, {Name: "to", Label: "To", Required: true, Hint: "Separate several with commas"}}},
	{"webhook", "Webhook", []Field{{Name: "url", Label: "Address", Secret: true, Required: true}, {Name: "secret", Label: "Signing secret", Secret: true}}},
	{"telegram", "Telegram", []Field{{Name: "token", Label: "Bot token", Secret: true, Required: true}, {Name: "chatId", Label: "Chat id", Required: true}}},
}

// Kinds lists the channel kinds and their settings.
func Kinds() []KindInfo { return channelKinds }

func kindInfo(kind string) (KindInfo, bool) {
	i := slices.IndexFunc(channelKinds, func(k KindInfo) bool { return k.Kind == kind })
	if i < 0 {
		return KindInfo{}, false
	}
	return channelKinds[i], true
}

// FieldError says which setting is wrong.
type FieldError struct{ Field, Message string }

func (e *FieldError) Error() string { return e.Message }

// Validate checks a channel's settings and drops any that aren't its kind's.
func Validate(kind string, cfg map[string]string) (map[string]string, error) {
	info, ok := kindInfo(kind)
	if !ok {
		return nil, &FieldError{"kind", "Choose Discord, ntfy, email, webhook or Telegram."}
	}
	out := map[string]string{}
	for _, f := range info.Fields {
		v := cfg[f.Name]
		if f.Name != "password" {
			v = strings.TrimSpace(v)
		}
		if strings.ContainsAny(v, "\r\n") {
			return nil, &FieldError{f.Name, f.Label + " can't contain a line break."}
		}
		if v == "" {
			if f.Required {
				return nil, &FieldError{f.Name, "Enter the " + strings.ToLower(f.Label) + "."}
			}
			continue
		}
		out[f.Name] = v
	}
	if u := out["url"]; u != "" {
		if _, err := netguard.CheckURL(u); err != nil {
			return nil, &FieldError{"url", err.Error()}
		}
	}
	if kind == "telegram" && strings.ContainsAny(out["token"], "/?# ") {
		return nil, &FieldError{"token", "That doesn't look like a bot token."}
	}
	if kind == "email" {
		if _, err := mail.ParseAddress(out["from"]); err != nil {
			return nil, &FieldError{"from", "Enter a valid sender address."}
		}
		if _, err := mail.ParseAddressList(out["to"]); err != nil {
			return nil, &FieldError{"to", "Enter valid recipient addresses."}
		}
		if p := out["port"]; p != "" {
			if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
				return nil, &FieldError{"port", "The port must be between 1 and 65535."}
			}
		}
		if s := out["security"]; s != "" && s != "starttls" && s != "tls" && s != "none" {
			return nil, &FieldError{"security", "Security must be starttls, tls or none."}
		}
	}
	return out, nil
}

// Message is one alert.
type Message struct {
	Kind, Level, Title, Body, Server string
	At                               int64
}

// telegramAPI is changed by tests.
var telegramAPI = "https://api.telegram.org"

func (s *Service) send(ctx context.Context, kind string, cfg map[string]string, m Message) error {
	text := m.Title
	if m.Body != "" {
		text += "\n" + m.Body
	}
	switch kind {
	case "discord":
		return s.postJSON(ctx, cfg["url"], nil, map[string]any{"content": clip(text, 1900), "allowed_mentions": map[string]any{"parse": []string{}}})
	case "ntfy":
		base := cfg["url"]
		if base == "" {
			base = "https://ntfy.sh"
		}
		headers := map[string]string{}
		if t := cfg["token"]; t != "" {
			headers["Authorization"] = "Bearer " + t
		}
		priority := 3
		if m.Level == "error" {
			priority = 4
		}
		return s.postJSON(ctx, base, headers, map[string]any{"topic": cfg["topic"], "title": m.Title, "message": cmpOr(m.Body, m.Title), "priority": priority})
	case "telegram":
		return s.postJSON(ctx, telegramAPI+"/bot"+cfg["token"]+"/sendMessage", nil, map[string]any{"chat_id": cfg["chatId"], "text": clip(text, 4000)})
	case "webhook":
		payload := map[string]any{"event": m.Kind, "level": m.Level, "title": m.Title, "message": m.Body, "server": m.Server, "timestamp": m.At}
		headers := map[string]string{"X-WrenTV-Event": m.Kind}
		if secret := cfg["secret"]; secret != "" {
			b, _ := json.Marshal(payload)
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write(b)
			headers["X-WrenTV-Signature"] = "sha256=" + hex.EncodeToString(mac.Sum(nil))
		}
		return s.postJSON(ctx, cfg["url"], headers, payload)
	case "email":
		return s.email(ctx, cfg, m.Title, text)
	}
	return errors.New("unknown channel kind")
}

func (s *Service) postJSON(ctx context.Context, address string, headers map[string]string, body any) error {
	u, err := netguard.CheckURL(address)
	if err != nil {
		return err
	}
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(b))
	if err != nil {
		return redact.URL(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "WrenTV-Server")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return redact.URL(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("the service answered %s", resp.Status)
	}
	return nil
}

// email sends over SMTP. A password only ever goes over an encrypted
// connection (or to this machine).
func (s *Service) email(ctx context.Context, cfg map[string]string, subject, body string) error {
	security := cmpOr(cfg["security"], "starttls")
	port := cfg["port"]
	if port == "" {
		port = map[string]string{"tls": "465", "starttls": "587", "none": "25"}[security]
	}
	host := cfg["host"]
	conn, err := netguard.Dial(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline := time.Now().Add(30 * time.Second)
	_ = conn.SetDeadline(deadline)
	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, RootCAs: s.rootCAs}
	if security == "tls" {
		conn = tls.Client(conn, tlsCfg)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()
	if security == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("the mail server doesn't offer STARTTLS: choose tls or none")
		}
		if err := c.StartTLS(tlsCfg); err != nil {
			return err
		}
	}
	if cfg["username"] != "" {
		if err := c.Auth(smtp.PlainAuth("", cfg["username"], cfg["password"], host)); err != nil {
			return err
		}
	}
	from, err := mail.ParseAddress(cfg["from"])
	if err != nil {
		return err
	}
	to, err := mail.ParseAddressList(cfg["to"])
	if err != nil {
		return err
	}
	if err := c.Mail(from.Address); err != nil {
		return err
	}
	names := []string{}
	for _, a := range to {
		if err := c.Rcpt(a.Address); err != nil {
			return err
		}
		names = append(names, a.String())
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	subject = strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)
	fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n",
		from.String(), strings.Join(names, ", "), mime.QEncoding.Encode("utf-8", subject), time.Now().Format(time.RFC1123Z),
		strings.ReplaceAll(body, "\n", "\r\n"))
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func clip(s string, n int) string {
	if len(s) > n {
		return strings.ToValidUTF8(s[:n], "") + "…"
	}
	return s
}

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
