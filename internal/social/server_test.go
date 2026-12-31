package social

import (
	"crypto/rand"
	"os"
	"testing"
	"time"

	"github.com/vitorbatalha/familiashare/internal/config"
	"github.com/vitorbatalha/familiashare/internal/media"
	"github.com/vitorbatalha/familiashare/internal/signaling"
)

// O caminho inteiro contra o servidor de verdade (server/). Só roda com
// FAMILIASHARE_SERVER (ver internal/signaling/server_test.go).
func TestFriendsThroughRealServer(t *testing.T) {
	if os.Getenv("FAMILIASHARE_SERVER") == "" {
		t.Skip("sem FAMILIASHARE_SERVER")
	}
	mk := func(name string) *person {
		c := config.Config{Name: name}
		c.Normalize()
		p := &person{code: c.MyCode, host: &fakeHost{}, ui: &uiEvents{}, av: &fakeAvatars{mine: map[string][]byte{}, got: map[string]string{}}}
		p.Service = New(c, func(config.Config) {}, p.host, p.ui.add)
		p.SetAvatars(p.av)
		p.Run(signaling.Start(c.MyCode, c.PrivateKey(), p.OnMessage, p.OnConnected))
		return p
	}
	online := func(p *person, code string) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return time.Since(p.lastSeen[code]) < onlineTimeout
	}
	wait := func(what string, f func() bool) {
		t.Helper()
		for s := time.Now(); !f(); time.Sleep(50 * time.Millisecond) {
			if time.Since(s) > 10*time.Second {
				t.Fatalf("não aconteceu: %s", what)
			}
		}
	}
	a, b := mk("Ana"), mk("Beto")
	wait("os dois conectados", func() bool { return a.net.Status() == "" && b.net.Status() == "" })
	a.AddFriend(b.code)
	wait("pedido de amizade chega", func() bool { return len(b.State().Requests) == 1 })
	b.AnswerRequest(a.code, true)
	wait("amigos online um para o outro", func() bool { return online(a, b.code) && online(b, a.code) })
	photo := make([]byte, media.MaxMyAvatarBytes)
	rand.Read(photo)
	h := setPhoto(a, photo)
	wait("foto chega", func() bool { return b.av.AvatarHash(a.code) == h })
	a.CreateRoom(true)
	b.Join(a.code)
	wait("Beto na sala", func() bool { return roomMembers(a) == 2 && roomMembers(b) == 2 })
	b.SignalFromUI(a.code, "watch", "", nil)
	wait("pedido para assistir chega", func() bool {
		a.host.mu.Lock()
		defer a.host.mu.Unlock()
		return len(a.host.watched) == 1
	})
	time.Sleep(onlineTimeout + 5*time.Second) // sem pong a cada ping, a presença não pode expirar
	if !online(a, b.code) || !online(b, a.code) || roomMembers(b) != 2 {
		t.Error("deveriam continuar online e na sala")
	}
}
