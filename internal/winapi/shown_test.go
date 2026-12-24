package winapi

import "testing"

func TestShownFraction(t *testing.T) {
	two := func(x, y int32) bool { // principal 2560×1440 e uma segunda tela em pé à direita
		return x >= 0 && x < 2560 && y >= 0 && y < 1440 || x >= 2560 && x < 3640 && y >= 0 && y < 1920
	}
	game := Rect{0, 0, 2560, 1440}
	cases := []struct {
		name  string
		w     Rect
		above []Rect
		shown bool
	}{
		{"segunda tela, jogo em tela cheia na principal", Rect{2600, 100, 3600, 1000}, []Rect{game}, true},
		{"atrás do jogo, na mesma tela", Rect{100, 100, 1400, 900}, []Rect{game}, false},
		{"metade coberta", Rect{0, 0, 1000, 800}, []Rect{{0, 0, 500, 800}}, true},
		{"só uma beirada à vista", Rect{0, 0, 1000, 800}, []Rect{{0, 0, 960, 800}}, false},
		{"coberta por duas janelas juntas", Rect{0, 0, 1000, 800}, []Rect{{0, 0, 500, 800}, {500, 0, 1000, 800}}, false},
		{"fora dos monitores", Rect{5000, 0, 6000, 800}, nil, false},
		{"sem nada na frente", Rect{0, 0, 1000, 800}, nil, true},
		{"vazia", Rect{}, nil, false},
	}
	for _, c := range cases {
		if got := shownFraction(c.w, c.above, two) >= shownMin; got != c.shown {
			t.Errorf("%s: visível = %v, quero %v", c.name, got, c.shown)
		}
	}
}
