package domain

import "fmt"

// Resource is something gac authorizes users on, identified by its resource URN.
type Resource struct {
	urn ResourceURN
}

// NewResource creates a resource with the given valid urn.
func NewResource(urn ResourceURN) (*Resource, error) {
	if urn == (ResourceURN{}) {
		return nil, fmt.Errorf("%w: resource URN is zero", ErrInvalidResourceURN)
	}
	return &Resource{urn: urn}, nil
}

// URN is the resource's immutable identity.
func (r *Resource) URN() ResourceURN { return r.urn }
