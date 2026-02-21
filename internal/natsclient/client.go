package natsclient

import (
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
)

const StreamName = "EVENTS"

// Connect creates a NATS connection with automatic reconnect on drop.
// Fails immediately if NATS is not reachable.
func Connect(url string) (*nats.Conn, error) {
	nc, err := nats.Connect(url,
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2*time.Second),
	)
	if err != nil {
		return nil, fmt.Errorf("nats connect %q: %w", url, err)
	}
	return nc, nil
}

// SetupStream ensures the EVENTS JetStream stream exists with memory storage.
// Idempotent: if the stream already exists it is left unchanged.
func SetupStream(nc *nats.Conn) (nats.JetStreamContext, error) {
	js, err := nc.JetStream()
	if err != nil {
		return nil, fmt.Errorf("jetstream context: %w", err)
	}

	cfg := &nats.StreamConfig{
		Name:     StreamName,
		Subjects: []string{"events.>"},
		MaxAge:   time.Hour,
		Storage:  nats.MemoryStorage,
	}

	if _, err := js.StreamInfo(StreamName); err != nil {
		// Stream not found: create it.
		if _, addErr := js.AddStream(cfg); addErr != nil {
			return nil, fmt.Errorf("creating EVENTS stream: %w", addErr)
		}
	}
	// Stream already exists — use it as-is.
	return js, nil
}
