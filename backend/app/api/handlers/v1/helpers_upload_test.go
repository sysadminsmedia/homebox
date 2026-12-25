package v1

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// slowBody delivers its content after the server's timeouts have passed.
type slowBody struct {
	delay time.Duration
	r     io.Reader
}

func (s *slowBody) Read(p []byte) (int, error) {
	time.Sleep(s.delay)
	s.delay = 0
	return s.r.Read(p)
}

func TestAllowSlowUpload(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		allowSlowUpload(w, r)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, _ = w.Write(body)
	}))
	srv.Config.ReadTimeout = 100 * time.Millisecond
	srv.Config.WriteTimeout = 100 * time.Millisecond
	srv.Start()
	defer srv.Close()

	res, err := http.Post(srv.URL, "application/octet-stream", &slowBody{delay: 300 * time.Millisecond, r: strings.NewReader("video")})
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()

	got, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, res.StatusCode)
	assert.Equal(t, "video", string(got))
}

func TestVideoContentType(t *testing.T) {
	tests := []struct {
		mimeType, title, want string
	}{
		{"video/mp4", "clip", "video/mp4"},
		{"application/octet-stream", "IMG_1.MOV", "video/quicktime"},
		{"", "clip.3gp", "video/3gpp"},
		{"application/octet-stream", "data.bin", ""},
		{"application/ogg", "clip.ogv", "video/ogg"},
		{"application/ogg", "song.ogg", ""},
		{"application/pdf", "trick.mp4", ""},
		{"text/html; charset=utf-8", "trick.mp4", ""},
	}

	for _, tt := range tests {
		assert.Equal(t, tt.want, videoContentType(tt.mimeType, tt.title), "%s %s", tt.mimeType, tt.title)
	}
}
