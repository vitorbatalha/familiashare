package signaling

import (
	"crypto/ed25519"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// fakeServer imita o servidor PeerJS: responde OPEN e depois só lê. Com answerPings
// falso, ignora os pings do WebSocket, como uma conexão que morreu sem aviso (a rede
// caiu, o PC dormiu e o servidor já esqueceu a pessoa).
func fakeServer(t *testing.T, answerPings bool) {
	t.Helper()
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		if !answerPings {
			ws.SetPingHandler(func(string) error { return nil })
		}
		ws.WriteJSON(wireMsg{Type: "OPEN"})
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)

	oldServer, oldHB, oldLive := server, heartbeatEvery, liveTimeout
	server = "ws" + strings.TrimPrefix(srv.URL, "http")
	heartbeatEvery, liveTimeout = 20*time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { server, heartbeatEvery, liveTimeout = oldServer, oldHB, oldLive })
}

// Regressão: a conexão "zumbi" (sem nenhuma resposta do servidor) tem que ser dada como
// morta para o app reconectar; antes ela ficava aberta para sempre e a pessoa sumia
// para os amigos (e eles para ela) sem nenhum aviso.
func TestDeadConnectionIsDetected(t *testing.T) {
	fakeServer(t, false)
	c, err := dial(Prefix+"aaaaaaaa", "tok")
	if err != nil {
		t.Fatal(err)
	}
	c.listen(func(wireMsg) {})
	select {
	case <-c.done:
		if c.why == nil {
			t.Error("conexão fechou sem motivo registrado")
		}
	case <-time.After(2 * time.Second):
		c.close(nil)
		t.Fatal("conexão sem resposta do servidor não foi dada como morta")
	}
}

func TestLiveConnectionStaysOpen(t *testing.T) {
	fakeServer(t, true)
	c, err := dial(Prefix+"aaaaaaaa", "tok")
	if err != nil {
		t.Fatal(err)
	}
	defer c.close(nil)
	c.listen(func(wireMsg) {})
	select {
	case <-c.done:
		t.Fatalf("conexão viva foi fechada: %v", c.why)
	case <-time.After(5 * liveTimeout):
	}
}

// O token tem que ser o mesmo a cada abertura (para o servidor devolver o código na hora
// depois de uma queda) e diferente para cada chave.
func TestStableToken(t *testing.T) {
	_, k1, _ := ed25519.GenerateKey(nil)
	_, k2, _ := ed25519.GenerateKey(nil)
	a, b := stableToken(k1), stableToken(k2)
	if a != stableToken(k1) {
		t.Error("token mudou para a mesma chave")
	}
	if a == b {
		t.Error("chaves diferentes deram o mesmo token")
	}
	if len(a) != 16 || strings.Trim(a, "abcdefghijklmnopqrstuvwxyz0123456789") != "" {
		t.Errorf("token fora do formato: %q", a)
	}
}

// ID-TAKEOVER (outra conexão com o mesmo código e token assumiu) fecha a conexão com
// errTakenOver, para o Node não tomar o código de volta.
func TestTakeoverClosesConnection(t *testing.T) {
	fakeServer(t, true)
	takeover := make(chan struct{})
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		ws.WriteJSON(wireMsg{Type: "OPEN"})
		<-takeover
		ws.WriteJSON(wireMsg{Type: "ID-TAKEOVER"})
		ws.ReadMessage()
	}))
	defer srv.Close()
	server = "ws" + strings.TrimPrefix(srv.URL, "http")

	c, err := dial(Prefix+"aaaaaaaa", "tok")
	if err != nil {
		t.Fatal(err)
	}
	c.listen(func(wireMsg) {})
	close(takeover)
	select {
	case <-c.done:
		if !errors.Is(c.why, errTakenOver) {
			t.Errorf("motivo = %v, quero errTakenOver", c.why)
		}
	case <-time.After(2 * time.Second):
		c.close(nil)
		t.Fatal("ID-TAKEOVER não fechou a conexão")
	}
}
