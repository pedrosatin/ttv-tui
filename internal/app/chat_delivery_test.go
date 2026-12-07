package app

import (
	"context"
	"net"
	"testing"

	"github.com/pedrosatin/ttv-tui/internal/catalog"
	"github.com/pedrosatin/ttv-tui/internal/chat"
	"github.com/pedrosatin/ttv-tui/internal/ui"
)

func TestDeliveryBeforeJoin(t *testing.T) {
	m := chat.New(chat.Options{Token: "fixture", Username: "tester", Dial: func(context.Context, string) (net.Conn, error) {
		t.Error("unexpected dial")
		return nil, context.Canceled
	}})
	defer m.Close()
	bridge := newTwitchChatBridge(t, m)
	_ = bridge.Join(catalog.Channel{Login: "newchannel"}) // The command has been requested but has not run.
	msg := bridge.Send(catalog.ChatSendRequest{Channel: "newchannel", Nonce: "pending", Body: "hello"})()
	ev, ok := msg.(ui.ChatEventMsg)
	if !ok || len(ev.SendUpdates) != 1 || ev.SendUpdates[0].Status == catalog.ChatDeliveryNone || ev.SendUpdates[0].Status == catalog.ChatDeliverySending {
		t.Fatalf("send before Join has no final status: %#v", msg)
	}
}
