package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/shodo/gac/internal/authz/domain"
)

// AddResourceCommand names the resource to add by the three parts of its URN, as the caller
// received them.
type AddResourceCommand struct {
	Tenant string
	Type   string
	ID     string
}

// AddResource stores a new resource under a resource URN that is not stored yet.
type AddResource struct {
	repository domain.ResourceRepository
}

// NewAddResource builds an add-resource use case on top of repository.
func NewAddResource(repository domain.ResourceRepository) (*AddResource, error) {
	if repository == nil {
		return nil, errors.New("add resource: repository is required")
	}
	return &AddResource{repository: repository}, nil
}

// Execute stores a resource under the URN named by command, or fails with an already-exists
// error when the URN is already stored.
func (uc *AddResource) Execute(ctx context.Context, command AddResourceCommand) (*domain.Resource, error) {
	urn, err := domain.NewResourceURN(command.Tenant, command.Type, command.ID)
	if err != nil {
		return nil, &Error{kind: KindInvalidInput, message: invalidResourceURNMessage, cause: err}
	}
	resource, err := domain.NewResource(urn)
	if err != nil {
		return nil, fmt.Errorf("adding resource %s: %w", urn, err)
	}
	if err := uc.repository.Add(ctx, resource); err != nil {
		if errors.Is(err, domain.ErrResourceAlreadyExists) {
			return nil, &Error{kind: KindAlreadyExists, message: resourceAlreadyExistsMessage, cause: err}
		}
		return nil, fmt.Errorf("adding resource %s: %w", urn, err)
	}
	return resource, nil
}
