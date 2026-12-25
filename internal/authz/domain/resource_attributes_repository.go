package domain

import "context"

// ResourceAttributesRepository stores the attributes of resources.
type ResourceAttributesRepository interface {
	Get(ctx context.Context, urn ResourceURN) (*ResourceAttributes, error)
	Update(ctx context.Context, urn ResourceURN, change func(*ResourceAttributes) error) error
}
