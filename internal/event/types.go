package event

import (
	"encoding/json"
	"time"
)

// WS opcodes (client ↔ gateway)
const (
	OpHello        = "HELLO"
	OpEvent        = "EVENT"
	OpSubscribe    = "SUBSCRIBE"
	OpHeartbeat    = "HEARTBEAT"
	OpHeartbeatAck = "HEARTBEAT_ACK"
)

// Event type names ("t" field in EVENT envelopes)
const (
	EvtMessageCreate  = "MESSAGE_CREATE"
	EvtMessageDelete  = "MESSAGE_DELETE"
	EvtMessageUpdate  = "MESSAGE_UPDATE" // TODO: edit endpoint (P1.4)
	EvtTypingStart    = "TYPING_START"
	EvtPresenceUpdate = "PRESENCE_UPDATE"
)

// NATS subjects
const (
	SubjMessageCreate  = "events.message.create"
	SubjMessageDelete  = "events.message.delete"
	SubjMessageUpdate  = "events.message.update"
	SubjTypingStart    = "events.typing.start"
	SubjPresenceUpdate = "events.presence.update"
)

// Envelope is the JSON wrapper for all WebSocket messages.
type Envelope struct {
	Op string          `json:"op"`
	T  string          `json:"t,omitempty"`
	D  json.RawMessage `json:"d,omitempty"`
}

// NATSPayload is the internal NATS message format used for routing.
// ChannelID routes channel-scoped events; ServerID routes presence events.
type NATSPayload struct {
	ChannelID string          `json:"channel_id,omitempty"`
	ServerID  string          `json:"server_id,omitempty"`
	Envelope  json.RawMessage `json:"envelope"`
}

// Event data structs (used as the "d" field in Envelope)

type MessageCreateData struct {
	ID           string    `json:"id"`
	ChannelID    string    `json:"channel_id"`
	ServerID     string    `json:"server_id"`
	AuthorUserID string    `json:"author_user_id"`
	Content      string    `json:"content"`
	CreatedAt    time.Time `json:"created_at"`
}

type MessageDeleteData struct {
	ID        string `json:"id"`
	ChannelID string `json:"channel_id"`
}

type MessageUpdateData struct {
	ID        string    `json:"id"`
	ChannelID string    `json:"channel_id"`
	Content   string    `json:"content"`
	EditedAt  time.Time `json:"edited_at"`
}

type TypingStartData struct {
	ChannelID string `json:"channel_id"`
	UserID    string `json:"user_id"`
}

type PresenceUpdateData struct {
	UserID   string `json:"user_id"`
	ServerID string `json:"server_id"`
	Status   string `json:"status"` // "online" | "offline"
}

// MustJSON marshals v to json.RawMessage and panics on error.
func MustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic("event.MustJSON: " + err.Error())
	}
	return b
}
