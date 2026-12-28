// Package signaling conecta o app ao servidor público de sinalização do PeerJS.
//
// Cada pessoa fica conectada com um ID permanente (o código de amigo, com o prefixo
// "telau-") enquanto o app está aberto. Por essa conexão passam presença, pedidos de
// amizade, salas e a negociação WebRTC; o vídeo vai direto entre os PCs.
// O formato das mensagens está documentado em docs/PROTOCOL.md.
package signaling

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"
)

const (
	defaultServer = "wss://0.peerjs.com/peerjs"
	// Prefix vai na frente do código de amigo para formar o ID no servidor.
	// Mantido desde a primeira versão ("tela"): mudar quebraria a comunicação
	// com quem ainda não atualizou.
	Prefix = "telau-"
)

var (
	errIDTaken   = errors.New("código em uso")
	errTakenOver = errors.New("o mesmo código conectou em outro lugar (ID-TAKEOVER)")
)

// wireMsg é o envelope do servidor PeerJS.
type wireMsg struct {
	Type    string          `json:"type"`
	Src     string          `json:"src,omitempty"`
	Dst     string          `json:"dst,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// O servidor público do PeerJS valida o formato e DERRUBA a conexão de quem envia algo
// diferente do que a biblioteca PeerJS envia. Por isso toda mensagem imita uma
// "media connection" do PeerJS (sdp + type + connectionId); o nosso dado vai em t/d.

// SDP é o campo sdp de uma oferta ou resposta.
type SDP struct {
	Type string `json:"type"`
	SDP  string `json:"sdp"`
}

// Payload é o conteúdo de uma mensagem.
type Payload struct {
	SDP          *SDP                     `json:"sdp,omitempty"`
	Candidate    *webrtc.ICECandidateInit `json:"candidate,omitempty"`
	Type         string                   `json:"type"`
	ConnectionID string                   `json:"connectionId"`
	T            string                   `json:"t,omitempty"` // tipo da nossa mensagem (ping, join, room...)
	D            json.RawMessage          `json:"d,omitempty"` // dados da nossa mensagem
	K            string                   `json:"k,omitempty"` // chave pública de quem enviou (base64)
	S            string                   `json:"s,omitempty"` // assinatura da mensagem (ver signedData)
}

// emptySDP é o SDP das mensagens de controle: completo (v, o, s e t são obrigatórios, RFC
// 8866), mas sem mídia nenhuma. Até a 0.8.1 era só "v=0", e em 27/12/2026 o servidor passou
// a derrubar quem manda SDP incompleto: ninguém mais ficava online.
const emptySDP = "v=0\r\no=- 0 0 IN IP4 0.0.0.0\r\ns=-\r\nt=0 0\r\n"

// Message é uma mensagem recebida, já com o código (sem prefixo) de quem enviou.
type Message struct {
	Kind string // OFFER | ANSWER | CANDIDATE | EXPIRE (EXPIRE = o destino estava offline)
	Src  string
	P    Payload
	// Key é a chave pública que assinou a mensagem (base64), já conferida. Vazia quando a
	// mensagem veio sem assinatura (versões até a 0.6.1). Quem decide se a chave é
	// mesmo a de Src é o social, que guarda a chave de cada amigo.
	Key string
}

/* ---------- Assinatura ---------- */

// O servidor PeerJS entrega a mensagem ao dono do ID de destino, mas qualquer um pode
// pegar o ID de quem está offline. A assinatura prova que a mensagem veio de quem tem a
// chave privada daquele código.
//
// O servidor (Node.js) relê e reescreve o JSON, então a assinatura não pode depender
// dos bytes exatos: assina-se uma forma canônica (signedData), refeita por quem recebe.

const sigContext = "familiashare-assinatura-v1\n"

// canon devolve o JSON em forma canônica (chaves em ordem, mesmos escapes), para os dois
// lados chegarem aos mesmos bytes mesmo que o servidor tenha reescrito o JSON.
func canon(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	return v
}

// signedData é o que a assinatura cobre: tipo, de quem, para quem e o conteúdo. Incluir
// o destino impede reaproveitar uma mensagem assinada recebida para mandar a outra pessoa.
func signedData(kind, src, dst string, p Payload) []byte {
	var cand []byte
	if p.Candidate != nil {
		cand, _ = json.Marshal(p.Candidate)
	}
	b, _ := json.Marshal(struct {
		Kind, Src, Dst, Conn, T string
		D, Cand                 any
		SDP                     *SDP
	}{kind, src, dst, p.ConnectionID, p.T, canon(p.D), canon(cand), p.SDP})
	return append([]byte(sigContext), b...)
}

// sign preenche K e S do payload.
func sign(key ed25519.PrivateKey, kind, src, dst string, p *Payload) {
	if key == nil {
		return
	}
	p.K, p.S = "", ""
	p.S = base64.StdEncoding.EncodeToString(ed25519.Sign(key, signedData(kind, src, dst, *p)))
	p.K = base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey))
}

// verify confere a assinatura de uma mensagem recebida. Devolve a chave que assinou
// ("" se a mensagem não veio assinada) e se a mensagem pode ser usada: assinatura
// presente e errada = descartar.
func verify(kind, src, dst string, p Payload) (key string, ok bool) {
	if p.K == "" && p.S == "" {
		return "", true
	}
	pub, err := base64.StdEncoding.DecodeString(p.K)
	sig, err2 := base64.StdEncoding.DecodeString(p.S)
	if err != nil || err2 != nil || len(pub) != ed25519.PublicKeySize {
		return "", false
	}
	if !ed25519.Verify(pub, signedData(kind, src, dst, p), sig) {
		return "", false
	}
	return p.K, true
}

/* ---------- Uma conexão WebSocket com o servidor ---------- */

// variáveis (e não constantes) só para os testes poderem encurtar os prazos
var (
	server = defaultServer
	// heartbeatEvery: a cada batida vai o HEARTBEAT do PeerJS e um ping do WebSocket
	// (o servidor responde com pong em menos de um segundo).
	heartbeatEvery = 2 * time.Second
	// liveTimeout é quanto tempo sem receber nada (mensagem ou pong) até a conexão ser
	// dada como morta. Sem isso, uma conexão que morreu sem aviso (a rede caiu, o PC
	// dormiu) continua parecendo aberta: o app não reconecta, os amigos não recebem
	// nada e esta pessoa some para todos, sem nenhum aviso na tela. São 5 pings sem
	// resposta: folga para upload saturado (transmitindo), e um alarme falso custa só
	// uma reconexão de ~1 s, já que o servidor devolve o código na hora (stableToken).
	liveTimeout = 10 * time.Second
	// sleepGap: se o relógio andou bem mais que um intervalo do heartbeat entre duas
	// batidas, o PC estava suspenso e a conexão quase certamente morreu.
	sleepGap = 15 * time.Second
	// dialTimeout limita cada tentativa de conectar (handshake e resposta OPEN).
	dialTimeout = 6 * time.Second
	// retryEvery é a espera entre tentativas quando o servidor não responde (sem
	// internet); com o código aberto em outro lugar (ID-TAKEN) espera retryTaken.
	retryEvery = 2 * time.Second
	retryTaken = 4 * time.Second
)

type conn struct {
	ws   *websocket.Conn
	wmu  sync.Mutex
	done chan struct{}
	why  error // por que a conexão fechou (preenchido antes de done fechar)
	live time.Duration
	beat time.Duration
}

func randToken(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

// stableToken é o token desta instalação no servidor, derivado da chave privada (sem
// revelá-la). O servidor só devolve o ID a quem conecta com o mesmo token; com token
// novo a cada conexão, depois de uma queda que o servidor não percebeu ele respondia
// ID-TAKEN por 60–90 s (até dar a conexão velha como morta), e a pessoa ficava offline
// para todos. Com o mesmo token, o servidor passa o ID para a conexão nova na hora
// (e manda ID-TAKEOVER para a velha) — inclusive depois de reabrir o app.
func stableToken(key ed25519.PrivateKey) string {
	if key == nil {
		return randToken(16)
	}
	h := sha256.Sum256(append([]byte("familiashare-token-v1\n"), key.Seed()...))
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 16)
	for i := range b {
		b[i] = alphabet[int(h[i])%len(alphabet)]
	}
	return string(b)
}

func dial(id, token string) (*conn, error) {
	url := fmt.Sprintf("%s?key=peerjs&id=%s&token=%s&version=1.5.4", server, id, token)
	d := websocket.Dialer{HandshakeTimeout: dialTimeout}
	ws, _, err := d.Dial(url, nil)
	if err != nil {
		return nil, err
	}
	ws.SetReadDeadline(time.Now().Add(dialTimeout))
	var first wireMsg
	if err := ws.ReadJSON(&first); err != nil {
		ws.Close()
		return nil, err
	}
	switch first.Type {
	case "OPEN":
	case "ID-TAKEN":
		ws.Close()
		return nil, errIDTaken
	default:
		ws.Close()
		return nil, fmt.Errorf("servidor de sinalização: %s %s", first.Type, first.Payload)
	}
	// O HEARTBEAT do PeerJS não tem resposta, então junto vai um ping do WebSocket, que o
	// servidor responde com pong. Cada pong (ou mensagem) adia o prazo de leitura.
	live := liveTimeout
	ws.SetReadDeadline(time.Now().Add(live))
	ws.SetPongHandler(func(string) error { return ws.SetReadDeadline(time.Now().Add(live)) })
	c := &conn{ws: ws, done: make(chan struct{}), live: live, beat: heartbeatEvery}
	go c.heartbeat()
	return c, nil
}

func (c *conn) heartbeat() {
	t := time.NewTicker(c.beat)
	defer t.Stop()
	last := time.Now().Round(0) // relógio de parede: o monotônico do Windows não conta a suspensão
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
		}
		now := time.Now().Round(0)
		if gap := now.Sub(last); gap > sleepGap {
			c.close(fmt.Errorf("o PC ficou %s parado (suspensão?)", gap.Round(time.Second)))
			return
		}
		last = now
		err := c.write(wireMsg{Type: "HEARTBEAT"})
		if err == nil {
			c.wmu.Lock()
			err = c.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second))
			c.wmu.Unlock()
		}
		if err != nil {
			c.close(fmt.Errorf("heartbeat: %w", err))
			return
		}
	}
}

func (c *conn) listen(onMsg func(wireMsg)) {
	go func() {
		for {
			var m wireMsg
			if err := c.ws.ReadJSON(&m); err != nil {
				c.close(err)
				return
			}
			if m.Type == "ID-TAKEOVER" { // outra conexão com o mesmo código e token assumiu
				c.close(errTakenOver)
				return
			}
			c.ws.SetReadDeadline(time.Now().Add(c.live))
			onMsg(m)
		}
	}()
}

func (c *conn) write(m wireMsg) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return c.ws.WriteJSON(m)
}

func (c *conn) close(why error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	select {
	case <-c.done:
	default:
		c.why = why
		close(c.done)
		c.ws.Close()
	}
}

/* ---------- Node: identidade permanente, reconecta sozinho ---------- */

// Node é a presença desta pessoa no servidor. Reconecta sozinho se a conexão cair.
type Node struct {
	me     string
	key    ed25519.PrivateKey // assina tudo que sai (nil = sem assinatura)
	onMsg  func(Message)
	onOpen func()
	mu     sync.Mutex
	c      *conn
	status string
	token  string // só a goroutine de loop usa
}

// Start conecta com o código de amigo me, assinando as mensagens com key. onMsg recebe
// as mensagens em ordem (numa única goroutine); onOpen é chamado a cada (re)conexão.
func Start(me string, key ed25519.PrivateKey, onMsg func(Message), onOpen func()) *Node {
	n := &Node{me: me, key: key, onMsg: onMsg, onOpen: onOpen, status: "conectando…", token: stableToken(key)}
	go n.loop()
	return n
}

func (n *Node) loop() {
	var fails dialFailures
	drops := 0 // quedas seguidas logo depois de conectar
	for {
		c, err := dial(Prefix+n.me, n.token)
		if err != nil {
			st, wait := "sem conexão com o servidor · tentando…", retryEvery
			if errors.Is(err, errIDTaken) {
				st = "seu código já está aberto em outro lugar (ou o app acabou de fechar) · tentando…"
				wait = retryTaken
			}
			fails.add(err)
			n.setStatus(st)
			time.Sleep(wait)
			continue
		}
		log.Printf("sinalização: conectado%s", fails.summary())
		fails = dialFailures{}
		since := time.Now()
		n.mu.Lock()
		n.c, n.status = c, ""
		n.mu.Unlock()
		c.listen(n.dispatch)
		n.onOpen()
		<-c.done
		lived := time.Since(since)
		log.Printf("sinalização: conexão caiu após %s: %v", lived.Round(time.Second), c.why)
		n.mu.Lock()
		n.c = nil
		n.mu.Unlock()
		if errors.Is(c.why, errTakenOver) {
			// Outro app com o mesmo config.json (código e chave) conectou. Em vez de tomar
			// o código de volta (e os dois ficarem se derrubando), este passa a usar um
			// token só dele: recebe ID-TAKEN enquanto o outro estiver aberto.
			n.token = randToken(16)
			n.setStatus("seu código foi aberto em outro lugar · tentando…")
			time.Sleep(retryTaken)
			continue
		}
		if drops++; lived >= dropSoon {
			drops = 0
		}
		if drops >= 3 {
			n.setStatus("o servidor está recusando a conexão · tentando…")
		} else {
			n.setStatus("reconectando…")
		}
		time.Sleep(reconnectWait(drops))
	}
}

// dropSoon: uma conexão que cai antes disso conta como recusada pelo servidor.
const dropSoon = 15 * time.Second

// reconnectWait é a espera antes de reconectar depois de drops quedas seguidas logo após
// conectar. Uma queda comum volta em 0,5 s. Se o servidor aceita e derruba em seguida (como
// em 27/12/2026), a espera dobra até 30 s, em vez de insistir uma vez por segundo.
func reconnectWait(drops int) time.Duration {
	return min(500*time.Millisecond<<min(drops, 6), 30*time.Second)
}

// dialFailures registra falhas seguidas ao conectar sem encher o log: cada erro diferente
// aparece uma vez, e a conexão que dá certo diz quantas tentativas falharam antes.
type dialFailures struct {
	n    int
	last string
}

func (f *dialFailures) add(err error) {
	f.n++
	if s := err.Error(); s != f.last {
		f.last = s
		log.Printf("sinalização: %v", err)
	}
}

func (f dialFailures) summary() string {
	if f.n == 0 {
		return ""
	}
	return fmt.Sprintf(" (depois de %d tentativas que falharam)", f.n)
}

func (n *Node) setStatus(s string) {
	n.mu.Lock()
	n.status = s
	n.mu.Unlock()
}

// Status descreve problemas de conexão ("" = conectado).
func (n *Node) Status() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.status
}

// Me é o código de amigo desta identidade.
func (n *Node) Me() string { return n.me }

func (n *Node) dispatch(m wireMsg) {
	if !strings.HasPrefix(m.Src, Prefix) {
		return
	}
	in := Message{Kind: m.Type, Src: strings.TrimPrefix(m.Src, Prefix)}
	if len(m.Payload) > 0 {
		json.Unmarshal(m.Payload, &in.P)
	}
	if in.Kind != "EXPIRE" { // EXPIRE vem do próprio servidor
		key, ok := verify(in.Kind, in.Src, n.me, in.P)
		if !ok {
			log.Printf("sinalização: mensagem %s com assinatura inválida descartada", in.Kind)
			return
		}
		in.Key = key
	}
	n.onMsg(in)
}

// build monta o envelope no formato que o servidor PeerJS aceita (ver PROTOCOL.md),
// assinado com key.
func build(me string, key ed25519.PrivateKey, kind, dst string, p Payload) wireMsg {
	p.Type = "media"
	if p.ConnectionID == "" {
		p.ConnectionID = "mc_" + me
	}
	sign(key, kind, me, dst, &p)
	b, _ := json.Marshal(p)
	return wireMsg{Type: kind, Dst: Prefix + dst, Payload: b}
}

func (n *Node) send(kind, dst string, p Payload) error {
	n.mu.Lock()
	c := n.c
	n.mu.Unlock()
	if c == nil {
		return errors.New("sem conexão")
	}
	return c.write(build(n.me, n.key, kind, dst, p))
}

// controlPayload é uma mensagem de controle: t (tipo) e d (dados opcionais).
func controlPayload(t string, d any) Payload {
	p := Payload{SDP: &SDP{"offer", emptySDP}, T: t}
	if d != nil {
		p.D, _ = json.Marshal(d)
	}
	return p
}

// Send manda uma mensagem de controle (t) com dados opcionais (d).
func (n *Node) Send(dst, t string, d any) error { return n.send("OFFER", dst, controlPayload(t, d)) }

// SendOffer manda a oferta WebRTC de uma transmissão para quem vai assistir.
func (n *Node) SendOffer(dst, sdp string) error {
	return n.send("OFFER", dst, Payload{SDP: &SDP{"offer", sdp}, T: "offer"})
}

// SendAnswer manda a resposta WebRTC de quem assiste para quem transmite.
func (n *Node) SendAnswer(dst, sdp string) error {
	return n.send("ANSWER", dst, Payload{SDP: &SDP{"answer", sdp}, ConnectionID: "mc_" + dst})
}

// SendCandidate manda um candidato ICE. streamOwner identifica a qual conexão ele
// pertence (a transmissão de quem), já que duas pessoas podem assistir uma à outra.
func (n *Node) SendCandidate(dst, streamOwner string, c webrtc.ICECandidateInit) error {
	return n.send("CANDIDATE", dst, Payload{Candidate: &c, ConnectionID: "mc_" + streamOwner})
}
