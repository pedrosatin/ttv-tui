package player

import (
	"testing"

	"github.com/pedrosatin/ttv-tui/internal/catalog"
)

func TestAdHoldPausadoAvisaInicioEFim(t *testing.T) {
	var got []Event
	s := &Session{state: catalog.PlayerStatePaused, cfg: sessionConfig{Emit: func(ev Event) { got = append(got, ev) }}}
	s.startAdHold()
	s.endAdHold()
	if len(got) != 2 || !got[0].AdHold || got[1].AdHold || got[1].State != catalog.PlayerStatePaused {
		t.Fatalf("eventos %+v", got)
	}
}
