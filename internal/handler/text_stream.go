package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/basketikun/chatgpt2api/internal/protocol"
	"github.com/basketikun/chatgpt2api/internal/upstream"
	"github.com/gin-gonic/gin"
)

// Queue protocol headers until the first output, so early upstream failures
// can still carry an HTTP error code instead of an empty successful stream.
type textStream struct {
	c       *gin.Context
	events  []gin.H
	started bool
}

func (s *textStream) emit(event gin.H) {
	s.events = append(s.events, event)
	if s.started {
		writeSSE(s.c, event)
	}
}

func (s *textStream) start() {
	if s.started {
		return
	}
	s.started = true
	startSSE(s.c)
	for _, event := range s.events {
		writeSSE(s.c, event)
	}
}

func writeTextError(c *gin.Context, err error) {
	status := http.StatusBadGateway
	var up *upstream.UpstreamHTTPError
	if errors.As(err, &up) && (up.StatusCode == http.StatusUnprocessableEntity || up.StatusCode == http.StatusRequestEntityTooLarge) {
		status = up.StatusCode
	}
	c.JSON(status, gin.H{"error": gin.H{"message": err.Error(), "type": "upstream_error"}, "detail": gin.H{"error": err.Error()}})
}

// Tool calls arrive as XML. Stream ordinary text immediately, but keep any
// possible tool markup private until it can be parsed as a whole.
type toolTextStream struct {
	sent      int
	buffering bool
	send      func(string)
}

func (s *toolTextStream) push(delta string) error {
	if s.buffering {
		return nil
	}
	if i := strings.IndexByte(delta, '<'); i >= 0 {
		s.buffering = true
		delta = delta[:i]
	}
	if delta != "" {
		s.send(delta)
		s.sent += len(delta)
	}
	return nil
}
func (s *toolTextStream) finish(text string, called bool) {
	if called {
		text = protocol.VisibleToolText(text)
	}
	if len(text) > s.sent {
		s.send(text[s.sent:])
	}
}
