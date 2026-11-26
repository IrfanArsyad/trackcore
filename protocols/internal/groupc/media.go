package groupc

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.BaseProtocolDecoder@45ae7321 (media buffer).
// Bounded media reassembly (upstream BaseProtocolDecoder.newMediaBuffer /
// getMediaBuffer / writeMediaFile, Traccar v6.17.0 Apache-2.0 @45ae7321).
// Upstream bounds the buffer by media.bufferSize (writes beyond it throw);
// here the bound is the "mediaBufferSize" protocol option (default 4 MiB)
// and an overflow discards the buffer and fails the frame.

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/protocol"
)

// DefaultMediaBufferSize bounds per-session media reassembly.
const DefaultMediaBufferSize = 4 << 20

// ErrMediaOverflow reports a media buffer bound violation.
var ErrMediaOverflow = errors.New("groupc: media buffer limit exceeded")

// MediaBuffer accumulates one file.
type MediaBuffer struct {
	Data []byte
	max  int
}

func mediaKey(protocolID string) string { return protocolID + ".media" }

// NewMedia starts a fresh media buffer in the session (newMediaBuffer).
func NewMedia(s *protocol.Session, protocolID string) *MediaBuffer {
	max := DefaultMediaBufferSize
	if v, err := strconv.Atoi(s.Option("mediaBufferSize", "")); err == nil && v > 0 {
		max = v
	}
	m := &MediaBuffer{max: max}
	s.SetValue(mediaKey(protocolID), m)
	return m
}

// Media returns the session media buffer or nil (getMediaBuffer).
func Media(s *protocol.Session, protocolID string) *MediaBuffer {
	if v, ok := s.Value(mediaKey(protocolID)); ok {
		if m, ok := v.(*MediaBuffer); ok {
			return m
		}
	}
	return nil
}

// ReleaseMedia drops the session media buffer.
func ReleaseMedia(s *protocol.Session, protocolID string) {
	if s.Values != nil {
		delete(s.Values, mediaKey(protocolID))
	}
}

// Write appends bytes within the bound.
func (m *MediaBuffer) Write(b []byte) error {
	if len(m.Data)+len(b) > m.max {
		return fmt.Errorf("%w (%d bytes)", ErrMediaOverflow, m.max)
	}
	m.Data = append(m.Data, b...)
	return nil
}

// FinishMedia emits the buffered file as Result.Media (writeMediaFile) and
// returns the file name stored in the image/audio attribute.
func FinishMedia(res *protocol.Result, s *protocol.Session, protocolID, uniqueID, ext string, at time.Time, posIndex int) string {
	m := Media(s, protocolID)
	ReleaseMedia(s, protocolID)
	name := fmt.Sprintf("%s-%d.%s", uniqueID, at.Unix(), ext)
	if m == nil {
		return name
	}
	ct := "application/octet-stream"
	switch strings.ToLower(ext) {
	case "jpg", "jpeg":
		ct = "image/jpeg"
	case "png":
		ct = "image/png"
	case "amr":
		ct = "audio/amr"
	case "wav":
		ct = "audio/wav"
	}
	res.Media = append(res.Media, protocol.Media{UniqueID: uniqueID, ContentType: ct, Name: name, Data: m.Data,
		Time: at, PositionIndex: posIndex})
	return name
}
