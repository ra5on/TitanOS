package viewer

import (
	"context"

	"github.com/coder/websocket"
)

// Window is the browser's end of a view. It is read from the start, because
// only a read notices that the browser went away; what it sends before the
// relay runs is kept.
type Window struct {
	conn     *websocket.Conn
	messages chan windowMessage
	err      error // why reading ended; set before messages closes
}

type windowMessage struct {
	kind websocket.MessageType
	data []byte
}

// windowBuffer is how many messages wait for the relay. A window that sends
// more is not read on until then.
const windowBuffer = 16

// NewWindow starts reading conn until it ends or ctx does; ctx must last as
// long as the connection, since its end closes it. The returned context ends
// when the browser is gone.
func NewWindow(ctx context.Context, conn *websocket.Conn) (*Window, context.Context) {
	w := &Window{conn: conn, messages: make(chan windowMessage, windowBuffer)}
	open, gone := context.WithCancel(ctx)
	go func() {
		defer gone()
		defer close(w.messages)
		for {
			kind, data, err := conn.Read(ctx)
			if err != nil {
				w.err = err
				return
			}
			select {
			case w.messages <- windowMessage{kind, data}:
			case <-ctx.Done():
				w.err = ctx.Err()
				return
			}
		}
	}()
	return w, open
}

func (w *Window) read() (websocket.MessageType, []byte, error) {
	msg, ok := <-w.messages
	if !ok {
		return 0, nil, w.err
	}
	return msg.kind, msg.data, nil
}
