package protocol

import (
	"encoding/json"
	"errors"
	"time"
)

const MaxFrameBytes = 1024 * 1024
const DuplicateSession = 4001

const (
	HELLO        = "HELLO"
	PING         = "PING"
	PONG         = "PONG"
	MSGPUSH      = "MSG_PUSH"
	MSGACK       = "MSG_ACK"
	MSGCONFLICT  = "MSG_SEQ_CONFLICT"
	SYNCREQ      = "SYNC_REQ"
	SYNCRESP     = "SYNC_RESP"
	BLOBDIGEST   = "BLOB_DIGEST"
	PAYLOADACKED = "PAYLOAD_ACKED"
	DEVICEUPDATE = "DEVICE_UPDATE"
	ERROR        = "ERROR"
)

type Frame struct {
	Type    string          `json:"type"`
	ReqID   string          `json:"req_id"`
	TS      int64           `json:"ts_ms"`
	Payload json.RawMessage `json:"payload"`
}

func EncodeFrame(kind string, value any) ([]byte, error) {
	if value == nil {
		value = struct{}{}
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(Frame{kind, NewUUIDv7(), time.Now().UnixMilli(), payload})
	if len(data) > MaxFrameBytes {
		return nil, errors.New("control frame exceeds 1 MiB")
	}
	return data, err
}

type Hello struct {
	Version       int              `json:"proto_version"`
	DeviceID      string           `json:"device_id"`
	DisplayName   string           `json:"display_name"`
	DeviceType    string           `json:"device_type"`
	ListenPort    int              `json:"listen_port"`
	ConvWatermark map[string]int64 `json:"conv_watermark"`
}

type Message struct {
	MsgID          string       `json:"msg_id"`
	OriginDeviceID string       `json:"origin_device_id"`
	OriginSeq      int64        `json:"origin_seq"`
	HLCTS          string       `json:"hlc_ts"`
	MsgType        string       `json:"msg_type"`
	TextContent    string       `json:"text_content,omitempty"`
	ExtractedURLs  []string     `json:"extracted_urls,omitempty"`
	ExtractedOTP   string       `json:"extracted_otp,omitempty"`
	CreatedAt      int64        `json:"created_at"`
	Attachments    []Attachment `json:"attachments,omitempty"`
}

type Attachment struct {
	AttID            string `json:"att_id"`
	SortOrder        int64  `json:"sort_order"`
	FileName         string `json:"file_name"`
	MIMEType         string `json:"mime_type"`
	FileSize         int64  `json:"file_size"`
	Width            *int64 `json:"width,omitempty"`
	Height           *int64 `json:"height,omitempty"`
	DurationMS       *int64 `json:"duration_ms,omitempty"`
	QuickFingerprint string `json:"quick_fingerprint"`
	FullBlake3       string `json:"full_blake3,omitempty"`
	ThumbHash        string `json:"thumb_hash,omitempty"`
	Thumb            []byte `json:"thumbnail,omitempty"`
	EphemeralSource  bool   `json:"ephemeral_source,omitempty"`
}

type MessageAck struct {
	MsgID     string `json:"msg_id"`
	OriginSeq int64  `json:"origin_seq"`
}

type MessageSequenceConflict struct {
	MessageAck
	ReceivedThrough int64 `json:"received_through"`
}

type SyncRequest struct {
	SinceSeq int64 `json:"since_seq"`
	Limit    int   `json:"limit"`
}

type SyncResponse struct {
	Messages     []Message `json:"messages"`
	HasMore      bool      `json:"has_more"`
	NextSinceSeq int64     `json:"next_since_seq"`
}

type BlobDigest struct {
	TransferID string `json:"transfer_id"`
	AttID      string `json:"att_id"`
	FullBlake3 string `json:"full_blake3"`
	FileSize   int64  `json:"file_size"`
}

type PayloadAck struct {
	MsgID      string `json:"msg_id"`
	AttID      string `json:"att_id"`
	FullBlake3 string `json:"full_blake3"`
}

type DeviceUpdate struct {
	DisplayName  string   `json:"display_name"`
	CandidateIPs []string `json:"candidate_ips"`
	ListenPort   int      `json:"listen_port"`
}

type SignalError struct {
	RefReqID string `json:"ref_req_id"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}
