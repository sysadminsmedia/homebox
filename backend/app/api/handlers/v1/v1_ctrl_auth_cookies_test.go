package v1

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestSetCookies_SecureFollowsRequestScheme(t *testing.T) {
	cases := []struct {
		name    string
		opts    config.Options
		prepare func(r *http.Request)
		want    bool
	}{
		{name: "plain http", want: false},
		{name: "direct tls", prepare: func(r *http.Request) { r.TLS = &tls.ConnectionState{} }, want: true},
		{
			name:    "trusted proxy https",
			opts:    config.Options{TrustProxy: true},
			prepare: func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") },
			want:    true,
		},
		{
			name:    "untrusted proxy header ignored",
			prepare: func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") },
			want:    false,
		},
		{name: "https hostname configured", opts: config.Options{Hostname: "https://homebox.example"}, want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := &V1Controller{config: &config.Config{Options: tc.opts}}
			r := httptest.NewRequest(http.MethodPost, "http://homebox.example/api/v1/users/login", nil)
			if tc.prepare != nil {
				tc.prepare(r)
			}
			w := httptest.NewRecorder()

			ctrl.setCookies(w, r, "homebox.example", "token", time.Now().Add(time.Hour), true, "att")

			cookies := w.Result().Cookies()
			if len(cookies) == 0 {
				t.Fatal("no cookies set")
			}
			for _, c := range cookies {
				if c.Secure != tc.want {
					t.Errorf("cookie %s Secure=%v, want %v", c.Name, c.Secure, tc.want)
				}
			}
		})
	}
}
