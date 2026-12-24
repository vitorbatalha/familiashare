package social

// Parar a transmissão sozinho (Configurações → Geral, ligados por padrão): depois de
// autoStopAfter sozinho na sala, sem ninguém assistindo com o app à vista, ou com o app
// escondido na bandeja. Evita transmitir à toa, gastando o upload e a GPU, quando a
// pessoa esqueceu a tela ligada.
//
// "Assistindo com o app à vista": quem assiste avisa (mensagem "focus") se a janela dele
// aparece na tela, mesmo sem foco (ver winapi.WindowShown). Quem nunca avisou (até a
// 0.7.1) conta como assistindo, para a transmissão nunca parar por engano. A 0.8.0 avisava
// o foco, e quem assistia na segunda tela enquanto jogava parecia ausente: o "não" dela
// (sem "vis") também não vale.

import (
	"encoding/json"
	"log"
	"time"
)

const autoStopAfter = 5 * time.Minute

type autoStop struct {
	alone, unwatched, hidden time.Time       // desde quando cada condição vale (zero = não vale)
	inTray                   bool            // janela escondida na bandeja
	focus                    map[string]bool // espectador → app à vista (ausente = conta como assistindo)
	notify                   func(title, text string)
}

// SetNotifier define como avisar fora do app (notificação do Windows) que a transmissão
// parou sozinha, já que a pessoa pode não estar olhando o app.
func (a *Service) SetNotifier(f func(title, text string)) {
	a.mu.Lock()
	a.as.notify = f
	a.mu.Unlock()
}

// SetHiddenInTray: a janela foi escondida na bandeja (true) ou voltou (false).
func (a *Service) SetHiddenInTray(hidden bool) {
	a.mu.Lock()
	a.as.inTray = hidden
	a.mu.Unlock()
}

// SetAutoStop liga ou desliga uma das opções: "alone", "unwatched" ou "tray".
func (a *Service) SetAutoStop(kind string, on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch kind {
	case "alone":
		a.cfg.StopAlone = on
	case "unwatched":
		a.cfg.StopUnwatched = on
	case "tray":
		a.cfg.StopInTray = on
	default:
		return
	}
	a.persist()
}

// WatchShown avisa a quem transmite (owner) se a janela desta pessoa está à vista enquanto
// ela assiste a tela dele. A página chama ao começar a assistir, quando o foco muda e de
// tempos em tempos. O nome da mensagem é de quando ela levava o foco (0.8.0), que lê só o
// "on": por isso quem ainda transmite nela também passa a receber a informação certa.
func (a *Service) WatchShown(owner string, shown bool) {
	a.net.Send(owner, "focus", map[string]bool{"on": shown, "vis": true})
}

// onFocus registra se um espectador tem o app à vista (com a.mu travado).
func (a *Service) onFocus(src string, d json.RawMessage) {
	if a.room == nil || a.room.member(src) == nil {
		return
	}
	var x struct {
		On  bool `json:"on"`
		Vis bool `json:"vis"` // "on" fala da janela à vista, e não do foco (depois da 0.8.0)
	}
	if json.Unmarshal(d, &x) == nil {
		a.as.focus[src] = x.On || !x.Vis
	}
}

// checkAutoStop diz se a transmissão deve parar agora e por quê ("" = não). watchers
// são os códigos de quem está conectado à transmissão. Com a.mu travado.
func (a *Service) checkAutoStop(now time.Time, streaming bool, watchers []string) string {
	s := &a.as
	if !streaming {
		s.alone, s.unwatched, s.hidden = time.Time{}, time.Time{}, time.Time{}
		clear(s.focus)
		return ""
	}
	watching := 0
	seen := map[string]bool{}
	for _, w := range watchers {
		if w == a.cfg.MyCode {
			continue // a prévia da minha própria tela na sala (selfView)
		}
		seen[w] = true
		if on, ok := s.focus[w]; !ok || on {
			watching++
		}
	}
	for w := range s.focus { // quem parou de assistir: começa do zero se voltar
		if !seen[w] {
			delete(s.focus, w)
		}
	}
	since := func(t *time.Time, cond bool) bool {
		switch {
		case !cond:
			*t = time.Time{}
		case t.IsZero():
			*t = now
		}
		return cond && now.Sub(*t) >= autoStopAfter
	}
	alone := since(&s.alone, a.room == nil || len(a.room.Members) <= 1)
	unwatched := since(&s.unwatched, watching == 0)
	hidden := since(&s.hidden, s.inTray)
	switch {
	case a.cfg.StopAlone && alone:
		return "A transmissão foi encerrada porque você ficou sozinho na sala por 5 minutos."
	case a.cfg.StopUnwatched && unwatched:
		return "A transmissão foi encerrada porque ninguém assistiu à sua tela por 5 minutos."
	case a.cfg.StopInTray && hidden:
		return "A transmissão foi encerrada porque o familiashare ficou minimizado para a bandeja do sistema por 5 minutos."
	}
	return ""
}

// autoStopTick roda a cada segundo (ver tick).
func (a *Service) autoStopTick(now time.Time) {
	st := a.host.Stats() // fora de a.mu: o host tem o próprio lock
	a.mu.Lock()
	msg := a.checkAutoStop(now, st.State != "idle", st.Watchers)
	notify := a.as.notify
	a.mu.Unlock()
	if msg == "" {
		return
	}
	log.Printf("social: transmissão parada sozinha (%s)", msg)
	a.StopShare()
	a.Notice(msg + " Você pode mudar isso em Configurações → Geral.")
	if notify != nil {
		notify("familiashare", msg)
	}
}
