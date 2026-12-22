package domain

import (
	"context"
	"errors"
)

// ResourceRepository stores resources, each under its resource URN.
type ResourceRepository interface {
	Add(ctx context.Context, resource *Resource) error
	Get(ctx context.Context, urn ResourceURN) (*Resource, error)
	Delete(ctx context.Context, urn ResourceURN) error
	List(ctx context.Context, request ResourcePageRequest) (ResourcePage, error)
}

var (
	// ErrResourceNotFound is returned when no resource is stored under a resource URN.
	ErrResourceNotFound = errors.New("resource not found")
	// ErrResourceAlreadyExists is returned when a resource URN is already stored.
	ErrResourceAlreadyExists = errors.New("resource already exists")
)
