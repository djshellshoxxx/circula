package store

import "github.com/djshellshoxxx/circula/internal/repository"

// Compatibility aliases preserve the existing storage API and exact type
// identity. Driver-neutral contracts live in internal/repository (ARC-004).
type (
	ImportRepo          = repository.ImportRepo
	ImportBundle        = repository.ImportBundle
	ImportedPolicy      = repository.ImportedPolicy
	ImportedPerson      = repository.ImportedPerson
	ImportedMember      = repository.ImportedMember
	ImportedErasure     = repository.ImportedErasure
	ImportedRole        = repository.ImportedRole
	ImportedAccount     = repository.ImportedAccount
	ImportedListing     = repository.ImportedListing
	ImportedTx          = repository.ImportedTx
	ImportedEntry       = repository.ImportedEntry
	ImportedStatusEvent = repository.ImportedStatusEvent
	ImportedDispute     = repository.ImportedDispute
	ImportedSignal      = repository.ImportedSignal
	ImportedObjection   = repository.ImportedObjection
)
