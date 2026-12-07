package sse

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestWriterHeadersAndEncoding(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	writer := NewWriter(ctx)
	if err := writer.Send("text", map[string]any{"content": "第一行\n第二行"}); err != nil {
		t.Fatal(err)
	}
	if got := recorder.Header().Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("Content-Type=%q", got)
	}
	if !recorder.Flushed || recorder.Body.String() != "event: text\ndata: {\"content\":\"第一行\\n第二行\"}\n\n" {
		t.Fatalf("flushed=%v wire=%q", recorder.Flushed, recorder.Body.String())
	}
}

func TestWriterReturnsMarshalError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	err := NewWriter(ctx).Send("text", make(chan int))
	if err == nil || !strings.Contains(err.Error(), "sse marshal") {
		t.Fatalf("error=%v", err)
	}
}
