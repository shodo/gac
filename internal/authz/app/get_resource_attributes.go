package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/shodo/gac/internal/authz/domain"
)

// GetResourceAttributesQuery names a resource by the three parts of its URN, as the caller
// received them.
type GetResourceAttributesQuery struct {
	Tenant string
	Type   string
	ID     string
}

// GetResourceAttributes returns the stored attributes of a resource with a given resource URN.
type GetResourceAttributes struct {
	repository domain.ResourceAttributesRepository
}

// NewGetResourceAttributes builds a get-resource-attributes use case on top of repository.
func NewGetResourceAttributes(repository domain.ResourceAttributesRepository) (*GetResourceAttributes, error) {
	if repository == nil {
		return nil, errors.New("get resource attributes: repository is required")
	}
	return &GetResourceAttributes{repository: repository}, nil
}

// Execute returns the attributes stored for the resource named by query.
func (uc *GetResourceAttributes) Execute(ctx context.Context, query GetResourceAttributesQuery) (*domain.ResourceAttributes, error) {
	urn, err := domain.NewResourceURN(query.Tenant, query.Type, query.ID)
	if err != nil {
		return nil, &Error{kind: KindInvalidInput, message: invalidResourceURNMessage, cause: err}
	}
	attributes, err := uc.repository.Get(ctx, urn)
	if err != nil {
		if errors.Is(err, domain.ErrResourceNotFound) {
			return nil, &Error{kind: KindNotFound, message: resourceNotFoundMessage, cause: err}
		}
		return nil, fmt.Errorf("getting attributes of %s: %w", urn, err)
	}
	return attributes, nil
}
