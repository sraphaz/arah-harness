package arahharness

import "embed"

// Assets embeds the templates and schemas that `arah install` writes, so the
// binary works without a checkout of this repository.
//
//go:embed all:templates schemas/arah-harness
var Assets embed.FS
