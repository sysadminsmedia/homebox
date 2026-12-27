package providers

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/hay-kot/httpkit/server"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

type LoginForm struct {
	Username     string `json:"username"`
	Password     string `json:"password"`
	StayLoggedIn bool   `json:"stayLoggedIn"`
}

type loginAccountKey struct{}

// WithLoginAccount returns a context that captures which account a login request
// targets, and a function reading it once the handler has run. The auth rate
// limiter needs the account name, but only the provider parses the request body.
func WithLoginAccount(ctx context.Context) (context.Context, func() string) {
	account := new(string)
	return context.WithValue(ctx, loginAccountKey{}, account), func() string { return *account }
}

func recordLoginAccount(ctx context.Context, username string) {
	if account, ok := ctx.Value(loginAccountKey{}).(*string); ok {
		*account = strings.ToLower(strings.TrimSpace(username))
	}
}

func getLoginForm(r *http.Request) (LoginForm, error) {
	loginForm := LoginForm{}

	switch r.Header.Get("Content-Type") {
	case "application/x-www-form-urlencoded":
		err := r.ParseForm()
		if err != nil {
			return loginForm, errors.New("failed to parse form")
		}

		loginForm.Username = r.PostFormValue("username")
		loginForm.Password = r.PostFormValue("password")
		loginForm.StayLoggedIn = r.PostFormValue("stayLoggedIn") == "true"
	case "application/json":
		err := server.Decode(r, &loginForm)
		if err != nil {
			log.Err(err).Msg("failed to decode login form")
			return loginForm, errors.New("failed to decode login form")
		}
	default:
		return loginForm, errors.New("invalid content type")
	}

	recordLoginAccount(r.Context(), loginForm.Username)

	if loginForm.Username == "" || loginForm.Password == "" {
		return loginForm, validate.NewFieldErrors(
			validate.FieldError{
				Field: "username",
				Error: "username or password is empty",
			},
			validate.FieldError{
				Field: "password",
				Error: "username or password is empty",
			},
		)
	}

	return loginForm, nil
}
