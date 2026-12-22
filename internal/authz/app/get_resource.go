package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/shodo/gac/internal/authz/domain"
)

const (
	invalidResourceURNMessage = "invalid resource URN"
	resourceNotFoundMessage   = "resource not found"
)

// GetResourceQuery names a resource by the three parts of its URN, as the caller received them.
type GetResourceQuery struct {
	Tenant string
	Type   string
	ID     string
}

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

// Execute returns the resource stored under the URN named by query.
func (uc *GetResource) Execute(ctx context.Context, query GetResourceQuery) (*domain.Resource, error) {
	urn, err := domain.NewResourceURN(query.Tenant, query.Type, query.ID)
	if err != nil {
		return nil, &Error{kind: KindInvalidInput, message: invalidResourceURNMessage, cause: err}
	}
	resource, err := uc.repository.Get(ctx, urn)
	if err != nil {
		if errors.Is(err, domain.ErrResourceNotFound) {
			return nil, &Error{kind: KindNotFound, message: resourceNotFoundMessage, cause: err}
		}
		return nil, fmt.Errorf("getting resource %s: %w", urn, err)
	}
	return resource, nil
}
