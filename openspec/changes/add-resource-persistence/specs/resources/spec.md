# Spec Delta

## ADDED Requirements

### Requirement: Adding a resource
gac SHALL store a resource so that it can later be retrieved by its resource URN. Each resource URN
SHALL be stored at most once. Adding a resource whose resource URN is already stored SHALL fail with
a "resource already exists" error and SHALL leave the stored resource unchanged.

#### Scenario: Added resource can be retrieved
- **GIVEN** no resource with the URN `urn:gac:acme:document:42` is stored
- **WHEN** the resource `urn:gac:acme:document:42` is added
- **THEN** getting the resource `urn:gac:acme:document:42` returns a resource with that URN

#### Scenario: Adding a stored URN is rejected
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** a resource with the URN `urn:gac:acme:document:42` is added again
- **THEN** it fails with a "resource already exists" error
- **AND** the resource `urn:gac:acme:document:42` is still stored

#### Scenario: Concurrent adds of the same URN
- **GIVEN** no resource with the URN `urn:gac:acme:document:42` is stored
- **WHEN** two adds of the resource `urn:gac:acme:document:42` run at the same time
- **THEN** exactly one succeeds and the other fails with a "resource already exists" error

#### Scenario: URNs differing only in case are distinct resources
- **GIVEN** the resource `urn:gac:acme:document:42` is stored
- **WHEN** the resource `urn:gac:acme:Document:42` is added
- **THEN** it succeeds, and both resources can be retrieved by their own URN

#### Scenario: Parts of maximum length are stored
- **WHEN** a resource whose tenant, type and id are 64 characters each is added
- **THEN** getting it by its URN returns a resource with exactly that URN

### Requirement: Getting a resource by URN
gac SHALL return the stored resource whose resource URN is equal to the requested one. When no
resource with that URN is stored, gac SHALL fail with a "resource not found" error.

#### Scenario: Unknown URN is not found
- **GIVEN** no resource with the URN `urn:gac:acme:document:404` is stored
- **WHEN** the resource `urn:gac:acme:document:404` is requested
- **THEN** it fails with a "resource not found" error

#### Scenario: Only the requested resource is returned
- **GIVEN** the resources `urn:gac:acme:document:1` and `urn:gac:acme:document:2` are stored
- **WHEN** the resource `urn:gac:acme:document:2` is requested
- **THEN** the returned resource has the URN `urn:gac:acme:document:2`

### Requirement: Deleting a resource by URN
gac SHALL delete the stored resource whose resource URN is equal to the given one, and only that
resource. When no resource with that URN is stored, gac SHALL fail with a "resource not found"
error.

#### Scenario: Deleted resource is no longer found
- **GIVEN** the resources `urn:gac:acme:document:1` and `urn:gac:acme:document:2` are stored
- **WHEN** the resource `urn:gac:acme:document:1` is deleted
- **THEN** getting `urn:gac:acme:document:1` fails with a "resource not found" error
- **AND** getting `urn:gac:acme:document:2` still returns that resource

#### Scenario: Deleting an unknown URN is rejected
- **GIVEN** no resource with the URN `urn:gac:acme:document:404` is stored
- **WHEN** the resource `urn:gac:acme:document:404` is deleted
- **THEN** it fails with a "resource not found" error

#### Scenario: Deleted resource can be added again
- **GIVEN** the resource `urn:gac:acme:document:42` was added and then deleted
- **WHEN** the resource `urn:gac:acme:document:42` is added
- **THEN** it succeeds

### Requirement: Storage errors are distinct
The "resource not found" and "resource already exists" errors SHALL be distinguishable from each
other, from an invalid resource URN error and from any other storage failure, such as an
unreachable database.

#### Scenario: Errors are told apart
- **WHEN** a caller receives a "resource not found" error
- **THEN** it does not match "resource already exists" nor "invalid resource URN", and the
  reverse holds for a "resource already exists" error

#### Scenario: Database failure is not reported as not found
- **GIVEN** the database cannot be reached
- **WHEN** a resource is requested
- **THEN** it fails with an error that is neither "resource not found" nor "resource already
  exists"

### Requirement: Stored resource data obeys the URN limits
The database SHALL store the tenant, type and id of a resource separately and SHALL refuse a
resource whose tenant, type or id is empty or longer than 64 characters, even when the data does
not come from gac's domain code. Comparison of stored parts SHALL be case-sensitive.

#### Scenario: Database refuses a part that is too long
- **GIVEN** a database migrated by gac
- **WHEN** a resource with a tenant, type or id of 65 characters is written to it directly
- **THEN** the database refuses the write

#### Scenario: Database refuses an empty part
- **GIVEN** a database migrated by gac
- **WHEN** a resource with an empty tenant, type or id is written to it directly
- **THEN** the database refuses the write

#### Scenario: Database refuses a duplicate URN
- **GIVEN** a database migrated by gac that stores the resource `urn:gac:acme:document:42`
- **WHEN** a second resource with tenant `acme`, type `document` and id `42` is written to it
  directly
- **THEN** the database refuses the write
