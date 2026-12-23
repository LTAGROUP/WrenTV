package notify

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
)

func TestEmail(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r, all, data := bufio.NewReader(conn), "", false
		say := func(s string) { conn.Write([]byte(s + "\r\n")) }
		say("220 hi")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				break
			}
			all += line
			switch {
			case data && line == ".\r\n":
				data = false
				say("250 ok")
			case data:
			case strings.HasPrefix(line, "DATA"):
				data = true
				say("354 go")
			case strings.HasPrefix(line, "QUIT"):
				say("221 bye")
				got <- all
				return
			default:
				say("250 ok")
			}
		}
		got <- all
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	cfg := map[string]string{"host": host, "port": port, "security": "none", "from": "a@example.test", "to": "b@example.test, c@example.test"}
	if _, err := Validate("email", cfg); err != nil {
		t.Fatal(err)
	}
	if err := New(nil, nil).send(context.Background(), "email", cfg, Message{Title: "Disk\r\nBcc: x", Body: "full"}); err != nil {
		t.Fatal(err)
	}
	mail := <-got
	if !strings.Contains(mail, "RCPT TO:<c@example.test>") || strings.Contains(strings.SplitN(mail, "\r\n\r\n", 2)[0], "\nBcc:") || !strings.Contains(mail, "full") {
		t.Fatal(mail)
	}
}
