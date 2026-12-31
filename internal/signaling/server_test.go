package signaling

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Testes contra o servidor de verdade (server/). Só rodam com FAMILIASHARE_SERVER, ex.:
//
//	cd server && npm run dev
//	FAMILIASHARE_SERVER=ws://127.0.0.1:8787/ws go test ./internal/signaling ./internal/social

func realServer(t *testing.T) {
	t.Helper()
	if os.Getenv("FAMILIASHARE_SERVER") == "" {
		t.Skip("sem FAMILIASHARE_SERVER")
	}
}

func newID() string { return fmt.Sprintf("%st%07d", Prefix, rand.IntN(1e7)) }

type client struct {
	*conn
	got chan wireMsg
}

func connect(t *testing.T, id, token string) *client {
	t.Helper()
	c, err := dial(id, token)
	if err != nil {
		t.Fatalf("conectar: %v", err)
	}
	cl := &client{c, make(chan wireMsg, 500)}
	c.listen(func(m wireMsg) { cl.got <- m })
	t.Cleanup(func() { c.close(nil) })
	return cl
}

func (c *client) next(t *testing.T) wireMsg {
	t.Helper()
	select {
	case m := <-c.got:
		return m
	case <-c.done:
		t.Fatalf("a conexão caiu: %v", c.why)
	case <-time.After(5 * time.Second):
		t.Fatal("nenhuma mensagem chegou")
	}
	return wireMsg{}
}

func (c *client) closed(t *testing.T) error {
	t.Helper()
	select {
	case <-c.done:
		return c.why
	case <-time.After(5 * time.Second):
		t.Fatal("a conexão deveria ter sido fechada")
		return nil
	}
}

func TestServerRelays(t *testing.T) {
	realServer(t)
	ida, idb := newID(), newID()
	a, b := connect(t, ida, "aaaaaaaa1"), connect(t, idb, "bbbbbbbb1")

	// quem recebe vê o código de quem está conectado, não o que a mensagem diz
	a.write(wireMsg{Type: "OFFER", Src: newID(), Dst: idb, Payload: json.RawMessage(`{"t":"ping","d":{"name":"João <3"}}`)})
	m := b.next(t)
	if m.Type != "OFFER" || m.Src != ida || !strings.Contains(string(m.Payload), "João <3") {
		t.Errorf("chegou %+v %s", m, m.Payload)
	}
	// destino offline
	off := newID()
	a.write(wireMsg{Type: "OFFER", Dst: off, Payload: json.RawMessage(`{}`)})
	if m := a.next(t); m.Type != "EXPIRE" || m.Src != off {
		t.Errorf("quero EXPIRE de %s, veio %+v", off, m)
	}
	// quem saiu fica offline na hora
	b.close(nil)
	time.Sleep(300 * time.Millisecond)
	a.write(wireMsg{Type: "OFFER", Dst: idb, Payload: json.RawMessage(`{}`)})
	if m := a.next(t); m.Type != "EXPIRE" || m.Src != idb {
		t.Errorf("depois de sair, quero EXPIRE, veio %+v", m)
	}
}

func TestServerCodeInUse(t *testing.T) {
	realServer(t)
	id := newID()
	a := connect(t, id, "aaaaaaaa1")
	if _, err := dial(id, "outrotoken"); err != errIDTaken {
		t.Errorf("outro token no mesmo código: %v, quero errIDTaken", err)
	}
	a2 := connect(t, id, "aaaaaaaa1") // a mesma instalação voltando
	if why := a.closed(t); why != errTakenOver {
		t.Errorf("a conexão velha fechou com %v, quero errTakenOver", why)
	}
	b := connect(t, newID(), "bbbbbbbb1")
	b.write(wireMsg{Type: "OFFER", Dst: id, Payload: json.RawMessage(`{"t":"ping"}`)})
	if m := a2.next(t); m.Type != "OFFER" {
		t.Errorf("a conexão nova deveria receber, veio %+v", m)
	}
}

func TestServerRefusesBadConnections(t *testing.T) {
	realServer(t)
	for name, h := range map[string]http.Header{
		"sem código":      {"X-Token": {"aaaaaaaa1"}},
		"código inválido": {"X-Id": {"outro-app"}, "X-Token": {"aaaaaaaa1"}},
		"sem token":       {"X-Id": {newID()}},
		"de um site":      {"X-Id": {newID()}, "X-Token": {"aaaaaaaa1"}, "Origin": {"https://example.com"}},
	} {
		ws, resp, err := websocket.DefaultDialer.Dial(server, h)
		if err == nil {
			ws.Close()
			t.Errorf("%s: deveria recusar", name)
		} else if resp == nil || resp.StatusCode < 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestServerLimits(t *testing.T) {
	realServer(t)
	idb := newID()
	b := connect(t, idb, "bbbbbbbb1")
	send := func(c *client, n int) {
		d, _ := json.Marshal(strings.Repeat("x", n))
		c.write(wireMsg{Type: "OFFER", Dst: idb, Payload: d})
	}
	a := connect(t, newID(), "aaaaaaaa1")
	send(a, 34<<10) // a maior foto que o app aceita, em base64
	if m := b.next(t); len(m.Payload) < 34<<10 {
		t.Errorf("a mensagem grande chegou com %d bytes", len(m.Payload))
	}
	send(a, 70<<10)
	a.closed(t)

	c := connect(t, newID(), "cccccccc1")
	for range 300 { // sala cheia: não pode cair
		send(c, 100)
	}
	for range 300 {
		b.next(t)
	}
	for range 600 { // enxurrada
		send(c, 100)
	}
	c.closed(t)
}

// O servidor responde os pings: uma conexão parada não é dada como morta.
func TestServerKeepsIdleConnection(t *testing.T) {
	realServer(t)
	old := liveTimeout
	liveTimeout = 5 * time.Second
	defer func() { liveTimeout = old }()
	a := connect(t, newID(), "aaaaaaaa1")
	select {
	case <-a.done:
		t.Fatalf("conexão parada caiu: %v", a.why)
	case <-time.After(12 * time.Second):
	}
}
