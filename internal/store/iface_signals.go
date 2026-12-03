package store

import "github.com/djshellshoxxx/circula/internal/repository"

// Compatibility aliases preserve the existing storage API and exact type
// identity. Driver-neutral contracts live in internal/repository (ARC-004).
type (
	ActivitySignal = repository.ActivitySignal
	SignalCount    = repository.SignalCount
	SignalWindow   = repository.SignalWindow
	SignalFilter   = repository.SignalFilter
	SignalRepo     = repository.SignalRepo
)

const (
	SignalVelocity   = repository.SignalVelocity
	SignalReciprocal = repository.SignalReciprocal
)
