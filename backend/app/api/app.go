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
	conf                *config.Config
	mailer              mailer.Mailer
	db                  *ent.Client
	repos               *repo.AllRepos
	services            *services.AllServices
	bus                 *eventbus.EventBus
	authLimiter         *authRateLimiter
	notifierTestLimiter *simpleRateLimiter
	registerLimiter     *simpleRateLimiter
	otel                *otel.Provider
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

	configureClientIP(s.conf.Options.ClientIPHeader, s.conf.Options.TrustedProxies) // Fork: see fork_security.go
	s.authLimiter = newAuthRateLimiter(s.conf.Auth.RateLimit)
	s.notifierTestLimiter = newSimpleRateLimiter(10, time.Minute, s.conf.Options.TrustProxy) // 10 requests per minute
	// Registration succeeds with a fresh email each time, so the failure-based
	// authLimiter never trips on it; cap every attempt instead.
	s.registerLimiter = newSimpleRateLimiter(5, time.Minute, s.conf.Options.TrustProxy) // 5 requests per minute

	return s
}
