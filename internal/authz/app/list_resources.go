package app

import (
	"context"
	"errors"

	"github.com/shodo/gac/internal/authz/domain"
)

// ListResources returns one page of stored resources in URN order, with the total count.
type ListResources struct {
	repository domain.ResourceRepository
}

// NewListResources builds a list-resources use case on top of repository.
func NewListResources(repository domain.ResourceRepository) (*ListResources, error) {
	if repository == nil {
		return nil, errors.New("list resources: repository is required")
	}
	return &ListResources{repository: repository}, nil
}

// Execute returns the requested page of stored resources and the total number stored.
func (uc *ListResources) Execute(ctx context.Context, request domain.ResourcePageRequest) (domain.ResourcePage, error) {
	return uc.repository.List(ctx, request)
}
