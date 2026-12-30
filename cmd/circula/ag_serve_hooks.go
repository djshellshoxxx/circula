package main

import (
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/web"
)

// extraWebOptionWirers lets modular application bridges attach themselves to
// web.Options during serve startup without editing cmd/circula/serve.go.
var extraWebOptionWirers []func(cfg *Config, svc *service.Service, opts *web.Options)

// extraPeriodicJobs lets modular scheduled daemon jobs register with jobRunner
// without editing cmd/circula/serve.go.
var extraPeriodicJobs []func(j *jobRunner) []periodicJob
