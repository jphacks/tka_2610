// Package homeassets supplies the same furnishings and starting layout to every backend.
package homeassets

import _ "embed"

// CatalogJSON contains the kit assets, dimensions and material definitions.
//
//go:embed home/catalog.json
var CatalogJSON string

// DefaultLayoutJSON contains the initial furniture layout for a new floor.
//
//go:embed home/default-layout.json
var DefaultLayoutJSON string
