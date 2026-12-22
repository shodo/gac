// Package app holds the authz use cases.
package app

import (
	"context"
	"errors"

	"github.com/shodo/gac/internal/authz/domain"
)

// GetResource returns the stored resource with a given resource URN.
type GetResource struct {
	repository domain.ResourceRepository
}

// NewGetResource builds a get-resource use case on top of repository.
func NewGetResource(repository domain.ResourceRepository) (*GetResource, error) {
	if repository == nil {
		return nil, errors.New("get resource: repository is required")
	}
	return &GetResource{repository: repository}, nil
}

// Execute returns the resource stored under urn, or domain.ErrResourceNotFound.
func (uc *GetResource) Execute(ctx context.Context, urn domain.ResourceURN) (*domain.Resource, error) {
	return uc.repository.Get(ctx, urn)
}
