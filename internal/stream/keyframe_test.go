package stream

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/pion/rtcp"
)

func TestWantsKeyframe(t *testing.T) {
	if !wantsKeyframe([]rtcp.Packet{&rtcp.ReceiverReport{}, &rtcp.PictureLossIndication{}}) {
		t.Error("PLI deveria pedir quadro-chave")
	}
	if !wantsKeyframe([]rtcp.Packet{&rtcp.FullIntraRequest{}}) {
		t.Error("FIR deveria pedir quadro-chave")
	}
	if wantsKeyframe([]rtcp.Packet{&rtcp.ReceiverReport{}, &rtcp.TransportLayerNack{}}) {
		t.Error("relatório e NACK não pedem quadro-chave")
	}
}

// Um pedido reinicia o FFmpeg na hora. As repetições enquanto a imagem não chega
// (keyframeSettle) são ignoradas: antes viravam um segundo reinício à toa (visto no log
// de 19/12: 2 reinícios em 3 s com um espectador só). Um pedido novo depois disso, mas
// dentro de keyframeMinGap, espera o fim do intervalo, e vários viram um só.
func TestKeyframeRequestsAreRateLimited(t *testing.T) {
	restarts := make(chan time.Time, 10)
	h := &Host{stats: Stats{State: "live"}}
	_, h.cancel = context.WithCancel(context.Background())
	h.vCancel = func() { restarts <- time.Now() }

	h.requestKeyframe()
	if len(restarts) != 1 {
		t.Fatal("o primeiro pedido deveria reiniciar o vídeo na hora")
	}
	<-restarts
	for i := 0; i < 5; i++ {
		h.requestKeyframe() // o navegador insistindo até a imagem chegar
	}
	h.mu.Lock()
	pending := h.kfPending
	h.lastKeyframe = time.Now().Add(-keyframeMinGap + 500*time.Millisecond) // 2,5 s depois
	h.mu.Unlock()
	if pending {
		t.Error("repetições do mesmo pedido não deveriam agendar outro reinício")
	}

	t0 := time.Now()
	for i := 0; i < 5; i++ {
		h.requestKeyframe() // pedidos novos, ainda dentro do intervalo
	}
	select {
	case r := <-restarts:
		if d := r.Sub(t0); d < 400*time.Millisecond {
			t.Errorf("reiniciou antes do fim do intervalo: %s", d)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("o pedido guardado deveria ser atendido no fim do intervalo")
	}
	time.Sleep(200 * time.Millisecond)
	if len(restarts) != 0 {
		t.Error("os pedidos repetidos deveriam ter virado um só")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.keyframesAsked != 2 {
		t.Errorf("keyframesAsked = %d, quero 2", h.keyframesAsked)
	}
}

func TestPeriodicKeyframeIsTheSafetyNet(t *testing.T) {
	args := videoArgs(pipeline{enc: "nvenc"}, cfg(nil), nvidiaMon, 5000)
	i := slices.Index(args, "-force_key_frames")
	if i < 0 || args[i+1] != "expr:gte(t,n_forced*10)" {
		t.Errorf("quadro-chave periódico deveria ser a cada 10 s: %v", args)
	}
	if g := slices.Index(args, "-g"); g < 0 || args[g+1] != "600" {
		t.Errorf("-g deveria ser 10 s × 60 fps")
	}
}
