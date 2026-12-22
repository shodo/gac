# Spec Delta

## ADDED Requirements

### Requirement: URN order
Resources SHALL be ordered by tenant, then type, then id, each part compared byte by byte (so an
uppercase letter comes before every lowercase letter, and a digit and `-` before both).

#### Scenario: Parts are compared in turn
- **WHEN** the resource URNs `urn:gac:beta:a:1`, `urn:gac:acme:document:2` and
  `urn:gac:acme:Document:3` are put in URN order
- **THEN** the order is `urn:gac:acme:Document:3`, `urn:gac:acme:document:2`, `urn:gac:beta:a:1`

#### Scenario: A shorter part comes before a longer one it starts
- **WHEN** the resource URNs `urn:gac:acme:doc-x:1` and `urn:gac:acme:doc:9` are put in URN order
- **THEN** the order is `urn:gac:acme:doc:9`, `urn:gac:acme:doc-x:1`

### Requirement: Listing resources in pages
gac SHALL list stored resources in URN order, at most a requested number at a time (from 1 to
1000), either from the first resource or from the first resource that follows a given resource URN
in URN order. That URN need not be stored. A page SHALL tell whether more resources follow it.

#### Scenario: First page
- **GIVEN** the resources `urn:gac:acme:document:1` to `urn:gac:acme:document:3` are stored
- **WHEN** the first 2 resources are listed
- **THEN** the page holds `urn:gac:acme:document:1` and `urn:gac:acme:document:2`, and more
  resources follow it

#### Scenario: Page after a resource URN
- **GIVEN** the resources `urn:gac:acme:document:1` to `urn:gac:acme:document:3` are stored
- **WHEN** 2 resources are listed after `urn:gac:acme:document:1`
- **THEN** the page holds `urn:gac:acme:document:2` and `urn:gac:acme:document:3`, and no resource
  follows it

#### Scenario: Page after a URN that is not stored
- **GIVEN** the resources `urn:gac:acme:document:1` and `urn:gac:acme:document:3` are stored
- **WHEN** 10 resources are listed after `urn:gac:acme:document:2`
- **THEN** the page holds only `urn:gac:acme:document:3`

#### Scenario: Listing an empty store
- **GIVEN** no resource is stored
- **WHEN** the first 10 resources are listed
- **THEN** the page is empty and no resource follows it

#### Scenario: Page size out of range is rejected
- **WHEN** a page of 0 or of 1001 resources is requested
- **THEN** it is rejected with an "invalid page size" error

#### Scenario: Database failure while listing
- **GIVEN** the database cannot be reached
- **WHEN** resources are listed
- **THEN** it fails with an error that is neither "resource not found", nor "resource already
  exists", nor "invalid resource URN"
