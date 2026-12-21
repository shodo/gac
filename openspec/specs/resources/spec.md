# resources Specification

## Purpose

Defines the resources gac authorizes users on: how a resource is identified by a URN made of a
tenant, a type and an id, and how that URN is validated, compared and written as text.

## Requirements

### Requirement: Resource URN parts
A resource URN SHALL be made of three parts: tenant, type and id. Each part SHALL be 1 to 64
characters long and contain only ASCII letters (`A`–`Z`, `a`–`z`), digits (`0`–`9`) and hyphens
(`-`). Any value meeting these rules is accepted: gac keeps no registry of tenants or types.

#### Scenario: Valid parts are accepted
- **WHEN** a resource URN is built from tenant `acme`, type `document` and id `Q3-report-2026`
- **THEN** it is created, with tenant `acme`, type `document` and id `Q3-report-2026`

#### Scenario: Parts of maximum length are accepted
- **WHEN** a resource URN is built from three parts of 64 characters each
- **THEN** it is created

#### Scenario: Unknown tenant and type are accepted
- **WHEN** a resource URN is built from tenant `t-never-seen`, type `x-unknown-kind` and id `1`
- **THEN** it is created

#### Scenario: Empty part is rejected
- **WHEN** a resource URN is built with an empty tenant, type or id
- **THEN** it is rejected with an error that names that part (`tenant`, `type` or `id`)

#### Scenario: Part longer than 64 characters is rejected
- **WHEN** a resource URN is built with a tenant, type or id of 65 characters
- **THEN** it is rejected with an error that names that part

#### Scenario: Part with a forbidden character is rejected
- **WHEN** a resource URN is built with a tenant, type or id containing `:`, `_`, `.`, `/`, a
  space or a non-ASCII letter such as `é`
- **THEN** it is rejected with an error that names that part

#### Scenario: First invalid part is named
- **WHEN** a resource URN is built with both an invalid tenant and an invalid id
- **THEN** it is rejected with an error that names `tenant`

### Requirement: Resource URN identity
Two resource URNs SHALL be equal if and only if their tenants, types and ids are equal.
Comparison SHALL be case-sensitive.

#### Scenario: Same parts are equal
- **WHEN** two resource URNs are built from tenant `acme`, type `document` and id `42`
- **THEN** they are equal

#### Scenario: Different part is not equal
- **WHEN** two resource URNs differ only in their tenant, only in their type, or only in their id
- **THEN** they are not equal

#### Scenario: Case matters
- **WHEN** one resource URN has type `document` and another has type `Document`, all other parts
  being equal
- **THEN** they are not equal

### Requirement: Resource URN text form
A resource URN SHALL format as `urn:gac:<tenant>:<type>:<id>`, with its parts unchanged.

#### Scenario: Canonical text form
- **WHEN** the resource URN with tenant `acme`, type `document` and id `Q3-report` is formatted
- **THEN** the text is `urn:gac:acme:document:Q3-report`

### Requirement: Parsing a resource URN
gac SHALL parse a text of the form `urn:gac:<tenant>:<type>:<id>` into a resource URN, applying the
part rules. The prefix `urn:gac:` SHALL match exactly, in lowercase. A text that does not parse
SHALL be rejected with an error naming the offending element: `prefix`, `tenant`, `type` or `id`.

#### Scenario: Valid text is parsed
- **WHEN** the text `urn:gac:acme:document:42` is parsed
- **THEN** the result has tenant `acme`, type `document` and id `42`

#### Scenario: Round trip
- **WHEN** a valid resource URN is formatted and the text is parsed back
- **THEN** the result is equal to the original resource URN

#### Scenario: Wrong prefix is rejected
- **WHEN** a text such as `urn:other:acme:document:42`, `URN:GAC:acme:document:42` or
  `acme:document:42` is parsed
- **THEN** it is rejected with an error that names `prefix`

#### Scenario: Missing part is rejected
- **WHEN** the text `urn:gac:acme:document` is parsed
- **THEN** it is rejected with an error that names `id`

#### Scenario: Empty part is rejected when parsing
- **WHEN** the text `urn:gac::document:42` is parsed
- **THEN** it is rejected with an error that names `tenant`

#### Scenario: Extra segment is rejected
- **WHEN** the text `urn:gac:acme:document:42:extra` is parsed
- **THEN** it is rejected with an error that names `id`

#### Scenario: Invalid part is rejected when parsing
- **WHEN** the text `urn:gac:acme:my_doc:42` is parsed
- **THEN** it is rejected with an error that names `type`

### Requirement: Resource identified by its URN
A resource SHALL be identified by a valid resource URN, which SHALL NOT change for the life of the
resource. A resource SHALL NOT exist without a valid resource URN.

#### Scenario: Resource is created from a URN
- **WHEN** a resource is created from the resource URN `urn:gac:acme:document:42`
- **THEN** the resource's URN is equal to `urn:gac:acme:document:42`

#### Scenario: Resource without a URN is rejected
- **WHEN** a resource is created from a resource URN that was never built or parsed (an empty
  identifier)
- **THEN** it is rejected with an error
