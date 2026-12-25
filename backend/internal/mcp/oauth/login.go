package oauth

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
)

// PageOptions configures the OAuth sign-in / consent HTML page.
type PageOptions struct {
	Request         string
	ClientName      string
	RedirectHost    string
	Scopes          []string
	Error           string
	LoginAction     string
	ConsentAction   string
	OIDCURL         string
	OIDCButtonText  string
	AllowLocalLogin bool
	SessionEmail    string
}

func sendHTMLPage(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Cache-Control", "no-store")
	// No form-action directive: browsers apply it to the redirect following submit.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Authorize MCP access — Homebox</title>
<style>
  :root { color-scheme: light dark; }
  body { font: 16px/1.5 system-ui, sans-serif; max-width: 26rem; margin: 3rem auto; padding: 0 1rem; }
  label { display: block; margin-top: .75rem; font-weight: 500; }
  input, button, a.btn { font: inherit; box-sizing: border-box; width: 100%%; padding: .55rem .75rem; margin-top: .35rem; }
  a.btn { display: block; text-align: center; text-decoration: none; border: 1px solid currentColor; border-radius: 4px; color: inherit; }
  .error { color: #c62828; }
  .sep { text-align: center; margin: 1rem 0; opacity: .65; font-size: .9rem; }
  hr { margin: 1.25rem 0; opacity: .25; }
</style>
</head>
<body>
<h1>Homebox MCP</h1>
%s
</body>
</html>`, body)
}

// RenderAuthPage renders the OAuth authorization page supporting existing
// browser session consent, local email/password login, and OIDC login.
func RenderAuthPage(w http.ResponseWriter, opts PageOptions, status int) {
	who := "An application"
	if opts.ClientName != "" {
		who = fmt.Sprintf("<strong>%s</strong>", html.EscapeString(opts.ClientName))
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<p>%s is requesting delegated access to your Homebox account. After authorization you will be sent to <strong>%s</strong>. Continue only if you expected this.</p>`,
		who, html.EscapeString(opts.RedirectHost))
	b.WriteString(`<p>This application will be able to:</p><ul>`)
	for _, scope := range opts.Scopes {
		fmt.Fprintf(&b, `<li><strong>%s</strong> — %s</li>`,
			html.EscapeString(scope), html.EscapeString(ScopeDescription(scope)))
	}
	b.WriteString(`</ul><p>This delegated grant cannot delete your Homebox account.</p>`)

	if opts.Error != "" {
		fmt.Fprintf(&b, `<p class="error" role="alert">%s</p>`, html.EscapeString(opts.Error))
	}

	if opts.SessionEmail != "" && opts.ConsentAction != "" {
		fmt.Fprintf(&b, `<form method="post" action="%s">
<input type="hidden" name="request" value="%s">
<button type="submit">Authorize as %s</button>
</form>`,
			html.EscapeString(opts.ConsentAction),
			html.EscapeString(opts.Request),
			html.EscapeString(opts.SessionEmail))
		if opts.AllowLocalLogin || opts.OIDCURL != "" {
			b.WriteString(`<p class="sep">or sign in with another account</p>`)
		}
	}

	if opts.AllowLocalLogin && opts.LoginAction != "" {
		fmt.Fprintf(&b, `<form method="post" action="%s">
<input type="hidden" name="request" value="%s">
<label for="email">Email</label>
<input id="email" name="email" type="email" autocomplete="username" required autofocus>
<label for="password">Password</label>
<input id="password" name="password" type="password" autocomplete="current-password" required>
<button type="submit">Sign in and authorize</button>
</form>`,
			html.EscapeString(opts.LoginAction),
			html.EscapeString(opts.Request))
	}

	if opts.OIDCURL != "" {
		if opts.AllowLocalLogin {
			b.WriteString(`<p class="sep">or</p>`)
		}
		btnText := opts.OIDCButtonText
		if btnText == "" {
			btnText = "Sign in with OIDC"
		}
		fmt.Fprintf(&b, `<a class="btn" href="%s">%s</a>`,
			html.EscapeString(opts.OIDCURL),
			html.EscapeString(btnText))
	}

	if opts.SessionEmail == "" && !opts.AllowLocalLogin && opts.OIDCURL == "" {
		b.WriteString(`<p class="error">No interactive sign-in methods are enabled on this Homebox instance.</p>`)
	}

	sendHTMLPage(w, status, b.String())
}

func redirectWithCode(w http.ResponseWriter, r *http.Request, provider *Provider, pending *PendingRequest, hbToken string) {
	target, err := url.Parse(pending.RedirectURI)
	if err != nil {
		sendHTMLPage(w, http.StatusBadRequest, "<p>Invalid redirect URI.</p>")
		return
	}
	q := target.Query()
	q.Set("code", provider.IssueCode(*pending, hbToken))
	if pending.State != "" {
		q.Set("state", pending.State)
	}
	target.RawQuery = q.Encode()
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, target.String(), http.StatusFound)
}
