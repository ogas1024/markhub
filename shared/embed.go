package shared

import _ "embed"

// URLRulesJSON is the canonical declarative URL normalization and classification ruleset
// shared across the Go backend and TypeScript frontend/extension.
//
//go:embed url-rules.json
var URLRulesJSON []byte
