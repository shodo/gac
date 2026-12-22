package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/shodo/gac/internal/authz/domain"
)

// DeleteResourceCommand names the resource to delete by the three parts of its URN, as the caller
// received them.
type DeleteResourceCommand struct {
	Tenant string
	Type   string
	ID     string
}

// DeleteResource removes the stored resource with a given resource URN.
type DeleteResource struct {
	repository domain.ResourceRepository
}

// NewDeleteResource builds a delete-resource use case on top of repository.
func NewDeleteResource(repository domain.ResourceRepository) (*DeleteResource, error) {
	if repository == nil {
		return nil, errors.New("delete resource: repository is required")
	}
	return &DeleteResource{repository: repository}, nil
}

// Execute removes the resource stored under the URN named by command, or fails with a not-found
// error when no resource is stored under it.
func (uc *DeleteResource) Execute(ctx context.Context, command DeleteResourceCommand) error {
	urn, err := domain.NewResourceURN(command.Tenant, command.Type, command.ID)
	if err != nil {
		return &Error{kind: KindInvalidInput, message: invalidResourceURNMessage, cause: err}
	}
	if err := uc.repository.Delete(ctx, urn); err != nil {
		if errors.Is(err, domain.ErrResourceNotFound) {
			return &Error{kind: KindNotFound, message: resourceNotFoundMessage, cause: err}
		}
		return fmt.Errorf("deleting resource %s: %w", urn, err)
	}
	return nil
}
