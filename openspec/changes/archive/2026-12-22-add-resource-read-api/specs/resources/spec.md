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
gac SHALL list stored resources in URN order, one numbered page at a time: page `n` (from 1 to
1000000) of size `s` (from 1 to 1000) holds the resources at positions `(n-1)×s+1` to `n×s`. Each
page SHALL also give the number of resources stored, counted at the same moment as the page.

#### Scenario: First page
- **GIVEN** the resources `urn:gac:acme:document:1` to `urn:gac:acme:document:3` are stored
- **WHEN** page 1 of size 2 is listed
- **THEN** the page holds `urn:gac:acme:document:1` and `urn:gac:acme:document:2`, and the total
  count is 3

#### Scenario: Later page
- **GIVEN** the resources `urn:gac:acme:document:1` to `urn:gac:acme:document:3` are stored
- **WHEN** page 2 of size 2 is listed
- **THEN** the page holds only `urn:gac:acme:document:3`, and the total count is 3

#### Scenario: Page after the last one
- **GIVEN** the resources `urn:gac:acme:document:1` to `urn:gac:acme:document:3` are stored
- **WHEN** page 3 of size 2 is listed
- **THEN** the page is empty, and the total count is 3

#### Scenario: Listing an empty store
- **GIVEN** no resource is stored
- **WHEN** page 1 of size 10 is listed
- **THEN** the page is empty, and the total count is 0

#### Scenario: Page size out of range is rejected
- **WHEN** a page of size 0 or 1001 is requested
- **THEN** it is rejected with an "invalid page size" error

#### Scenario: Page number out of range is rejected
- **WHEN** page 0 or page 1000001 is requested
- **THEN** it is rejected with an "invalid page number" error

#### Scenario: Database failure while listing
- **GIVEN** the database cannot be reached
- **WHEN** resources are listed
- **THEN** it fails with an error that is neither "resource not found", nor "resource already
  exists", nor "invalid resource URN"
