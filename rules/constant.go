package rules

import "github.com/zclconf/go-cty/cty"

// constantValue is a known value with checked accessors.
type constantValue struct{ v cty.Value }

func (c constantValue) null() bool { return c.v.IsNull() }

func (c constantValue) bool() (value, ok bool) {
	if c.v.IsNull() || !c.v.IsKnown() || c.v.Type() != cty.Bool {
		return false, false
	}
	return c.v.True(), true
}

func (c constantValue) string() (string, bool) {
	if c.v.IsNull() || !c.v.IsKnown() || c.v.Type() != cty.String {
		return "", false
	}
	return c.v.AsString(), true
}
