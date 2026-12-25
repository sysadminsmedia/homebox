package main

import (
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/otel"
	"github.com/sysadminsmedia/homebox/backend/pkgs/mailer"
)

type app struct {
	conf                     *config.Config
	mailer                   mailer.Mailer
	db                       *ent.Client
	repos                    *repo.AllRepos
	services                 *services.AllServices
	bus                      *eventbus.EventBus
	authLimiter              *authRateLimiter
	notifierTestLimiter      *simpleRateLimiter
	registerLimiter          *simpleRateLimiter
	passkeyLoginBeginLimiter *simpleRateLimiter
	passkeyRegBeginLimiter   *simpleRateLimiter
	otel                     *otel.Provider

	publicContactLimiter *simpleRateLimiter
}

func new(conf *config.Config) *app {
	s := &app{
		conf: conf,
	}

	s.mailer = mailer.Mailer{
		Host:     s.conf.Mailer.Host,
		Port:     s.conf.Mailer.Port,
		Username: s.conf.Mailer.Username,
		Password: s.conf.Mailer.Password,
		From:     s.conf.Mailer.From,
	}

	s.authLimiter = newAuthRateLimiter(s.conf.Auth.RateLimit)
	s.notifierTestLimiter = newSimpleRateLimiter(10, time.Minute, s.conf.Options.TrustProxy) // 10 requests per minute
	// Registration succeeds with a fresh email each time, so the failure-based
	// authLimiter never trips on it; cap every attempt instead.
	s.registerLimiter = newSimpleRateLimiter(5, time.Minute, s.conf.Options.TrustProxy) // 5 requests per minute
	// Passkey begin endpoints write DB challenge rows on success, so cap every attempt.
	s.passkeyLoginBeginLimiter = newSimpleRateLimiter(20, time.Minute, s.conf.Options.TrustProxy)
	s.passkeyRegBeginLimiter = newSimpleRateLimiter(10, time.Minute, s.conf.Options.TrustProxy)

	// Every visit to the login screen asks for contact details, so this is
	// generous: it only has to stop someone sweeping asset IDs.
	s.publicContactLimiter = newSimpleRateLimiter(60, time.Minute, s.conf.Options.TrustProxy)

	return s
}
