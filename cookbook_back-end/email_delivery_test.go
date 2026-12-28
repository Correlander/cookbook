package main

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// testMailServer speaks enough SMTP to accept one login and one message per
// connection. It records what it received before and after encryption.
type testMailServer struct {
	address string
	roots   *x509.CertPool
	seen    chan mailSession
}

type mailSession struct {
	login, message   string
	sentUnencrypted  []string
	deliveryAccepted bool
}

func startTestMailServer(t *testing.T, implicit, offerSTARTTLS bool) testMailServer {
	t.Helper()
	// Borrow the certificate that httptest has for 127.0.0.1.
	web := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(web.Close)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	server := testMailServer{address: listener.Addr().String(), roots: x509.NewCertPool(), seen: make(chan mailSession, 1)}
	server.roots.AddCert(web.Certificate())
	config := &tls.Config{Certificates: web.TLS.Certificates}
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		server.seen <- serveMail(conn, config, implicit, offerSTARTTLS)
	}()
	return server
}

func serveMail(conn net.Conn, config *tls.Config, implicit, offerSTARTTLS bool) (session mailSession) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	encrypted := implicit
	if implicit {
		conn = tls.Server(conn, config)
	}
	reader := bufio.NewReader(conn)
	reply := func(text string) { _, _ = fmt.Fprintf(conn, "%s\r\n", text) }
	reply("220 mail.example.test")
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return session
		}
		line = strings.TrimSpace(line)
		if !encrypted {
			session.sentUnencrypted = append(session.sentUnencrypted, strings.Fields(line)[0])
		}
		switch command, rest, _ := strings.Cut(line, " "); command {
		case "EHLO":
			if !encrypted && offerSTARTTLS {
				reply("250-mail.example.test")
				reply("250 STARTTLS")
			} else {
				reply("250-mail.example.test")
				reply("250 AUTH PLAIN")
			}
		case "STARTTLS":
			reply("220 go ahead")
			conn, encrypted = tls.Server(conn, config), true
			reader = bufio.NewReader(conn)
		case "AUTH":
			session.login = rest
			reply("235 ok")
		case "DATA":
			reply("354 go ahead")
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					return session
				}
				if line == ".\r\n" {
					break
				}
				session.message += line
			}
			session.deliveryAccepted = true
			reply("250 ok")
		case "QUIT":
			reply("221 bye")
			return session
		default:
			reply("250 ok")
		}
	}
}

const testSignInLink = "https://cookbook.example/auth/confirm?token=secret"

func TestSMTPDeliversOverBothKindsOfEncryption(t *testing.T) {
	for _, implicit := range []bool{false, true} {
		t.Run(fmt.Sprintf("implicit=%v", implicit), func(t *testing.T) {
			server := startTestMailServer(t, implicit, true)
			sender := smtpEmailSender{address: server.address, from: "cookbook@example.test", username: "mailer", password: "secret", timeout: 5 * time.Second, implicitTLS: implicit, rootCAs: server.roots}
			if err := sender.SendLoginLink("cook@example.test", testSignInLink); err != nil {
				t.Fatal(err)
			}
			session := <-server.seen
			if !session.deliveryAccepted || !strings.Contains(session.message, testSignInLink) || !strings.HasPrefix(session.login, "PLAIN ") {
				t.Fatalf("mail server received %+v", session)
			}
			want := []string{"EHLO", "STARTTLS"}
			if implicit {
				want = nil
			}
			if !reflect.DeepEqual(session.sentUnencrypted, want) {
				t.Fatalf("sent without encryption: %v", session.sentUnencrypted)
			}
		})
	}
}

func TestSMTPNeverSendsWithoutTrustedEncryption(t *testing.T) {
	for _, test := range []struct {
		name                                    string
		serverImplicit, senderImplicit, upgrade bool
		untrusted, wrongName                    bool
	}{
		{name: "no STARTTLS offered"},
		{name: "implicit TLS to a server without it", senderImplicit: true, upgrade: true},
		{name: "STARTTLS with an untrusted certificate", upgrade: true, untrusted: true},
		{name: "implicit TLS with an untrusted certificate", serverImplicit: true, senderImplicit: true, untrusted: true},
		{name: "STARTTLS with another server's certificate", upgrade: true, wrongName: true},
		{name: "implicit TLS with another server's certificate", serverImplicit: true, senderImplicit: true, wrongName: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := startTestMailServer(t, test.serverImplicit, test.upgrade)
			sender := smtpEmailSender{address: server.address, from: "cookbook@example.test", username: "mailer", password: "secret", timeout: time.Second, implicitTLS: test.senderImplicit, rootCAs: server.roots}
			if test.untrusted {
				sender.rootCAs = x509.NewCertPool()
			}
			if test.wrongName {
				_, port, _ := net.SplitHostPort(server.address)
				sender.address = "localhost:" + port
			}
			if err := sender.SendLoginLink("cook@example.test", testSignInLink); err == nil {
				t.Fatal("the email was sent")
			}
			if session := <-server.seen; session.login != "" || session.message != "" || session.deliveryAccepted {
				t.Fatalf("mail server received %+v", session)
			}
		})
	}
}

func TestImplicitTLSTimesOutWaitingForTheServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	started := time.Now()
	sender := smtpEmailSender{address: listener.Addr().String(), from: "cookbook@example.test", timeout: 100 * time.Millisecond, implicitTLS: true}
	if err := sender.SendLoginLink("cook@example.test", testSignInLink); err == nil {
		t.Fatal("a silent server should fail")
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("timeout took %s", elapsed)
	}
}

type countingEmailSender struct {
	sent map[string]int
	fail string
}

func (s countingEmailSender) SendLoginLink(to, _ string) error {
	if to == s.fail {
		return errors.New("mailbox refused")
	}
	s.sent[to]++
	return nil
}

func TestAskingForALinkNeverSaysWhoHasAnAccount(t *testing.T) {
	db := testDatabase(t)
	for _, name := range []string{"known", "busy", "refused"} {
		if _, err := db.Exec(`INSERT INTO users(id,email,display_name,created_at) VALUES(?,?,?,?)`, name, name+"@example.test", name, timestamp()); err != nil {
			t.Fatal(err)
		}
	}
	sender := countingEmailSender{sent: map[string]int{}, fail: "refused@example.test"}
	auth := testAuth(db)
	auth.sender = sender
	handler := handlerWithAuth(db, auth)
	ask := func(name, displayName string) *httptest.ResponseRecorder {
		return callAPI(handler, http.MethodPost, "/api/auth/email", map[string]string{"email": name + "@example.test", "display_name": displayName}, nil)
	}
	for range 5 {
		ask("busy", "")
	}
	known := ask("known", "")
	if known.Code != http.StatusOK {
		t.Fatalf("known address: %d %s", known.Code, known.Body)
	}
	for _, name := range []string{"stranger", "busy", "refused"} {
		got := ask(name, "")
		if got.Code != known.Code || got.Body.String() != known.Body.String() || !reflect.DeepEqual(got.Header(), known.Header()) {
			t.Errorf("%s is answered differently: %d %v %s", name, got.Code, got.Header(), got.Body)
		}
	}
	if want := map[string]int{"known@example.test": 1, "busy@example.test": 5}; !reflect.DeepEqual(sender.sent, want) {
		t.Errorf("emails sent: %v, want %v", sender.sent, want)
	}
	tooLong := strings.Repeat("я", 101)
	if a, b := ask("known", tooLong), ask("stranger", tooLong); a.Code != http.StatusBadRequest || a.Code != b.Code || a.Body.String() != b.Body.String() {
		t.Errorf("a name that is too long tells accounts apart: %d and %d", a.Code, b.Code)
	}
}
