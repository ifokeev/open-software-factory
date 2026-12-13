package osf

import "embed"

// SchemasFS embeds the canonical osfs/0.1 JSON Schema 2020-12 documents.
//
//go:embed schemas/*.schema.json
var SchemasFS embed.FS

// TemplateFS embeds the starter factory repository template used by `osf init`.
//
//go:embed all:template
var TemplateFS embed.FS
