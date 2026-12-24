package social

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/vitorbatalha/familiashare/internal/config"
)

func autoStopSvc(members ...string) *Service {
	a := &Service{cfg: config.Config{StopAlone: true, StopUnwatched: true, StopInTray: true}, as: autoStop{focus: map[string]bool{}}}
	r := &Room{Owner: "eu"}
	for _, m := range append([]string{"eu"}, members...) {
		r.Members = append(r.Members, Member{Code: m})
	}
	a.room = r
	return a
}

// run avança o relógio de segundo em segundo, como o tick, e devolve o motivo da parada.
func run(a *Service, t0 time.Time, d time.Duration, watchers ...string) string {
	for t := t0; !t.After(t0.Add(d)); t = t.Add(time.Second) {
		if msg := a.checkAutoStop(t, true, watchers); msg != "" {
			return msg
		}
	}
	return ""
}

func TestAutoStopAlone(t *testing.T) {
	a := autoStopSvc()
	t0 := time.Now()
	if msg := run(a, t0, autoStopAfter-2*time.Second); msg != "" {
		t.Fatalf("parou antes dos 5 min: %q", msg)
	}
	if msg := run(a, t0.Add(autoStopAfter-time.Second), 2*time.Second); !strings.Contains(msg, "sozinho") {
		t.Errorf("deveria parar por estar sozinho, veio %q", msg)
	}
	a = autoStopSvc()
	a.cfg.StopAlone, a.cfg.StopUnwatched = false, false
	if msg := run(a, t0, autoStopAfter+time.Minute); msg != "" {
		t.Errorf("com as opções desligadas não pode parar: %q", msg)
	}
}

func TestAutoStopUnwatchedUsesVisibility(t *testing.T) {
	t0 := time.Now()
	// alguém na sala, sem assistir
	a := autoStopSvc("bia")
	if msg := run(a, t0, autoStopAfter+time.Second); !strings.Contains(msg, "ninguém assistiu") {
		t.Errorf("deveria parar sem ninguém assistindo, veio %q", msg)
	}
	// assistindo, versão antiga (nunca mandou "focus"): conta como assistindo
	a = autoStopSvc("bia")
	if msg := run(a, t0, autoStopAfter+time.Minute, "bia"); msg != "" {
		t.Errorf("quem assiste sem avisar conta como assistindo: %q", msg)
	}
	// assistindo com o app escondido
	a = autoStopSvc("bia")
	a.onFocus("bia", json.RawMessage(`{"on":false,"vis":true}`))
	if msg := run(a, t0, autoStopAfter+time.Second, "bia"); !strings.Contains(msg, "ninguém assistiu") {
		t.Errorf("app escondido não conta como assistindo, veio %q", msg)
	}
	// voltar a aparecer no meio zera a contagem
	a = autoStopSvc("bia")
	a.onFocus("bia", json.RawMessage(`{"on":false,"vis":true}`))
	run(a, t0, 4*time.Minute, "bia")
	a.onFocus("bia", json.RawMessage(`{"on":true,"vis":true}`))
	a.checkAutoStop(t0.Add(4*time.Minute+time.Second), true, []string{"bia"})
	a.onFocus("bia", json.RawMessage(`{"on":false,"vis":true}`))
	if msg := run(a, t0.Add(4*time.Minute+2*time.Second), 4*time.Minute, "bia"); msg != "" {
		t.Errorf("a contagem deveria recomeçar quando o app volta a aparecer: %q", msg)
	}
	// "focus" de quem não está na sala é ignorado
	a = autoStopSvc("bia")
	a.onFocus("estranho", json.RawMessage(`{"on":false,"vis":true}`))
	if _, ok := a.as.focus["estranho"]; ok {
		t.Error("aviso de quem não está na sala não pode ser guardado")
	}
}

func TestAutoStopInTray(t *testing.T) {
	t0 := time.Now()
	a := autoStopSvc("bia")
	a.as.inTray = true
	if msg := run(a, t0, autoStopAfter+time.Second, "bia"); !strings.Contains(msg, "bandeja") {
		t.Errorf("deveria parar escondido na bandeja, veio %q", msg)
	}
	// parar de transmitir zera tudo
	a = autoStopSvc()
	run(a, t0, 4*time.Minute)
	a.checkAutoStop(t0.Add(4*time.Minute), false, nil)
	if msg := run(a, t0.Add(4*time.Minute+time.Second), 2*time.Minute); msg != "" {
		t.Errorf("uma transmissão nova começa a contagem do zero: %q", msg)
	}
}

func TestFocusMessageReachesStreamer(t *testing.T) {
	b := newBus()
	ana, beto := join(b, "Ana", "anaaaaaa"), join(b, "Beto", "betoooo2")
	befriend(t, ana, beto)
	ana.CreateRoom(true)
	beto.Join(ana.code)
	eventually(t, "Beto na sala", func() bool { return roomMembers(ana) == 2 })
	beto.WatchShown(ana.code, false)
	eventually(t, "Ana sabe que o app do Beto não está à vista", func() bool {
		ana.mu.Lock()
		defer ana.mu.Unlock()
		on, ok := ana.as.focus[beto.code]
		return ok && !on
	})
}

// Regressão: quem transmite também assiste à própria tela na sala (selfView), e essa
// prévia aparece entre os espectadores. Ela não conta como alguém assistindo; contando, a
// opção "Ninguém assistindo" nunca parava a transmissão.
func TestAutoStopIgnoresOwnPreview(t *testing.T) {
	a := autoStopSvc("bia")
	a.cfg.MyCode = "eu"
	if msg := run(a, time.Now(), autoStopAfter+time.Second, "eu"); !strings.Contains(msg, "ninguém assistiu") {
		t.Errorf("a própria prévia não conta como espectador, veio %q", msg)
	}
	a = autoStopSvc("bia")
	a.cfg.MyCode = "eu"
	if msg := run(a, time.Now(), autoStopAfter+time.Minute, "eu", "bia"); msg != "" {
		t.Errorf("com a Bia assistindo não pode parar: %q", msg)
	}
}

// O caminho inteiro, pelo relógio do próprio Service: a transmissão para, a sala fica
// sabendo e a pessoa é avisada no app e por notificação.
func TestAutoStopEndToEnd(t *testing.T) {
	b := newBus()
	ana, beto := join(b, "Ana", "anaaaaaa"), join(b, "Beto", "betoooo2")
	befriend(t, ana, beto)
	ana.CreateRoom(true)
	beto.Join(ana.code)
	eventually(t, "Beto na sala", func() bool { return roomMembers(ana) == 2 && roomMembers(beto) == 2 })
	notified := make(chan string, 4)
	ana.SetNotifier(func(_, text string) { notified <- text })
	ana.setStreaming(true)
	streaming := func(p *person) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		m := p.room.member(ana.code)
		return m != nil && m.Streaming
	}
	eventually(t, "Beto vê que a Ana transmite", func() bool { return streaming(beto) })

	ana.mu.Lock()
	ana.cfg.StopUnwatched = true
	ana.as.unwatched = time.Now().Add(-autoStopAfter) // ninguém assiste há 5 min
	ana.host.mu.Lock()
	ana.host.live, ana.host.watchers = true, []string{ana.code} // só a própria prévia
	ana.host.mu.Unlock()
	ana.mu.Unlock()

	select {
	case msg := <-notified:
		if !strings.Contains(msg, "ninguém assistiu") {
			t.Errorf("motivo errado: %q", msg)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a transmissão deveria ter parado sozinha")
	}
	if ana.host.Stats().State != "idle" {
		t.Error("o transmissor deveria ter parado")
	}
	eventually(t, "Beto vê que a Ana parou", func() bool { return !streaming(beto) })
	eventually(t, "Ana é avisada no app", hasNotice(ana, "ninguém assistiu"))
}

// Regressão: a 0.8.0 avisa o foco. Assistindo na segunda tela com um jogo em foco, ela
// manda "não" sem "vis", e a transmissão parava com a pessoa olhando.
func TestAutoStopIgnoresFocusFrom080(t *testing.T) {
	a := autoStopSvc("bia")
	a.onFocus("bia", json.RawMessage(`{"on":false}`))
	if msg := run(a, time.Now(), autoStopAfter+time.Minute, "bia"); msg != "" {
		t.Errorf("sem foco não quer dizer que não está assistindo: %q", msg)
	}
}
