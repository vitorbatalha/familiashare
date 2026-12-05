// Package applog é o log do app em disco (%LOCALAPPDATA%\familiashare\familiashare.log),
// pensado para diagnosticar problemas de quem usa:
//
//   - persiste entre aberturas do app, mas guarda só a última semana (Keep) e nunca
//     passa de Max: ao abrir, uma vez por dia e quando chega no limite, as linhas
//     antigas saem do começo do arquivo;
//   - tudo que é escrito passa por Scrub, que tira dados pessoais (pasta do usuário,
//     nome do usuário e do PC, endereços IP e o que for registrado com Redact).
//
// O código do app não deve registrar nomes nem códigos de amigos; Scrub é a segunda
// camada de proteção.
package applog

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// Max é o tamanho máximo do arquivo de log.
	Max = 512 << 10
	// Keep é por quanto tempo uma linha fica no log.
	Keep = 7 * 24 * time.Hour
	// stamp é o começo de cada linha, escrito pelo pacote log (log.LstdFlags).
	stamp = "2006/01/02 15:04:05"
)

// Writer é um io.Writer para log.SetOutput.
type Writer struct {
	mu       sync.Mutex
	path     string
	f        *os.File
	size     int64
	max      int64
	nextTrim time.Time
	secrets  []string
	now      func() time.Time // relógio (trocado nos testes)
}

// Open abre (ou cria) o log em path, acrescentando ao que já existe depois de tirar
// as linhas com mais de uma semana.
func Open(path string, max int64) (*Writer, error) { return openAt(path, max, time.Now) }

// openAt é o Open com o relógio dado (os testes usam um relógio fixo).
func openAt(path string, max int64, now func() time.Time) (*Writer, error) {
	w := &Writer{path: path, max: max, secrets: defaultSecrets(), now: now}
	os.Remove(Previous(path)) // familiashare.anterior.log das versões até a 0.7.0
	if err := w.trimAndOpen(); err != nil {
		return nil, err
	}
	return w, nil
}

// trimAndOpen reescreve o arquivo só com as linhas recentes e o abre para acrescentar.
func (w *Writer) trimAndOpen() error {
	now := w.now().Round(0) // relógio de parede, não o monotônico
	if b, err := os.ReadFile(w.path); err == nil {
		// fica abaixo de 3/4 do limite, para não reescrever o arquivo a cada linha nova
		if t := Trim(b, now.Add(-Keep), w.max*3/4); len(t) < len(b) {
			tmp := w.path + ".tmp"
			if os.WriteFile(tmp, t, 0o644) == nil {
				os.Rename(tmp, w.path)
			}
		}
	}
	w.nextTrim = now.Add(24 * time.Hour)
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	st, _ := f.Stat()
	w.f, w.size = f, st.Size()
	return nil
}

// Trim devolve as linhas de b escritas a partir de since, com no máximo limit bytes
// (as mais recentes). Linhas sem data (continuação da anterior) seguem a linha de cima.
func Trim(b []byte, since time.Time, limit int64) []byte {
	start, keep := 0, false
	for i := 0; i < len(b); {
		end := bytes.IndexByte(b[i:], '\n')
		if end < 0 {
			end = len(b)
		} else {
			end += i + 1
		}
		line := b[i:end]
		if len(line) >= len(stamp) {
			if t, err := time.ParseInLocation(stamp, string(line[:len(stamp)]), time.Local); err == nil {
				keep = !t.Before(since.Truncate(time.Second))
			}
		}
		if !keep {
			start = end
		} else {
			break
		}
		i = end
	}
	b = b[start:]
	if int64(len(b)) > limit {
		cut := len(b) - int(limit)
		if nl := bytes.IndexByte(b[cut:], '\n'); nl >= 0 {
			b = b[cut+nl+1:]
		} else {
			b = nil
		}
	}
	return b
}

// Previous é o caminho do arquivo anterior (rotacionado), usado por TrimFile.
func Previous(path string) string {
	ext := filepath.Ext(path)
	return strings.TrimSuffix(path, ext) + ".anterior" + ext
}

func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	b := []byte(Scrub(string(p), w.secrets))
	if (w.size+int64(len(b)) > w.max && w.size > 0) || w.now().Round(0).After(w.nextTrim) {
		w.f.Close()
		if err := w.trimAndOpen(); err != nil {
			return 0, err
		}
	}
	n, err := w.f.Write(b)
	w.size += int64(n)
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

// Redact faz o texto s nunca aparecer no log (ex.: o próprio código de amigo).
func (w *Writer) Redact(s ...string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, x := range s {
		if len(x) >= 3 {
			w.secrets = append(w.secrets, x)
		}
	}
}

func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.f.Close()
}

// TrimFile limita arquivos que outros escrevem (ex.: crash.log, escrito pelo runtime
// do Go): se passou de max, vira o ".anterior" e recomeça vazio.
func TrimFile(path string, max int64) {
	if st, err := os.Stat(path); err == nil && st.Size() > max {
		os.Remove(Previous(path))
		os.Rename(path, Previous(path))
	}
}

func defaultSecrets() []string {
	var s []string
	if h, err := os.UserHomeDir(); err == nil {
		s = append(s, h)
	}
	for _, v := range []string{"USERNAME", "COMPUTERNAME"} {
		if x := os.Getenv(v); len(x) >= 3 {
			s = append(s, x)
		}
	}
	return s
}

var (
	ipv4 = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	// completo (8 grupos) ou abreviado com "::"; horas como 00:47:00 não casam
	ipv6 = regexp.MustCompile(`(?i)\b(?:[0-9a-f]{1,4}:){7}[0-9a-f]{1,4}\b|(?:[0-9a-f]{1,4}:)*[0-9a-f]{0,4}::[0-9a-f:]*[0-9a-f]`)
)

// Scrub tira dados pessoais de s: cada um dos secrets (sem diferenciar maiúsculas) e
// endereços IP.
func Scrub(s string, secrets []string) string {
	// os mais longos primeiro: "PC-DA-MARIA" antes de "Maria"
	secrets = slices.Clone(secrets)
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	for _, x := range secrets {
		re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(x))
		s = re.ReplaceAllString(s, "‹oculto›")
	}
	s = ipv4.ReplaceAllString(s, "‹ip›")
	s = ipv6.ReplaceAllString(s, "‹ip›")
	return s
}
