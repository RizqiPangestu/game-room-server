package port

// Close codes the core uses, as in the WebSocket standard.
const (
	CloseNormal        = 1000
	ClosePolicy        = 1008
	CloseTryAgainLater = 1013
)

// Conn is one player's connection, as the transport (e.g. WebSocket) gives it to the core.
type Conn interface {
	// Send queues one text message. It does nothing once the connection is closing.
	Send(data []byte)
	// Close starts a clean close with a close code, after the messages already queued.
	Close(code int)
	// Terminate drops the connection at once.
	Terminate()
	// Ping asks the other side to answer with a pong (see Session.Pong).
	Ping()
	// Open is true until the connection starts closing.
	Open() bool
}
