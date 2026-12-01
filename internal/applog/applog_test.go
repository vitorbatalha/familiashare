package applog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScrub(t *testing.T) {
	secrets := []string{`C:\Users\Maria`, "Maria", "PC-DA-MARIA", "k7m2pq9x"}
	cases := map[string]string{
		`erro em C:\Users\Maria\AppData\Local\familiashare\ffmpeg.exe`: `erro em ‹oculto›\AppData\Local\familiashare\ffmpeg.exe`,
		`c:\users\maria\x`:                        `‹oculto›\x`, // Windows não diferencia maiúsculas
		"usuário MARIA no pc-da-maria":            "usuário ‹oculto› no ‹oculto›",
		"meu código k7m2pq9x":                     "meu código ‹oculto›",
		"candidato 192.168.0.12 porta 5000":       "candidato ‹ip› porta 5000",
		"ipv6 2804:14c:5b82:8f00::1a2b ok":        "ipv6 ‹ip› ok",
		"ipv6 fe80::1c2d:3e4f:5a6b:7c8d%12":       "ipv6 ‹ip›%12",
		"ffmpeg n8.1.3, 2560x1440 @ 60 fps":       "ffmpeg n8.1.3, 2560x1440 @ 60 fps", // versões e horas ficam
		"2026/11/02 00:47:00 transmissão: início": "2026/11/02 00:47:00 transmissão: início",
	}
	for in, want := range cases {
		if got := Scrub(in, secrets); got != want {
			t.Errorf("Scrub(%q)\n  = %q\n  quero %q", in, got, want)
		}
	}
}

func day(d int) string {
	return time.Date(2026, 11, d, 10, 0, 0, 0, time.Local).Format(stamp)
}

func TestTrimKeepsLastWeek(t *testing.T) {
	in := day(20) + " velha\n" +
		"  continuação da velha\n" +
		day(24) + " recente\n" +
		"  continuação da recente\n" +
		day(30) + " nova\n"
	since := time.Date(2026, 11, 23, 10, 0, 0, 0, time.Local)
	want := day(24) + " recente\n  continuação da recente\n" + day(30) + " nova\n"
	if got := string(Trim([]byte(in), since, 1<<20)); got != want {
		t.Errorf("Trim =\n%s\nquero\n%s", got, want)
	}
	// limite de tamanho: ficam as linhas mais recentes, inteiras
	if got := string(Trim([]byte(in), since, 40)); got != day(30)+" nova\n" {
		t.Errorf("Trim com limite = %q", got)
	}
}

func TestWriterLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	old := day(1) + " de um mês atrás\n"
	os.WriteFile(path, []byte(old+day(28)+" da semana\n"), 0o644)
	os.WriteFile(Previous(path), []byte("arquivo das versões antigas"), 0o644)

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)
	w, err := Open(path, 200)
	if err != nil {
		t.Fatal(err)
	}
	w.now = func() time.Time { return now }
	w.Close()
	w, _ = Open(path, 200) // de novo, agora com o relógio do teste desde o começo
	w.now = func() time.Time { return now }
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "mês atrás") || !strings.Contains(string(b), "da semana") {
		t.Errorf("ao abrir deveria sobrar só a última semana: %q", b)
	}
	if _, err := os.Stat(Previous(path)); !os.IsNotExist(err) {
		t.Error("o .anterior das versões antigas deveria ter sido apagado")
	}

	// passando do limite, as linhas mais antigas saem e o arquivo nunca passa de max
	for i := 0; i < 20; i++ {
		w.Write([]byte(now.Format(stamp) + " " + strings.Repeat("a", 19) + "\n")) // 40 bytes
		if st, _ := os.Stat(path); st.Size() > 200 {
			t.Fatalf("log com %d bytes, limite 200", st.Size())
		}
	}
	// uma semana e um dia depois, as linhas de hoje saem na próxima escrita
	now = now.Add(8 * 24 * time.Hour)
	w.Write([]byte(now.Format(stamp) + " depois\n"))
	w.Close()
	if b, _ := os.ReadFile(path); string(b) != now.Format(stamp)+" depois\n" {
		t.Errorf("deveria ter sobrado só a linha nova: %q", b)
	}
}

func TestRedact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	w, _ := Open(path, 1<<20)
	w.Redact("abcd2345", "xy") // curto demais para esconder sem estragar o texto
	w.Write([]byte("código abcd2345, xy\n"))
	w.Close()
	if b, _ := os.ReadFile(path); string(b) != "código ‹oculto›, xy\n" {
		t.Errorf("log = %q", b)
	}
}

func TestTrimFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "crash.log")
	os.WriteFile(path, make([]byte, 300), 0o644)
	TrimFile(path, 200)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("arquivo grande deveria ter sido movido")
	}
	if st, err := os.Stat(Previous(path)); err != nil || st.Size() != 300 {
		t.Error("o conteúdo deveria estar no .anterior")
	}
	os.WriteFile(path, make([]byte, 50), 0o644)
	TrimFile(path, 200)
	if _, err := os.Stat(path); err != nil {
		t.Error("arquivo pequeno não deveria mudar")
	}
}
