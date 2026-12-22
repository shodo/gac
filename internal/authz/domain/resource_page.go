package domain

import (
	"errors"
	"fmt"
)

const (
	firstPageNumber     = 1
	maxPageNumber       = 1_000_000
	minResourcePageSize = 1
	maxResourcePageSize = 1000
)

var (
	// ErrInvalidPageNumber is wrapped by every error raised when a page number is out of range.
	ErrInvalidPageNumber = errors.New("invalid page number")
	// ErrInvalidPageSize is wrapped by every error raised when a page size is out of range.
	ErrInvalidPageSize = errors.New("invalid page size")
)

// ResourcePageRequest asks for page number of at most size resources in URN order.
type ResourcePageRequest struct {
	number int
	size   int
}

// NewResourcePageRequest builds a page request from its number and size, checking the number
// first.
func NewResourcePageRequest(number, size int) (ResourcePageRequest, error) {
	if number < firstPageNumber || number > maxPageNumber {
		return ResourcePageRequest{}, fmt.Errorf("%w: must be %d to %d", ErrInvalidPageNumber, firstPageNumber, maxPageNumber)
	}
	if size < minResourcePageSize || size > maxResourcePageSize {
		return ResourcePageRequest{}, fmt.Errorf("%w: must be %d to %d", ErrInvalidPageSize, minResourcePageSize, maxResourcePageSize)
	}
	return ResourcePageRequest{number: number, size: size}, nil
}

// Number is the 1-based page number requested.
func (r ResourcePageRequest) Number() int { return r.number }

// Size is the maximum number of resources on the page.
func (r ResourcePageRequest) Size() int { return r.size }

// Offset is the number of resources before the page.
func (r ResourcePageRequest) Offset() int64 {
	return int64(r.number-firstPageNumber) * int64(r.size)
}

// ResourcePage is one page of resources in URN order, with the number of resources stored.
type ResourcePage struct {
	resources  []*Resource
	totalCount int64
}

// NewResourcePage builds a page from its resources and the total number stored.
func NewResourcePage(resources []*Resource, totalCount int64) (ResourcePage, error) {
	if totalCount < 0 {
		return ResourcePage{}, fmt.Errorf("invalid resource page: total count %d is negative", totalCount)
	}
	if int64(len(resources)) > totalCount {
		return ResourcePage{}, fmt.Errorf("invalid resource page: %d resources exceed total count %d", len(resources), totalCount)
	}
	for i, resource := range resources {
		if resource == nil {
			return ResourcePage{}, fmt.Errorf("invalid resource page: resource at index %d is nil", i)
		}
	}
	return ResourcePage{resources: resources, totalCount: totalCount}, nil
}

// Resources returns a copy of the resources on the page.
func (p ResourcePage) Resources() []*Resource {
	resources := make([]*Resource, len(p.resources))
	copy(resources, p.resources)
	return resources
}

// TotalCount is the number of resources stored when the page was read.
func (p ResourcePage) TotalCount() int64 { return p.totalCount }
