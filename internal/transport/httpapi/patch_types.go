package httpapi

import (
	"encoding/json"

	"github.com/danielgtaylor/huma/v2"
)

// PatchString captures tri-state JSON semantics for nullable string PATCH fields:
// omitted -> Set=false; null -> Set=true, Value=nil; "x" -> Set=true, Value=&"x".
type PatchString struct {
	Set   bool
	Value *string
}

func (p *PatchString) UnmarshalJSON(data []byte) error {
	p.Set = true
	if string(data) == "null" {
		p.Value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	p.Value = &s
	return nil
}

func (PatchString) Schema(_ huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type:     "string",
		Nullable: true,
	}
}

// PatchStringSlice captures tri-state JSON semantics for slice PATCH fields:
// omitted -> Set=false; [] or null -> Set=true, Value=[]; ["a"] -> Set=true, Value=["a"].
type PatchStringSlice struct {
	Set   bool
	Value []string
}

func (p *PatchStringSlice) UnmarshalJSON(data []byte) error {
	p.Set = true
	if string(data) == "null" {
		p.Value = []string{}
		return nil
	}
	var vals []string
	if err := json.Unmarshal(data, &vals); err != nil {
		return err
	}
	if vals == nil {
		vals = []string{}
	}
	p.Value = vals
	return nil
}

func (PatchStringSlice) Schema(_ huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type: "array",
		Items: &huma.Schema{
			Type: "string",
		},
	}
}
