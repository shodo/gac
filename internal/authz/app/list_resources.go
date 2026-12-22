package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/shodo/gac/internal/authz/domain"
)

const (
	defaultPageNumber      = 1
	defaultPageSize        = 100
	invalidPageMessage     = "invalid page"
	invalidPageSizeMessage = "invalid page size"
)

// ListResourcesQuery holds the requested page number and size as the caller received them; nil
// means not given.
type ListResourcesQuery struct {
	Page     *string
	PageSize *string
}

// ListResourcesResult is one page of resources with the page number and size used and the number
// of resources stored.
type ListResourcesResult struct {
	Resources  []*domain.Resource
	Page       int
	PageSize   int
	TotalCount int64
}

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
func (uc *ListResources) Execute(ctx context.Context, query ListResourcesQuery) (ListResourcesResult, error) {
	page := defaultPageNumber
	if query.Page != nil {
		parsed, err := strconv.Atoi(*query.Page)
		if err != nil {
			return ListResourcesResult{}, &Error{kind: KindInvalidInput, message: invalidPageMessage, cause: err}
		}
		page = parsed
	}
	if _, err := domain.NewResourcePageRequest(page, defaultPageSize); err != nil {
		return ListResourcesResult{}, &Error{kind: KindInvalidInput, message: invalidPageMessage, cause: err}
	}

	size := defaultPageSize
	if query.PageSize != nil {
		parsed, err := strconv.Atoi(*query.PageSize)
		if err != nil {
			return ListResourcesResult{}, &Error{kind: KindInvalidInput, message: invalidPageSizeMessage, cause: err}
		}
		size = parsed
	}
	request, err := domain.NewResourcePageRequest(page, size)
	if err != nil {
		if errors.Is(err, domain.ErrInvalidPageNumber) {
			return ListResourcesResult{}, &Error{kind: KindInvalidInput, message: invalidPageMessage, cause: err}
		}
		return ListResourcesResult{}, &Error{kind: KindInvalidInput, message: invalidPageSizeMessage, cause: err}
	}

	result, err := uc.repository.List(ctx, request)
	if err != nil {
		return ListResourcesResult{}, fmt.Errorf("listing resources: %w", err)
	}
	return ListResourcesResult{
		Resources:  result.Resources(),
		Page:       request.Number(),
		PageSize:   request.Size(),
		TotalCount: result.TotalCount(),
	}, nil
}
