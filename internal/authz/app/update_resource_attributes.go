package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/shodo/gac/internal/authz/domain"
)

// AttributeChangeInput is one requested change as the caller received it: Value holds the JSON
// text of the new value, ignored when Remove is true.
type AttributeChangeInput struct {
	Name   string
	Value  []byte
	Remove bool
}

// UpdateResourceAttributesCommand names the resource whose attributes change by the three parts of
// its URN and lists the changes in the order the caller sent them.
type UpdateResourceAttributesCommand struct {
	Tenant  string
	Type    string
	ID      string
	Changes []AttributeChangeInput
}

// UpdateResourceAttributes changes the attributes of a stored resource atomically.
type UpdateResourceAttributes struct {
	repository domain.ResourceAttributesRepository
}

// NewUpdateResourceAttributes builds an update-resource-attributes use case on top of repository.
func NewUpdateResourceAttributes(repository domain.ResourceAttributesRepository) (*UpdateResourceAttributes, error) {
	if repository == nil {
		return nil, errors.New("update resource attributes: repository is required")
	}
	return &UpdateResourceAttributes{repository: repository}, nil
}

// Execute validates every change and applies them all at once to the attributes of the resource
// named by command, returning the attributes after the change.
func (uc *UpdateResourceAttributes) Execute(ctx context.Context, command UpdateResourceAttributesCommand) (*domain.ResourceAttributes, error) {
	urn, err := domain.NewResourceURN(command.Tenant, command.Type, command.ID)
	if err != nil {
		return nil, &Error{kind: KindInvalidInput, message: invalidResourceURNMessage, cause: err}
	}

	attributeChanges := make([]domain.AttributeChange, 0, len(command.Changes))
	for _, input := range command.Changes {
		name, err := domain.NewAttributeName(input.Name)
		if err != nil {
			return nil, &Error{kind: KindInvalidInput, message: invalidAttributeNameMessage, cause: err}
		}
		if input.Remove {
			attributeChanges = append(attributeChanges, domain.RemoveAttribute(name))
			continue
		}
		value, err := domain.ParseAttributeValue(input.Value)
		if err != nil {
			return nil, &Error{kind: KindInvalidInput, message: invalidAttributeValueMessage, cause: err}
		}
		attributeChanges = append(attributeChanges, domain.SetAttribute(name, value))
	}
	changes, err := domain.NewAttributeChanges(attributeChanges...)
	if err != nil {
		return nil, &Error{kind: KindInvalidInput, message: invalidAttributeNameMessage, cause: err}
	}

	var updated *domain.ResourceAttributes
	err = uc.repository.Update(ctx, urn, func(attributes *domain.ResourceAttributes) error {
		if err := attributes.Apply(changes); err != nil {
			return err
		}
		updated = attributes
		return nil
	})
	if err != nil {
		if errors.Is(err, domain.ErrResourceNotFound) {
			return nil, &Error{kind: KindNotFound, message: resourceNotFoundMessage, cause: err}
		}
		return nil, fmt.Errorf("updating attributes of %s: %w", urn, err)
	}
	return updated, nil
}
